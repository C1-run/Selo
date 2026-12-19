package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/C1-run/selo/internal/receipt"
	"github.com/spf13/cobra"
)

var (
	witnessBase   string
	witnessHead   string
	witnessRepo   string
	witnessPubKey string
	witnessOut    string
)

// witnessPredicate is the CI witness claim. It deliberately repeats the
// receipt's own claims alongside the values CI recomputed from git, so a
// verifier can see which fields were independently checked.
type witnessPredicate struct {
	Kind               string `json:"kind"`
	VerifiedAt         string `json:"verified_at"`
	ReceiptID          string `json:"receipt_id"`
	Verdict            string `json:"verdict"`
	ReceiptHash        string `json:"receipt_hash"`
	DiffHash           string `json:"diff_hash"`
	PolicyHash         string `json:"policy_hash"`
	DiffHashRecomputed string `json:"diff_hash_recomputed"`
	BaseCommit         string `json:"base_commit"`
	HeadCommit         string `json:"head_commit"`
	BaseCommitMatched  bool   `json:"base_commit_matched"`
	ReceiptSignature   string `json:"receipt_signature"`
	ReceiptKeySource   string `json:"receipt_key_source"`
	ReceiptKeyMode     string `json:"receipt_key_mode"`
	ReceiptKeyFP       string `json:"receipt_key_fingerprint"`
	SeloVersion        string `json:"selo_version"`
	ChecksVersion      string `json:"checks_version"`
	Workflow           string `json:"workflow,omitempty"`
	RunID              string `json:"run_id,omitempty"`
	RunAttempt         string `json:"run_attempt,omitempty"`
	Repository         string `json:"repository,omitempty"`
	WorkflowRef        string `json:"workflow_ref,omitempty"`
	WorkflowCommit     string `json:"workflow_commit,omitempty"`
}

type witnessInput struct {
	receiptPath string
	repo        string
	base        string
	head        string
	pubkey      string
	repoRoot    string // git repo used to fetch the commits; empty uses cwd
}

