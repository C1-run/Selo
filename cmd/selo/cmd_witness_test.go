package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/C1-run/selo/internal/receipt"
)

func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func witnessFixture(t *testing.T) (dir, receiptPath, pubB64, base, head string) {
	t.Helper()
	dir = t.TempDir()
	gitRun(t, dir, "init", "-q")
	gitRun(t, dir, "config", "user.email", "witness@test")
	gitRun(t, dir, "config", "user.name", "witness")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\n"), 0644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-qm", "seed")
	base = gitRun(t, dir, "rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(dir, "app.go"), []byte("package main\n"), 0644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-qm", "agent change")
	head = gitRun(t, dir, "rev-parse", "HEAD")

	diff, err := gitIn(dir, "diff", base, head, "--no-color")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256Hex(diff)

	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 = base64.StdEncoding.EncodeToString(pub)
	seed := make([]byte, ed25519.SeedSize)
	if _, err := rand.Read(seed); err != nil {
		t.Fatal(err)
	}
	priv := ed25519.NewKeyFromSeed(seed)
	pubDerived := base64.StdEncoding.EncodeToString(priv.Public().(ed25519.PublicKey))
	pubB64 = pubDerived
	t.Setenv("SELO_SIGNING_KEY", base64.StdEncoding.EncodeToString(seed))
	r := &receipt.ForgeReceipt{
		ReceiptID:   "r-witness-test",
		TaskID:      "t-witness-test",
		Verdict:     receipt.VerdictSuccess,
		BaseCommit:  base,
		DiffHash:    sum,
		PolicyHash:  "policy-hash",
		KeySource:   "command",
		KeyMode:     "persistent",
		SeloVersion: "v0.8.2",
	}
	if _, err := receipt.SignReceipt(r); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	receiptPath = filepath.Join(dir, "receipt.json")
	if err := os.WriteFile(receiptPath, data, 0600); err != nil {
		t.Fatal(err)
	}
	return
}

func TestWitnessStatementHappyPath(t *testing.T) {
	dir, receiptPath, pubB64, base, head := witnessFixture(t)
	t.Setenv("GITHUB_WORKFLOW", "witness-test")
	t.Setenv("GITHUB_REPOSITORY", "C1-run/Selo")

	out, err := buildWitnessStatement(witnessInput{receiptPath: receiptPath, repo: dir, base: base, head: head, pubkey: pubB64}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var stmt receipt.Statement
	if err := json.Unmarshal(out, &stmt); err != nil {
		t.Fatal(err)
	}
	if stmt.Type != receipt.StatementType || stmt.PredicateType != "https://selo.c1.run/attestation/v1/witness" {
		t.Fatalf("bad statement types: %q %q", stmt.Type, stmt.PredicateType)
	}
	if len(stmt.Subject) != 2 || stmt.Subject[0].Digest["sha256"] == "" || stmt.Subject[1].Digest["sha256"] == "" {
		t.Fatalf("bad subjects: %#v", stmt.Subject)
	}
	var p witnessPredicate
	if err := json.Unmarshal(stmt.Predicate, &p); err != nil {
		t.Fatal(err)
	}
	if p.DiffHash != p.DiffHashRecomputed || p.DiffHash == "" {
		t.Fatalf("diff hash not recomputed: %#v", p)
	}
	if !p.BaseCommitMatched || p.ReceiptSignature != "VALID" || p.Workflow != "witness-test" {
		t.Fatalf("bad predicate: %#v", p)
	}
}

func TestWitnessFailsClosed(t *testing.T) {
	dir, receiptPath, pubB64, base, head := witnessFixture(t)
	otherPub, _, _ := ed25519.GenerateKey(rand.Reader)
	otherB64 := base64.StdEncoding.EncodeToString(otherPub)

	cases := []struct {
		name string
		in   witnessInput
		want string
	}{
		{"no pin", witnessInput{receiptPath: receiptPath, repo: dir, base: base, head: head}, "--pubkey is required"},
		{"wrong pin", witnessInput{receiptPath: receiptPath, repo: dir, base: base, head: head, pubkey: otherB64}, "does not match pinned key"},
		{"diff mismatch", witnessInput{receiptPath: receiptPath, repo: dir, base: base, head: base, pubkey: pubB64}, "diff_hash mismatch"},
		{"base mismatch", witnessInput{receiptPath: receiptPath, repo: dir, base: head, head: head, pubkey: pubB64}, "diff_hash mismatch"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := buildWitnessStatement(c.in, time.Now())
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err=%v, want substring %q", err, c.want)
			}
		})
	}
}

func TestWitnessRejectsTamperedReceipt(t *testing.T) {
	dir, receiptPath, pubB64, base, head := witnessFixture(t)
	data, err := os.ReadFile(receiptPath)
	if err != nil {
		t.Fatal(err)
	}
	var r receipt.ForgeReceipt
	if err := json.Unmarshal(data, &r); err != nil {
		t.Fatal(err)
	}
	r.Verdict = receipt.VerdictNoop // change signed content without re-signing
	bad, _ := json.Marshal(r)
	badPath := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(badPath, bad, 0600); err != nil {
		t.Fatal(err)
	}
	_, err = buildWitnessStatement(witnessInput{receiptPath: badPath, repo: dir, base: base, head: head, pubkey: pubB64}, time.Now())
	if err == nil || !strings.Contains(err.Error(), "signature invalid") {
		t.Fatalf("expected signature invalid, got %v", err)
	}
}
