package main

import (
	"strings"
	"testing"
)

func TestCheckSignerPolicy(t *testing.T) {
	cases := []struct {
		name    string
		policy  string
		source  string
		dev     bool
		allow   bool
		wantErr string
	}{
		{"default rejects file", "", "file", false, false, "requires an external signer"},
		{"default rejects keychain", "isolated", "keychain", false, false, "requires an external signer"},
		{"default accepts command", "", "command", false, false, ""},
		{"dev opts out", "", "file", true, false, ""},
		{"explicit file opt-out", "", "file", false, true, ""},
		{"attributable policy", "attributable", "file", false, false, ""},
		{"unknown policy", "bogus", "command", false, false, "unknown --signer-policy"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := checkSignerPolicy(c.policy, c.source, c.dev, c.allow)
			if c.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("err=%v, want substring %q", err, c.wantErr)
			}
		})
	}
}

func TestResolveSignerSource(t *testing.T) {
	oldFlag := runSigner
	t.Setenv("SELO_SIGNER", "")
	defer func() { runSigner = oldFlag }()

	runSigner = ""
	if got := resolveSignerSource(); got != "file" {
		t.Fatalf("default source = %q, want file", got)
	}
	t.Setenv("SELO_SIGNER", "command")
	if got := resolveSignerSource(); got != "command" {
		t.Fatalf("env source = %q, want command", got)
	}
	runSigner = "keychain"
	if got := resolveSignerSource(); got != "keychain" {
		t.Fatalf("flag source = %q, want keychain", got)
	}
}
