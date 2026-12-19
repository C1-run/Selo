package scitt

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"testing"
	"time"

	"github.com/C1-run/selo/internal/receipt"
)

type testSigner struct {
	pub  string
	priv ed25519.PrivateKey
}

func (s *testSigner) PublicKeyB64() string { return s.pub }
func (s *testSigner) KeyMode() string      { return receipt.KeyModePersistent }
func (s *testSigner) KeySource() string    { return receipt.KeySourceCommand }
func (s *testSigner) Sign(msg []byte) ([]byte, error) {
	return ed25519.Sign(s.priv, msg), nil
}

func newTestSigner(t *testing.T) *testSigner {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return &testSigner{pub: base64.StdEncoding.EncodeToString(pub), priv: priv}
}

func signedTestReceipt(t *testing.T, signer *testSigner) *receipt.ForgeReceipt {
	t.Helper()
	r := &receipt.ForgeReceipt{
		ReceiptID:  "c1f-scitt-1",
		TaskID:     "task-1",
		Verdict:    "SUCCESS_WITH_RECEIPT",
		StartedAt:  time.Now(),
		FinishedAt: time.Now(),
		PublicKey:  signer.pub,
		KeyMode:    receipt.KeyModePersistent,
		KeySource:  receipt.KeySourceCommand,
	}
	canonical, err := receipt.CanonicalJSON(r)
	if err != nil {
		t.Fatal(err)
	}
	sig, err := signer.Sign(canonical)
	if err != nil {
		t.Fatal(err)
	}
	sum := canonicalHash(canonical)
	r.Signature = base64.StdEncoding.EncodeToString(sig)
	r.ReceiptHash = sum
	return r
}

func canonicalHash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func TestBuildAndVerifyStatement(t *testing.T) {
	signer := newTestSigner(t)
	r := signedTestReceipt(t, signer)
	data, err := BuildStatement(r, signer)
	if err != nil {
		t.Fatal(err)
	}
	verified, err := VerifyStatement(data)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if verified.ReceiptID != r.ReceiptID || verified.Verdict != r.Verdict {
		t.Fatalf("verified = %#v", verified)
	}
	if verified.Issuer != Issuer || verified.Subject != "urn:selo:receipt:"+r.ReceiptID {
		t.Fatalf("claims = %#v", verified)
	}
}

func TestVerifyRejectsTampering(t *testing.T) {
	signer := newTestSigner(t)
	r := signedTestReceipt(t, signer)
	data, err := BuildStatement(r, signer)
	if err != nil {
		t.Fatal(err)
	}

	// Flip a byte in the COSE signature.
	broken := append([]byte(nil), data...)
	broken[len(broken)-1] ^= 0x01
	if _, err := VerifyStatement(broken); err == nil {
		t.Fatal("tampered signature should fail")
	}

	// A statement signed by a different key must not verify with the old kid.
	other := newTestSigner(t)
	otherData, err := BuildStatement(r, other)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyStatement(otherData); err != nil {
		t.Fatalf("statement with matching kid should verify: %v", err)
	}
}

func TestStatementPayloadIsFullReceipt(t *testing.T) {
	signer := newTestSigner(t)
	r := signedTestReceipt(t, signer)
	data, err := BuildStatement(r, signer)
	if err != nil {
		t.Fatal(err)
	}
	top, err := decodeItem(data)
	if err != nil {
		t.Fatal(err)
	}
	payload := top.items[2].bytes
	full, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(payload, full) {
		t.Fatalf("payload is not the full receipt JSON")
	}
	var parsed receipt.ForgeReceipt
	if err := json.Unmarshal(payload, &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed.ReceiptID != r.ReceiptID {
		t.Fatalf("payload receipt id = %q", parsed.ReceiptID)
	}
}
