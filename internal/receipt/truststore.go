package receipt

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Trust states for a key in a local trust store. Rotation is not revocation:
// receipts signed by a rotated key remain verifiable, but the key must not be
// used for new signatures. Revocation is absolute: even historical receipts
// fail verification once the key is revoked.
const (
	TrustStateActive  = "active"
	TrustStateRotated = "rotated"
	TrustStateRevoked = "revoked"
	TrustStateUnknown = "unknown"

	TrustStoreVersion = 1
)

// TrustedKey is one pinned signing key. KeyID is the SHA-256 fingerprint of
// the decoded Ed25519 public key, so it cannot be chosen by the person who
// writes the store.
type TrustedKey struct {
	KeyID     string `json:"key_id"`
	PublicKey string `json:"public_key"`
	Label     string `json:"label,omitempty"`
	AddedAt   string `json:"added_at"`
	Status    string `json:"status"`
	RotatedAt string `json:"rotated_at,omitempty"`
	RevokedAt string `json:"revoked_at,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

// TrustStore is the local set of keys a verifier is willing to accept. It is
// deliberately independent of the signing key: the signer can rotate without
// touching the trust store, and a verifier can revoke a key without access to
// the signer's private material.
type TrustStore struct {
	Version   int          `json:"version"`
	UpdatedAt string       `json:"updated_at"`
	Keys      []TrustedKey `json:"keys"`
}

// DefaultTrustStorePath returns ~/.selo/trust-store.json, or a relative path
// when the home directory cannot be determined.
func DefaultTrustStorePath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(".selo", "trust-store.json")
	}
	return filepath.Join(home, ".selo", "trust-store.json")
}

// NewTrustStore returns an empty, valid store.
func NewTrustStore() *TrustStore {
	return &TrustStore{Version: TrustStoreVersion, Keys: []TrustedKey{}}
}

// LoadTrustStore reads a store. A missing file is not an error: verification
// without a store keeps the existing pinned-key behavior.
func LoadTrustStore(path string) (*TrustStore, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return NewTrustStore(), nil
		}
		return nil, fmt.Errorf("read trust store: %w", err)
	}
	var s TrustStore
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("parse trust store: %w", err)
	}
	if s.Version != TrustStoreVersion {
		return nil, fmt.Errorf("unsupported trust store version %d (want %d)", s.Version, TrustStoreVersion)
	}
	if s.Keys == nil {
		s.Keys = []TrustedKey{}
	}
	for i, k := range s.Keys {
		fp, err := PublicKeyFingerprint(k.PublicKey)
		if err != nil {
			return nil, fmt.Errorf("trust store key %d: %w", i, err)
		}
		if k.KeyID != fp {
			return nil, fmt.Errorf("trust store key %d: key_id %q does not match the public key fingerprint %q (store tampered or hand-edited)", i, k.KeyID, fp)
		}
		switch k.Status {
		case TrustStateActive, TrustStateRotated, TrustStateRevoked:
		default:
			return nil, fmt.Errorf("trust store key %d: unknown status %q", i, k.Status)
		}
	}
	return &s, nil
}

// SaveTrustStore writes the store atomically with 0600 permissions.
func SaveTrustStore(path string, s *TrustStore) error {
	if s.Version == 0 {
		s.Version = TrustStoreVersion
	}
	if s.Version != TrustStoreVersion {
		return fmt.Errorf("unsupported trust store version %d", s.Version)
	}
	s.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	sort.SliceStable(s.Keys, func(i, j int) bool { return s.Keys[i].AddedAt < s.Keys[j].AddedAt })
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("encode trust store: %w", err)
	}
	data = append(data, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fmt.Errorf("create trust store directory: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".trust-store-*")
	if err != nil {
		return fmt.Errorf("create temporary trust store: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return fmt.Errorf("set trust store permissions: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("write trust store: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("sync trust store: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close trust store: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("replace trust store: %w", err)
	}
	return nil
}

// Find returns the key with the exact ID, or the single key whose ID starts
// with the supplied prefix. Prefixes shorter than 8 hex characters and
// ambiguous prefixes are rejected so `keys revoke` cannot hit the wrong key.
func (s *TrustStore) Find(id string) (*TrustedKey, error) {
	id = strings.ToLower(strings.TrimSpace(id))
	if id == "" {
		return nil, fmt.Errorf("empty key id")
	}
	var matches []*TrustedKey
	for i := range s.Keys {
		k := &s.Keys[i]
		if k.KeyID == id {
			return k, nil
		}
		if strings.HasPrefix(k.KeyID, id) {
			matches = append(matches, k)
		}
	}
	if len(id) < 8 {
		return nil, fmt.Errorf("key id prefix %q is too short (use at least 8 hex characters)", id)
	}
	if len(matches) == 0 {
		return nil, fmt.Errorf("key id %q is not in the trust store", id)
	}
	if len(matches) > 1 {
		return nil, fmt.Errorf("key id prefix %q is ambiguous (%d keys match)", id, len(matches))
	}
	return matches[0], nil
}

// Add pins a public key as active. Adding an already-trusted or revoked key is
// an error: use Rotate to move to a new key.
func (s *TrustStore) Add(pubB64, label string, now time.Time) (TrustedKey, error) {
	fp, err := PublicKeyFingerprint(pubB64)
	if err != nil {
		return TrustedKey{}, err
	}
	if existing, err := s.Find(fp); err == nil {
		return TrustedKey{}, fmt.Errorf("key %s is already in the trust store as %s", shortKeyID(existing.KeyID), existing.Status)
	}
	k := TrustedKey{
		KeyID:     fp,
		PublicKey: strings.TrimSpace(pubB64),
		Label:     strings.TrimSpace(label),
		AddedAt:   now.UTC().Format(time.RFC3339),
		Status:    TrustStateActive,
	}
	s.Keys = append(s.Keys, k)
	return k, nil
}

// Revoke marks a key revoked. Revocation is permanent in this store: the
// entry is kept so historical receipts can be rejected.
func (s *TrustStore) Revoke(id, reason string, now time.Time) (TrustedKey, error) {
	k, err := s.Find(id)
	if err != nil {
		return TrustedKey{}, err
	}
	if k.Status == TrustStateRevoked {
		return TrustedKey{}, fmt.Errorf("key %s is already revoked", shortKeyID(k.KeyID))
	}
	k.Status = TrustStateRevoked
	k.RevokedAt = now.UTC().Format(time.RFC3339)
	k.Reason = strings.TrimSpace(reason)
	return *k, nil
}

// Rotate retires every active key and pins the new key as active. Old keys
// remain in the store as rotated so historical receipts still verify.
func (s *TrustStore) Rotate(pubB64, label string, now time.Time) (TrustedKey, error) {
	fp, err := PublicKeyFingerprint(pubB64)
	if err != nil {
		return TrustedKey{}, err
	}
	if _, err := s.Find(fp); err == nil {
		return TrustedKey{}, fmt.Errorf("key %s is already in the trust store; rotate to a new key", shortKeyID(fp))
	}
	retired := now.UTC().Format(time.RFC3339)
	for i := range s.Keys {
		if s.Keys[i].Status == TrustStateActive {
			s.Keys[i].Status = TrustStateRotated
			s.Keys[i].RotatedAt = retired
		}
	}
	k := TrustedKey{
		KeyID:     fp,
		PublicKey: strings.TrimSpace(pubB64),
		Label:     strings.TrimSpace(label),
		AddedAt:   retired,
		Status:    TrustStateActive,
	}
	s.Keys = append(s.Keys, k)
	return k, nil
}

// Evaluate reports how a receipt's public key is regarded by the store.
// A revoked key is a hard error; a rotated key is reported as rotated, not
// rejected, so an old receipt remains verifiable after rotation. A key absent
// from the store is reported as unknown so the caller can decide whether to
// require an explicit trust decision.
func (s *TrustStore) Evaluate(pubB64 string) (string, TrustedKey, error) {
	fp, err := PublicKeyFingerprint(pubB64)
	if err != nil {
		return TrustStateUnknown, TrustedKey{}, err
	}
	for i := range s.Keys {
		k := s.Keys[i]
		if k.KeyID != fp {
			continue
		}
		switch k.Status {
		case TrustStateActive:
			return TrustStateActive, k, nil
		case TrustStateRotated:
			return TrustStateRotated, k, nil
		case TrustStateRevoked:
			return TrustStateRevoked, k, fmt.Errorf("signing key %s is revoked: %s", shortKeyID(k.KeyID), revocationReason(k))
		}
	}
	return TrustStateUnknown, TrustedKey{}, nil
}

func shortKeyID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

func revocationReason(k TrustedKey) string {
	if k.Reason != "" {
		return k.Reason
	}
	return "no reason recorded"
}
