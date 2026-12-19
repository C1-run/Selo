package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/C1-run/selo/internal/scitt"
)

func TestReceiptSCITTRoundTrip(t *testing.T) {
	prevDir, prevOut, prevJSON := receiptSCITTDir, receiptSCITTOut, receiptSCITTVerifyJSON
	defer func() {
		receiptSCITTDir, receiptSCITTOut, receiptSCITTVerifyJSON = prevDir, prevOut, prevJSON
	}()

	r := signedVerifyTestReceipt(t)
	receiptPath := writeVerifyTestReceipt(t, &r)
	outPath := filepath.Join(t.TempDir(), "statement.cose")
	receiptSCITTDir = ""
	receiptSCITTOut = outPath
	receiptSCITTVerifyJSON = false

	if err := runReceiptSCITT(nil, []string{receiptPath}); err != nil {
		t.Fatalf("export: %v", err)
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) == 0 || statementDigest(data) == "" {
		t.Fatal("empty SCITT statement")
	}

	verifyOut := captureStdout(t, func() {
		if err := runReceiptSCITTVerify(nil, []string{outPath}); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(verifyOut, "VALID") || !strings.Contains(verifyOut, r.ReceiptID) {
		t.Fatalf("verify output: %s", verifyOut)
	}
	if !strings.Contains(verifyOut, "not a Transparency Service Receipt") {
		t.Fatalf("verify output must state the transparency limit: %s", verifyOut)
	}

	receiptSCITTVerifyJSON = true
	jsonOut := captureStdout(t, func() {
		if err := runReceiptSCITTVerify(nil, []string{outPath}); err != nil {
			t.Fatal(err)
		}
	})
	var v scitt.VerifiedStatement
	if err := json.Unmarshal([]byte(jsonOut), &v); err != nil {
		t.Fatalf("json verify output: %v\n%s", err, jsonOut)
	}
	if v.ReceiptID != r.ReceiptID || v.Profile != scitt.Profile {
		t.Fatalf("verified = %#v", v)
	}
}

func TestReceiptSCITTRejectsTamperedReceipt(t *testing.T) {
	prevDir, prevOut := receiptSCITTDir, receiptSCITTOut
	defer func() { receiptSCITTDir, receiptSCITTOut = prevDir, prevOut }()
	receiptSCITTDir = ""
	receiptSCITTOut = ""

	r := signedVerifyTestReceipt(t)
	r.Verdict = "SUCCESS_WITH_RECEIPT"
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "receipt.json")
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
	if err := runReceiptSCITT(nil, []string{path}); err == nil {
		t.Fatal("exporting a receipt whose signature no longer matches must fail")
	}
}
