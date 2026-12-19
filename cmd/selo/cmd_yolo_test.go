package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestYoloPresetFor(t *testing.T) {
	cases := []struct {
		agent, command, binary, script string
		wantErr                        bool
	}{
		{"claude", "", "claude", "--dangerously-skip-permissions", false},
		{"codex", "", "codex", "--full-auto", false},
		{"opencode", "", "opencode", "--dangerously-skip-permissions", false},
		{"unknown", "", "", "", true},
		{"", "my-agent", "my-agent", "--dangerously-skip-permissions", false},
		{"", "my agent", "", "", true},
	}
	for _, c := range cases {
		p, err := yoloPresetFor(c.agent, c.command)
		if c.wantErr {
			if err == nil {
				t.Errorf("agent=%q command=%q: expected error", c.agent, c.command)
			}
			continue
		}
		if err != nil {
			t.Errorf("agent=%q command=%q: %v", c.agent, c.command, err)
			continue
		}
		if p.binary != c.binary || !strings.Contains(p.script, c.script) {
			t.Errorf("agent=%q: binary=%q script=%q", c.agent, p.binary, p.script)
		}
	}
}

func TestYoloShimDoesNotInterpolateGoal(t *testing.T) {
	p, err := yoloPresetFor("claude", "")
	if err != nil {
		t.Fatal(err)
	}
	script := yoloShim(p)
	if !strings.Contains(script, `sed -n 's/^goal: //p'`) {
		t.Fatalf("shim does not read the goal from the task file: %s", script)
	}
	if strings.Contains(script, "SELO_YOLO_GOAL=\"") {
		t.Fatal("shim embeds the goal in shell source")
	}
	if !strings.Contains(script, `--dangerously-skip-permissions`) {
		t.Fatal("shim does not disable permission prompts")
	}
}

func TestYoloDrivesRealPipeline(t *testing.T) {
	// The wrapper must delegate to selo run, not reimplement checks.
	dir := t.TempDir()
	oldCfg, oldAgent, oldSigner, oldAllow, oldDry := globalCfgFile, yoloAgent, yoloSigner, yoloAllowFileSigner, yoloDryRun
	defer func() {
		globalCfgFile, yoloAgent, yoloSigner, yoloAllowFileSigner, yoloDryRun = oldCfg, oldAgent, oldSigner, oldAllow, oldDry
	}()

	yoloAgent = "claude"
	yoloSigner = "command"
	yoloAllowFileSigner = false
	yoloDryRun = true

	// Absolute config path makes findBaseDir resolve to the temp dir without
	// changing the process cwd (other tests run in parallel).
	if err := os.MkdirAll(filepath.Join(dir, "config"), 0700); err != nil {
		t.Fatal(err)
	}
	globalCfgFile = filepath.Join(dir, "config", "selo.yaml")
	if err := yoloCmd.RunE(yoloCmd, []string{"do the thing"}); err != nil {
		t.Fatalf("dry run: %v", err)
	}
	entries, err := os.ReadDir(filepath.Join(dir, "runs", "yolo"))
	if err != nil || len(entries) == 0 {
		t.Fatalf("no generated files: %v %v", entries, err)
	}
}
