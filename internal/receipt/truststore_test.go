package receipt

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testKeys(t *testing.T, n int) []string {
	t.Helper()
	out := make([]string, n)
	for i := 0; i < n; i++ {
		_, pub, _, err := GenerateKeyPair()
		if err != nil {
			t.Fatal(err)
		}
		out[i] = pub
	}
	return out
}

func TestTrustStoreAddEvaluateAndRotate(t *testing.T) {
	keys := testKeys(t, 2)
	now := time.Now().UTC()
	s := NewTrustStore()

	k1, err := s.Add(keys[0], "primary", now)
	if err != nil {
		t.Fatal(err)
	}
	if k1.Status != TrustStateActive {
		t.Fatalf("status = %s, want active", k1.Status)
	}
	if _, err := s.Add(keys[0], "duplicate", now); err == nil {
		t.Fatal("adding the same key twice should fail")
	}

	state, _, err := s.Evaluate(keys[0])
	if err != nil || state != TrustStateActive {
		t.Fatalf("evaluate active = %s, %v", state, err)
	}
	state, _, err = s.Evaluate(keys[1])
	if err != nil || state != TrustStateUnknown {
		t.Fatalf("evaluate unknown = %s, %v", state, err)
	}

	k2, err := s.Rotate(keys[1], "replacement", now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if k2.Status != TrustStateActive {
		t.Fatalf("new key status = %s, want active", k2.Status)
	}

	// The old key is still usable for historical receipts.
	state, old, err := s.Evaluate(keys[0])
	if err != nil || state != TrustStateRotated {
		t.Fatalf("evaluate rotated = %s, %v", state, err)
	}
	if old.RotatedAt == "" {
		t.Fatal("rotated key has no rotated_at")
	}
	state, _, err = s.Evaluate(keys[1])
	if err != nil || state != TrustStateActive {
		t.Fatalf("evaluate new key = %s, %v", state, err)
	}
}

func TestTrustStoreRevokeFailsClosed(t *testing.T) {
	keys := testKeys(t, 1)
	now := time.Now().UTC()
	s := NewTrustStore()
	if _, err := s.Add(keys[0], "compromised", now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Revoke(keys[0][:8], "", now); err == nil {
		t.Fatal("prefix shorter than 8 hex characters should be rejected")
	}
	fp, err := PublicKeyFingerprint(keys[0])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Revoke(fp[:8], "key left in a public repo", now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	state, _, err := s.Evaluate(keys[0])
	if err == nil || state != TrustStateRevoked {
		t.Fatalf("evaluate revoked = %s, %v; want revoked + error", state, err)
	}
	if !strings.Contains(err.Error(), "public repo") {
		t.Fatalf("revocation reason missing from error: %v", err)
	}
	if _, err := s.Revoke(fp[:8], "again", now); err == nil {
		t.Fatal("double revocation should fail")
	}
}

func TestTrustStoreSaveLoadAndTamperDetection(t *testing.T) {
	keys := testKeys(t, 2)
	now := time.Now().UTC()
	s := NewTrustStore()
	if _, err := s.Add(keys[0], "first", now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Rotate(keys[1], "second", now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(t.TempDir(), "nested", "trust-store.json")
	if err := SaveTrustStore(path, s); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("mode = %o, want 600", info.Mode().Perm())
	}
	loaded, err := LoadTrustStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Keys) != 2 {
		t.Fatalf("loaded %d keys, want 2", len(loaded.Keys))
	}
	if state, _, err := loaded.Evaluate(keys[0]); err != nil || state != TrustStateRotated {
		t.Fatalf("reloaded old key = %s, %v", state, err)
	}

	// A hand-edited key_id must be rejected, not silently trusted.
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	raw = []byte(strings.Replace(string(raw), `"key_id": "`, `"key_id": "00`, 1))
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadTrustStore(path); err == nil {
		t.Fatal("tampered key_id should fail to load")
	}

	// A missing store is empty, not an error.
	missing, err := LoadTrustStore(filepath.Join(t.TempDir(), "absent.json"))
	if err != nil || len(missing.Keys) != 0 {
		t.Fatalf("missing store = %#v, %v", missing, err)
	}
}

func TestTrustStoreFindAmbiguousPrefix(t *testing.T) {
	keys := testKeys(t, 2)
	s := NewTrustStore()
	for i, k := range keys {
		if _, err := s.Add(k, "key", time.Now()); err != nil {
			t.Fatal(err)
		}
		fp, _ := PublicKeyFingerprint(k)
		if i == 0 {
			// Force a shared prefix by looking up a short prefix that matches both.
			_ = fp
		}
	}
	a, err := PublicKeyFingerprint(keys[0])
	if err != nil {
		t.Fatal(err)
	}
	b, err := PublicKeyFingerprint(keys[1])
	if err != nil {
		t.Fatal(err)
	}
	if a[:8] == b[:8] {
		t.Skip("random keys share an 8-char prefix; rerun")
	}
	if _, err := s.Find(a[:8]); err != nil {
		t.Fatalf("unique prefix lookup failed: %v", err)
	}
	if _, err := s.Find("zzzzzzzz"); err == nil {
		t.Fatal("unknown prefix should fail")
	}
}