func gitIn(repo string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	if repo != "" {
		cmd.Dir = repo
	}
	out, err := cmd.Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return "", fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(string(ee.Stderr)))
		}
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return string(out), nil
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// buildWitnessStatement performs all CI checks and returns the unsigned
// in-toto statement. It never executes code from the audited change: only
// git's object database is read.
func buildWitnessStatement(in witnessInput, now time.Time) ([]byte, error) {
	data, err := os.ReadFile(in.receiptPath)
	if err != nil {
		return nil, fmt.Errorf("read receipt: %w", err)
	}
	var r receipt.ForgeReceipt
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("parse receipt: %w", err)
	}
	if strings.TrimSpace(in.pubkey) == "" {
		return nil, fmt.Errorf("--pubkey is required: a witness must pin the signer out of band (ADR-008)")
	}
	wantFP, err := resolvePinnedFingerprint(in.pubkey)
	if err != nil {
		return nil, err
	}
	gotFP, err := receipt.PublicKeyFingerprint(r.PublicKey)
	if err != nil {
		return nil, fmt.Errorf("receipt public key: %w", err)
	}
	if gotFP != wantFP {
		return nil, fmt.Errorf("receipt signer %s does not match pinned key %s", gotFP, wantFP)
	}
	ok, err := receipt.VerifyReceipt(&r)
	if err != nil || !ok {
		return nil, fmt.Errorf("receipt signature invalid (verified=%v, err=%v)", ok, err)
	}
	wantHash := r.ReceiptHash
	if wantHash == "" {
		wantHash = sha256Hex(string(data))
	}

	// Recompute the diff from git objects only. The agent's diff hash was over
	// `git diff HEAD --no-color`; between two commits the equivalent is
	// `git diff <base> <head> --no-color`.
	gitRepo := in.repo
	if gitRepo == "" {
		gitRepo = in.repoRoot
	}
	if gitRepo == "" {
		return nil, fmt.Errorf("--repo is required: CI must recompute the diff from git")
	}
	if strings.TrimSpace(in.base) == "" || strings.TrimSpace(in.head) == "" {
		return nil, fmt.Errorf("--base and --head are required")
	}
	diff, err := gitIn(gitRepo, "diff", in.base, in.head, "--no-color")
	if err != nil {
		return nil, fmt.Errorf("recompute diff: %w", err)
	}
	recomputed := ""
	if strings.TrimSpace(diff) != "" {
		recomputed = sha256Hex(diff)
	}
	if recomputed != r.DiffHash {
		return nil, fmt.Errorf("diff_hash mismatch: receipt says %q, git diff says %q — refusing to witness a receipt for a different change", r.DiffHash, recomputed)
	}
	baseHead, err := gitIn(gitRepo, "rev-parse", in.base)
	if err != nil {
		return nil, fmt.Errorf("resolve base commit: %w", err)
	}
	baseResolved := strings.TrimSpace(baseHead)
	baseMatched := strings.HasPrefix(baseResolved, r.BaseCommit) || strings.HasPrefix(r.BaseCommit, baseResolved)
	if !baseMatched {
		return nil, fmt.Errorf("base_commit mismatch: receipt says %q, git says %q", r.BaseCommit, baseResolved)
	}

	p := witnessPredicate{
		Kind:               "selo-ci-witness/v1",
		VerifiedAt:         now.UTC().Format(time.RFC3339),
		ReceiptID:          r.ReceiptID,
		Verdict:            r.Verdict,
		ReceiptHash:        wantHash,
		DiffHash:           r.DiffHash,
		PolicyHash:         r.PolicyHash,
		DiffHashRecomputed: recomputed,
		BaseCommit:         baseResolved,
		HeadCommit:         strings.TrimSpace(in.head),
		BaseCommitMatched:  baseMatched,
		ReceiptSignature:   "VALID",
		ReceiptKeySource:   r.KeySource,
		ReceiptKeyMode:     r.KeyMode,
		ReceiptKeyFP:       gotFP,
		SeloVersion:        r.SeloVersion,
		ChecksVersion:      r.ChecksVersion,
		Workflow:           os.Getenv("GITHUB_WORKFLOW"),
		RunID:              os.Getenv("GITHUB_RUN_ID"),
		RunAttempt:         os.Getenv("GITHUB_RUN_ATTEMPT"),
		Repository:         os.Getenv("GITHUB_REPOSITORY"),
		WorkflowRef:        os.Getenv("GITHUB_REF"),
		WorkflowCommit:     os.Getenv("GITHUB_SHA"),
	}
	pred, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	name := r.TaskID
	if name == "" {
		name = r.ReceiptID
	}
	stmt := receipt.Statement{
		Type:          receipt.StatementType,
		PredicateType: "https://selo.c1.run/attestation/v1/witness",
		Subject: []receipt.Subject{
			{Name: "selo://" + name, Digest: map[string]string{"sha256": wantHash}},
			{Name: "selo://diff/" + baseResolved + ".." + p.HeadCommit, Digest: map[string]string{"sha256": recomputed}},
		},
		Predicate: pred,
	}
	out, err := json.MarshalIndent(stmt, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

var receiptWitnessCmd = &cobra.Command{
	Use:   "witness <receipt.json>",
	Short: "Verify a receipt and emit an in-toto witness statement for CI to sign",
	Long: `Re-verify a receipt in a trusted environment and emit an unsigned in-toto
statement that CI can sign with cosign keyless (GitHub OIDC).

All checks fail closed:
  --pubkey   pin the agent's signing key out of band; no pin, no witness
  signature verify the Ed25519 signature over canonical receipt JSON
  diff_hash  recompute sha256(git diff <base> <head> --no-color) and compare
  base_commit  confirm the audited base commit matches git

Only git's object database is read — no code from the audited change is
executed. The statement is printed to stdout (or --out) for:
  cosign sign-blob --yes --bundle witness.sigstore.json witness.json

The workflow identity is recorded in the statement; verifiers must pin the
OIDC identity with cosign --certificate-identity-regexp and
--certificate-oidc-issuer. Never accept a witness bundle without both.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		in := witnessInput{
			receiptPath: args[0],
			repo:        witnessRepo,
			base:        witnessBase,
			head:        witnessHead,
			pubkey:      witnessPubKey,
		}
		out, err := buildWitnessStatement(in, time.Now())
		if err != nil {
			return err
		}
		if witnessOut != "" {
			if err := os.WriteFile(witnessOut, out, 0644); err != nil {
				return fmt.Errorf("write %s: %w", witnessOut, err)
			}
			fmt.Fprintf(os.Stderr, "[selo witness] wrote %s\n", witnessOut)
			return nil
		}
		_, err = os.Stdout.Write(out)
		return err
	},
}

func init() {
	receiptWitnessCmd.Flags().StringVar(&witnessBase, "base", "", "base commit SHA (receipt.base_commit)")
	receiptWitnessCmd.Flags().StringVar(&witnessHead, "head", "", "head commit SHA containing the audited change")
	receiptWitnessCmd.Flags().StringVar(&witnessRepo, "repo", "", "git repository to read both commits from (no code is executed)")
	receiptWitnessCmd.Flags().StringVar(&witnessPubKey, "pubkey", "", "pinned agent public key (required): path, fingerprint, or inline base64")
	receiptWitnessCmd.Flags().StringVar(&witnessOut, "out", "", "write the statement to this file instead of stdout")
	receiptCmd.AddCommand(receiptWitnessCmd)
}
