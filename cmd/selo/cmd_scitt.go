package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/C1-run/selo/internal/receipt"
	"github.com/C1-run/selo/internal/scitt"
	"github.com/spf13/cobra"
)

var (
	receiptSCITTDir        string
	receiptSCITTOut        string
	receiptSCITTVerifyJSON bool
)

var receiptSCITTCmd = &cobra.Command{
	Use:   "scitt <id-or-path>",
	Short: "Export a receipt as an RFC 9943 SCITT Signed Statement",
	Long: `Wrap a signed Selo receipt in a COSE_Sign1 Signed Statement according to
the SCITT architecture (RFC 9943). The payload is the complete receipt; the
protected header carries the issuer, subject, key id and Selo receipt hash.

This is a Signed Statement, not a Transparency Service Receipt. It proves who
issued the statement; it does not claim that a SCITT log registered it. See
docs/scitt-profile.md for the exact profile and its limits.
The signing key is resolved like receipt signing (SELO_SIGNER=command by
default); fail-closed with no key.`,
	Args: cobra.ExactArgs(1),
	RunE: runReceiptSCITT,
}

var receiptSCITTVerifyCmd = &cobra.Command{
	Use:   "scitt-verify <file>",
	Short: "Verify the COSE signature and claims of a SCITT Signed Statement",
	Args:  cobra.ExactArgs(1),
	RunE:  runReceiptSCITTVerify,
}

func init() {
	receiptSCITTCmd.Flags().StringVar(&receiptSCITTDir, "dir", "", "Base directory (default: auto-detect)")
	receiptSCITTCmd.Flags().StringVar(&receiptSCITTOut, "out", "", "Write raw CBOR COSE_Sign1 to this file (default: base64 JSON on stdout)")
	receiptSCITTVerifyCmd.Flags().BoolVar(&receiptSCITTVerifyJSON, "json", false, "Output machine-readable JSON")
	receiptCmd.AddCommand(receiptSCITTCmd, receiptSCITTVerifyCmd)
}

func loadReceiptForExport(arg string) (*receipt.ForgeReceipt, error) {
	baseDir := receiptSCITTDir
	if baseDir == "" {
		var err error
		baseDir, err = findBaseDir(globalCfgFile)
		if err != nil {
			return nil, fmt.Errorf("cannot find base dir: %w", err)
		}
	}
	path := resolveReceiptPath(arg, baseDir)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read receipt: %w", err)
	}
	var r receipt.ForgeReceipt
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("parse receipt: %w", err)
	}
	if ok, err := receipt.VerifyReceipt(&r); err != nil || !ok {
		return nil, fmt.Errorf("refusing to export an invalid receipt: %v", err)
	}
	if r.ReceiptHash == "" {
		return nil, fmt.Errorf("refusing to export a receipt with no content hash")
	}
	return &r, nil
}

func runReceiptSCITT(cmd *cobra.Command, args []string) error {
	r, err := loadReceiptForExport(args[0])
	if err != nil {
		return err
	}
	signer, err := receipt.ResolveSigner()
	if err != nil {
		return err
	}
	statement, err := scitt.BuildStatement(r, signer)
	if err != nil {
		return err
	}
	// Re-verify our own output before publishing it: a broken encoder must not
	// produce a statement that looks valid.
	verified, err := scitt.VerifyStatement(statement)
	if err != nil {
		return fmt.Errorf("self-check failed: %w", err)
	}
	if strings.TrimSpace(receiptSCITTOut) != "" {
		if err := os.MkdirAll(filepath.Dir(receiptSCITTOut), 0755); err != nil {
			return fmt.Errorf("create output directory: %w", err)
		}
		if err := os.WriteFile(receiptSCITTOut, statement, 0644); err != nil {
			return fmt.Errorf("write statement: %w", err)
		}
		fmt.Printf("SCITT Signed Statement written to %s (%d bytes, %s)\n", receiptSCITTOut, len(statement), scitt.MediaType)
		fmt.Printf("Receipt: %s  Issuer: %s  Subject: %s\n", verified.ReceiptID, verified.Issuer, verified.Subject)
		return nil
	}
	out := map[string]interface{}{
		"media_type": scitt.MediaType,
		"encoding":   "base64",
		"statement":  base64.StdEncoding.EncodeToString(statement),
		"receipt_id": verified.ReceiptID,
		"issuer":     verified.Issuer,
		"subject":    verified.Subject,
		"profile":    verified.Profile,
	}
	enc, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(enc))
	return nil
}

func readSCITTStatement(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read statement: %w", err)
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("empty statement file")
	}
	if data[0] == '{' {
		var env struct {
			Statement string `json:"statement"`
			Encoding  string `json:"encoding"`
		}
		if err := json.Unmarshal(data, &env); err != nil {
			return nil, fmt.Errorf("parse statement envelope: %w", err)
		}
		if env.Encoding != "" && env.Encoding != "base64" {
			return nil, fmt.Errorf("unsupported statement encoding %q", env.Encoding)
		}
		decoded, err := base64.StdEncoding.DecodeString(env.Statement)
		if err != nil {
			return nil, fmt.Errorf("decode base64 statement: %w", err)
		}
		return decoded, nil
	}
	return data, nil
}

func runReceiptSCITTVerify(cmd *cobra.Command, args []string) error {
	statement, err := readSCITTStatement(args[0])
	if err != nil {
		return err
	}
	verified, err := scitt.VerifyStatement(statement)
	if err != nil {
		return fmt.Errorf("SCITT statement INVALID: %w", err)
	}
	if receiptSCITTVerifyJSON {
		enc, err := json.MarshalIndent(verified, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(enc))
		return nil
	}
	fmt.Printf("SCITT Signed Statement: VALID\n")
	fmt.Printf("Receipt:  %s\n", verified.ReceiptID)
	fmt.Printf("Verdict:  %s\n", verified.Verdict)
	fmt.Printf("Issuer:   %s\n", verified.Issuer)
	fmt.Printf("Subject:  %s\n", verified.Subject)
	fmt.Printf("Hash:     %s\n", verified.ReceiptHash)
	fmt.Printf("Profile:  %s\n", verified.Profile)
	fmt.Printf("NOTE: this is a Signed Statement, not a Transparency Service Receipt; no registration or inclusion proof is claimed.\n")
	return nil
}

// statementDigest is used by tests and by operators to compare exported CBOR
// files against a published checksum.
func statementDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
