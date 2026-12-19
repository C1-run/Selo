//go:build ignore

// Generate deterministic cryptographic cross-check vectors for the browser
// verifier. Run from anywhere in the repo:
//
//	go run tools/selo-site/gen-crypto-vectors.go
//
// The output is committed at tools/selo-site/test/crypto-vectors.json and is
// consumed by the Playwright crypto suite. Nothing here uses randomness.
package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/C1-run/selo/internal/receipt"
)

type edVector struct {
	Name         string `json:"name"`
	SeedHex      string `json:"seed_hex"`
	PublicHex    string `json:"public_hex"`
	MessageHex   string `json:"message_hex"`
	SignatureHex string `json:"signature_hex"`
}

type hashVector struct {
	Message   string `json:"message"`
	DigestHex string `json:"digest_hex"`
}

type vectors struct {
	GeneratedBy string       `json:"generated_by"`
	Ed25519     []edVector   `json:"ed25519"`
	SHA256      []hashVector `json:"sha256"`
	SeloReceipt struct {
		CanonicalJSONB64 string `json:"canonical_json_b64"`
		SignatureB64     string `json:"signature_b64"`
		PublicKeyB64     string `json:"public_key_b64"`
		ReceiptHash      string `json:"receipt_hash"`
	} `json:"selo_receipt"`
}

func mustHex(s string) []byte {
	b, err := hex.DecodeString(s)
	if err != nil {
		panic(err)
	}
	return b
}

func main() {
	out := vectors{GeneratedBy: "go run tools/selo-site/gen-crypto-vectors.go"}
	seeds := []struct {
		name, seed, msg string
	}{
		{"RFC 8032 test 1 (empty message)", "9d61b19deffd5a60ba844af492ec2cc44449c5697b326919703bac031cae7f60", ""},
		{"RFC 8032 test 2 (one byte)", "4ccd089b28ff96da9db6c346ec114e0f5b8a319f35aba624da8cf6ed4fb8a6fb", "72"},
		{"RFC 8032 test 3 (two bytes)", "c5aa8df43f9f837bedb7442f31dcb7b166d38535076f094b85ce3a2e0b4458f7", "af82"},
	}
	for _, tc := range seeds {
		seed := mustHex(tc.seed)
		priv := ed25519.NewKeyFromSeed(seed)
		msg := mustHex(tc.msg)
		out.Ed25519 = append(out.Ed25519, edVector{
			Name:         tc.name,
			SeedHex:      tc.seed,
			PublicHex:    hex.EncodeToString(priv.Public().(ed25519.PublicKey)),
			MessageHex:   tc.msg,
			SignatureHex: hex.EncodeToString(ed25519.Sign(priv, msg)),
		})
	}
	for _, msg := range []string{"", "abc", "selo"} {
		sum := sha256.Sum256([]byte(msg))
		out.SHA256 = append(out.SHA256, hashVector{Message: msg, DigestHex: hex.EncodeToString(sum[:])})
	}

	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = byte(i + 1)
	}
	if err := os.Setenv("SELO_SIGNING_KEY", base64.StdEncoding.EncodeToString(seed)); err != nil {
		panic(err)
	}
	r := receipt.ForgeReceipt{
		ReceiptID:   "c1f-crypto-vector-0001",
		TaskID:      "crypto-vector",
		Verdict:     "SUCCESS_WITH_RECEIPT",
		StartedAt:   time.Unix(1700000000, 0).UTC(),
		FinishedAt:  time.Unix(1700000001, 0).UTC(),
		DurationSec: 1,
		ExitCode:    0,
		KeyMode:     receipt.KeyModePersistent,
		KeySource:   receipt.KeySourceCommand,
		SeloVersion: "v0.10.0",
	}
	if _, err := receipt.SignReceipt(&r); err != nil {
		panic(err)
	}
	canonical, err := receipt.CanonicalJSON(&r)
	if err != nil {
		panic(err)
	}
	out.SeloReceipt.CanonicalJSONB64 = base64.StdEncoding.EncodeToString(canonical)
	out.SeloReceipt.SignatureB64 = r.Signature
	out.SeloReceipt.PublicKeyB64 = r.PublicKey
	out.SeloReceipt.ReceiptHash = r.ReceiptHash

	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		panic(err)
	}
	data = append(data, '\n')
	path := filepath.Join("tools", "selo-site", "test", "crypto-vectors.json")
	if err := os.WriteFile(path, data, 0644); err != nil {
		panic(err)
	}
	fmt.Printf("wrote %s (%d bytes, %d ed25519 vectors)\n", path, len(data), len(out.Ed25519))
}
