package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/C1-run/selo/internal/receipt"
)

func TestKeysGenerateAndPub(t *testing.T) {
	prevOut, prevForce, prevIn := keysOut, keysForce, keysPubIn
	defer func() { keysOut, keysForce, keysPubIn = prevOut, prevForce, prevIn }()

	out := filepath.Join(t.TempDir(), "signing-key")
	keysOut, keysForce, keysPubIn = out, false, out

	if err := runKeysGenerate(nil, nil); err != nil {
		t.Fatalf("generate: %v", err)
	}
	info, err := os.Stat(out)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if info.Mode().Perm() != 0600 {
		t.Errorf("key file mode = %v, want 0600", info.Mode().Perm())
	}
	seed, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read seed: %v", err)
	}

	// Regenerating without --force must refuse.
	if err := runKeysGenerate(nil, nil); err == nil {
		t.Error("second generate without --force should be refused")
	}

	// pub must print the public key matching the stored seed.
	t.Setenv("SELO_SIGNING_KEY", strings.TrimSpace(string(seed)))
	_, wantPub, err := receipt.LoadSigningKey()
	if err != nil {
		t.Fatalf("load signing key: %v", err)
	}
	got := captureStdout(t, func() { runKeysPub(nil, nil) })
	if strings.TrimSpace(got) != wantPub {
		t.Errorf("pub = %q, want %q", strings.TrimSpace(got), wantPub)
	}
}

func TestKeysTrustListRevokeRotate(t *testing.T) {
	prevPath, prevTrustLabel, prevRevokeReason, prevRotateLabel := keysStorePath, keysTrustLabel, keysRevokeCause, keysRotateLabel
	defer func() {
		keysStorePath, keysTrustLabel, keysRevokeCause, keysRotateLabel = prevPath, prevTrustLabel, prevRevokeReason, prevRotateLabel
	}()

	storePath := filepath.Join(t.TempDir(), "trust-store.json")
	keysStorePath = storePath
	keysTrustLabel = "first"
	keysRevokeCause = ""
	keysRotateLabel = "second"

	_, pub1, _, err := receipt.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	_, pub2, _, err := receipt.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}

	if err := runKeysTrust(nil, []string{pub1}); err != nil {
		t.Fatalf("trust: %v", err)
	}
	listed := captureStdout(t, func() {
		if err := runKeysList(nil, nil); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(listed, "active") || !strings.Contains(listed, "first") {
		t.Fatalf("list output missing active key:\n%s", listed)
	}

	fp1, err := receipt.PublicKeyFingerprint(pub1)
	if err != nil {
		t.Fatal(err)
	}
	keysRevokeCause = "test revocation"
	if err := runKeysRevoke(nil, []string{fp1[:8]}); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	s, err := receipt.LoadTrustStore(storePath)
	if err != nil {
		t.Fatal(err)
	}
	if state, _, err := s.Evaluate(pub1); err == nil || state != receipt.TrustStateRevoked {
		t.Fatalf("state after revoke = %s, %v", state, err)
	}

	if err := runKeysRotate(nil, []string{pub2}); err != nil {
		t.Fatalf("rotate: %v", err)
	}
	s, err = receipt.LoadTrustStore(storePath)
	if err != nil {
		t.Fatal(err)
	}
	if state, _, err := s.Evaluate(pub2); err != nil || state != receipt.TrustStateActive {
		t.Fatalf("new key state = %s, %v", state, err)
	}
	if state, _, err := s.Evaluate(pub1); err == nil || state != receipt.TrustStateRevoked {
		t.Fatalf("revoked key must stay revoked after rotate: %s, %v", state, err)
	}
}
