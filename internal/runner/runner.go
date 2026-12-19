package runner

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// RunnerMode specifies how the C1 Loop is executed.
type RunnerMode string

const (
	ModeReal RunnerMode = "real"
	ModeMock RunnerMode = "mock"
)

// BinaryKind describes the type of C1 binary discovered.
type BinaryKind string

const (
	BinaryKindRealC1   BinaryKind = "real_c1"
	BinaryKindShim     BinaryKind = "shim"
	BinaryKindOpenCode BinaryKind = "opencode"
	BinaryKindUnknown  BinaryKind = "unknown"
)

// signingEnvDenylist lists environment variables that must never reach the
// agent subprocess. SELO_SIGNING_KEY is the Ed25519 seed that attests to the
// receipt; a process that can read it can forge a receipt that still passes
// `selo verify --pubkey <owner>`. The audited agent must not hold the key that
// vouches for its own behavior — see SECURITY.md, "Threat model".
var signingEnvDenylist = map[string]bool{
	"SELO_SIGNING_KEY":         true,
	"SELO_ALLOW_EPHEMERAL_KEY": true,
	// A YOLO agent with host access must not be able to invoke the external
	// signer itself and mint a receipt that claims a trusted key source.
	"SELO_SIGNER":         true,
	"SELO_SIGNER_COMMAND": true,
	"SELO_SIGNER_PUBKEY":  true,
}

// agentEnv returns the host environment with signing material removed, so the
// agent inherits PATH/HOME/etc. and its own credentials but never the key that
// signs its receipt. Callers append their own C1_* variables after this.
func agentEnv() []string {
	src := os.Environ()
	out := make([]string, 0, len(src))
	for _, kv := range src {
		if k, _, ok := strings.Cut(kv, "="); ok && signingEnvDenylist[k] {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// RunnerConfig holds the command template for the real runner mode.
type RunnerConfig struct {
	Command string   // e.g. "c1" or "opencode"
	Args    []string // e.g. ["loop", "--task-file", "{{task_file}}", "--workdir", "{{worktree}}"]
}

// C1Result captures the outcome of running a C1 Loop.
type C1Result struct {
	ExitCode   int
	Stdout     string
	Stderr     string
	Duration   time.Duration
	TimedOut   bool
	Cancelled  bool
	TestOutput string
	Diff       string
	CommandLog string // the actual command that was run
	Mode       RunnerMode
}

// C1LoopRunner runs the C1 Loop as a subprocess with the given prompt/task.
type C1LoopRunner struct {
	WorkDir    string // working directory (worktree)
	TaskPath   string // path to task.md
	MaxMinutes int
	StopFile   string
	Mode       RunnerMode
	Config     RunnerConfig
	BaseDir    string // Selo base directory (for resolving relative command paths)
}

// NewC1LoopRunner creates a new runner with the given mode and config.
// If config is nil or empty, it defaults to mock mode.
// baseDir is the Selo base directory, used to resolve relative command paths.
func NewC1LoopRunner(workDir, taskPath string, maxMinutes int, stopFile string, mode RunnerMode, config RunnerConfig) *C1LoopRunner {
	baseDir, _ := os.Getwd()
	return &C1LoopRunner{
		WorkDir:    workDir,
		TaskPath:   taskPath,
		MaxMinutes: maxMinutes,
		StopFile:   stopFile,
		Mode:       mode,
		Config:     config,
		BaseDir:    baseDir,
	}
}

// NewMockRunner creates a runner in mock mode.
func NewMockRunner(workDir, taskPath string, maxMinutes int, stopFile string) *C1LoopRunner {
	return NewC1LoopRunner(workDir, taskPath, maxMinutes, stopFile, ModeMock, RunnerConfig{})
}

// Run executes the C1 Loop with a timeout, dispatching to real or mock mode.
// The provided context can be cancelled to terminate the agent process immediately.
func (r *C1LoopRunner) Run(ctx context.Context) *C1Result {
	if r.Mode == ModeReal && r.Config.Command != "" {
		return r.runReal(ctx)
	}
	return r.runMock(ctx)
}

// runReal executes the configured command with template substitution.
func (r *C1LoopRunner) runReal(ctx context.Context) *C1Result {
	result := &C1Result{Mode: ModeReal}
	start := time.Now()

	// Build command line with template substitution
	subst := func(s string) string {
		s = strings.ReplaceAll(s, "{{task_file}}", r.TaskPath)
		s = strings.ReplaceAll(s, "{{worktree}}", r.WorkDir)
		s = strings.ReplaceAll(s, "{{task_id}}", filepathBase(r.TaskPath))
		s = strings.ReplaceAll(s, "{{max_minutes}}", fmt.Sprintf("%d", r.MaxMinutes))
		return s
	}

	fullArgs := make([]string, len(r.Config.Args))
	for i, arg := range r.Config.Args {
		fullArgs[i] = subst(arg)
	}

	result.CommandLog = fmt.Sprintf("%s %s", r.Config.Command, strings.Join(fullArgs, " "))

	// Resolve relative command paths against the base directory
	cmdPath := r.Config.Command
	if strings.HasPrefix(cmdPath, "./") || strings.HasPrefix(cmdPath, "../") {
		if r.BaseDir != "" {
			cmdPath = filepathAbs(filepathJoin(r.BaseDir, cmdPath))
		}
	}

	cmd := exec.CommandContext(ctx, cmdPath, fullArgs...)
	cmd.Dir = r.WorkDir
	cmd.Env = append(agentEnv(),
		fmt.Sprintf("C1_TASK=%s", r.TaskPath),
		fmt.Sprintf("C1_WORKDIR=%s", r.WorkDir),
		fmt.Sprintf("C1_MAX_MINUTES=%d", r.MaxMinutes),
	)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		result.Stderr = err.Error()
		result.ExitCode = -1
		result.Duration = time.Since(start)
		return result
	}

	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()

	timeout := time.Duration(r.MaxMinutes) * time.Minute
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case err := <-done:
		timer.Stop()
		result.Stdout = stdout.String()
		result.Stderr = stderr.String()
		result.Duration = time.Since(start)
		if err != nil {
			if ctx.Err() == context.Canceled {
				result.Cancelled = true
				result.ExitCode = -1
			} else if exitErr, ok := err.(*exec.ExitError); ok {
				result.ExitCode = exitErr.ExitCode()
			} else {
				result.ExitCode = -1
			}
		} else {
			result.ExitCode = 0
		}

	case <-timer.C:
		cmd.Process.Kill()
		<-done
		result.Stdout = stdout.String()
		result.Stderr = stderr.String()
		result.Duration = time.Since(start)
		result.TimedOut = true
		result.ExitCode = -1

	case <-ctx.Done():
		cmd.Process.Kill()
		<-done
		result.Stdout = stdout.String()
		result.Stderr = stderr.String()
		result.Duration = time.Since(start)
		result.Cancelled = true
		result.ExitCode = -1
	}

	return result
}

// runMock executes the placeholder echo command (Phase 0 behavior).
func (r *C1LoopRunner) runMock(ctx context.Context) *C1Result {
	result := &C1Result{Mode: ModeMock}
	start := time.Now()

	mockCmd := fmt.Sprintf("echo 'C1 Loop mock mode: task=%s workdir=%s'; echo 'No changes made.'", r.TaskPath, r.WorkDir)
	result.CommandLog = mockCmd

	cmd := exec.CommandContext(ctx, "sh", "-c", mockCmd)
	cmd.Dir = r.WorkDir
	cmd.Env = append(agentEnv(),
		fmt.Sprintf("C1_TASK=%s", r.TaskPath),
		fmt.Sprintf("C1_WORKDIR=%s", r.WorkDir),
		fmt.Sprintf("C1_MAX_MINUTES=%d", r.MaxMinutes),
	)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		result.Stderr = err.Error()
		result.ExitCode = -1
		result.Duration = time.Since(start)
		return result
	}

	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()

	timeout := time.Duration(r.MaxMinutes) * time.Minute
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case err := <-done:
		timer.Stop()
		result.Stdout = stdout.String()
		result.Stderr = stderr.String()
		result.Duration = time.Since(start)
		if err != nil {
			if ctx.Err() == context.Canceled {
				result.Cancelled = true
				result.ExitCode = -1
			} else if exitErr, ok := err.(*exec.ExitError); ok {
				result.ExitCode = exitErr.ExitCode()
			} else {
				result.ExitCode = -1
			}
		} else {
			result.ExitCode = 0
		}
	case <-timer.C:
		cmd.Process.Kill()
		<-done
		result.Stdout = stdout.String()
		result.Stderr = stderr.String()
		result.Duration = time.Since(start)
		result.TimedOut = true
		result.ExitCode = -1
	case <-ctx.Done():
		cmd.Process.Kill()
		<-done
		result.Stdout = stdout.String()
		result.Stderr = stderr.String()
		result.Duration = time.Since(start)
		result.Cancelled = true
		result.ExitCode = -1
	}

	return result
}

// filepathAbs is a simple absolutize helper (no external deps).
func filepathAbs(path string) string {
	if len(path) > 0 && path[0] == '/' {
		return path
	}
	wd, _ := os.Getwd()
	if wd != "" {
		return filepathJoin(wd, path)
	}
	return path
}

// filepathJoin joins path elements with "/".
func filepathJoin(elem ...string) string {
	var result string
	for _, e := range elem {
		if result == "" {
			result = strings.TrimRight(e, "/")
		} else {
			result = result + "/" + strings.Trim(e, "/")
		}
	}
	return result
}

// filepathBase returns the base name (without extension) of a file path.
func filepathBase(path string) string {
	// Find last / or \
	idx := strings.LastIndexAny(path, "/\\")
	if idx >= 0 {
		path = path[idx+1:]
	}
	// Remove extension
	if dot := strings.LastIndex(path, "."); dot > 0 {
		path = path[:dot]
	}
	return path
}

// CaptureDiff runs git diff HEAD to capture all changes (staged and unstaged) in the worktree.
func CaptureDiff(workDir string) string {
	// Try git diff HEAD first (catches staged + unstaged)
	cmd := exec.Command("git", "diff", "HEAD", "--no-color")
	cmd.Dir = workDir
	out, err := cmd.Output()
	if err == nil && len(out) > 0 {
		return string(out)
	}
	// Fall back to git diff (unstaged only) if HEAD diff fails
	cmd2 := exec.Command("git", "diff", "--no-color")
	cmd2.Dir = workDir
	out2, err2 := cmd2.Output()
	if err2 != nil {
		return fmt.Sprintf("(error capturing diff: %v)", err2)
	}
	return string(out2)
}

// CaptureBaseCommit returns the current HEAD commit hash of the worktree.
func CaptureBaseCommit(workDir string) string {
	cmd := exec.Command("git", "rev-parse", "HEAD")
	cmd.Dir = workDir
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// CaptureTestOutput runs a test command and captures the result.
// ExitCodeNotRun is recorded for a configured command that never ran (an empty
// command string, or a binary that could not be started). It is deliberately not
// 0, so a command that did not run can never be counted as passing.
const ExitCodeNotRun = -1

// CaptureTestOutput runs each configured command in workDir and returns the
// combined output. It discards exit codes; use CaptureTestResults whenever the
// caller needs to know whether the commands actually passed.
func CaptureTestOutput(workDir string, commands []string) string {
	out, _ := CaptureTestResults(workDir, commands)
	return out
}

// CaptureTestResults runs each configured command in workDir and returns the
// combined output plus the exit code of every command, in the same order as the
// commands slice.
//
// Pass/fail is decided from the exit status, never from parsing output text. An
// earlier version counted output lines containing "PASS" or starting with "ok ",
// which reported "3 tests passed" for a command that had exited non-zero, and
// reported nothing at all for pytest's lowercase "1 passed" — so the field was
// wrong in both directions on a receipt whose whole purpose is to be honest.
func CaptureTestResults(workDir string, commands []string) (string, []int) {
	var all bytes.Buffer
	codes := make([]int, 0, len(commands))
	for _, cmdStr := range commands {
		all.WriteString(fmt.Sprintf("$ %s\n", cmdStr))
		parts := strings.Fields(cmdStr)
		if len(parts) == 0 {
			// Nothing to execute: record it rather than dropping it, so the
			// codes stay aligned with the configured commands.
			codes = append(codes, ExitCodeNotRun)
			continue
		}
		cmd := exec.Command(parts[0], parts[1:]...)
		cmd.Dir = workDir
		out, err := cmd.CombinedOutput()
		all.Write(out)
		if err != nil {
			if cmd.ProcessState != nil {
				code := cmd.ProcessState.ExitCode()
				codes = append(codes, code)
				all.WriteString(fmt.Sprintf("\n[exit code: %d]\n", code))
			} else {
				codes = append(codes, ExitCodeNotRun)
				all.WriteString(fmt.Sprintf("\n[error: %v]\n", err))
			}
			continue
		}
		codes = append(codes, 0)
	}
	return all.String(), codes
}

// RunForbiddenClaimsScan checks for forbidden terms in the worktree.
//
// The scan runs in-process, over the same file set and with the same matcher as
// RunForbiddenClaimsScanDiffScoped. An earlier version shelled out to
// `grep -rni --include=...` and ignored the error, so on a host without grep —
// or with a grep that rejected the arguments — every term was silently skipped
// and the control failed open. It also matched plain substrings over a fixed
// extension allowlist, so an evasion variant (pr0duct1on_ready) or a claim in a
// file outside that list was caught only when a diff happened to be available.
func RunForbiddenClaimsScan(workDir string, forbiddenTerms []string) ([]string, error) {
	if len(forbiddenTerms) == 0 {
		return nil, nil
	}
	patterns, err := compileClaimPatterns(forbiddenTerms)
	if err != nil {
		return nil, err
	}
	relPaths, err := walkWorktreeFiles(workDir)
	if err != nil {
		return nil, err
	}
	return scanFilesForClaims(workDir, relPaths, forbiddenTerms, patterns), nil
}

// secretScanPatterns are the secret detectors used by every secret scan.
//
// They are Go regexps evaluated in-process. An earlier version shelled out to
// `grep -E` with GNU-only syntax (\b, \s and (?:...)), none of which is valid
// POSIX ERE: on BSD/macOS grep those patterns either errored or silently failed
// to match, so the scan reported zero hits and the control failed open.
var secretScanPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)-----BEGIN\s+(RSA|OPENSSH|EC|DSA|PGP)\s+PRIVATE\s+KEY-----`),
	regexp.MustCompile(`(?i)(?:api[_-]?key|secret|token|password)\s*[:=]\s*['"][^'"]+['"]`),
	regexp.MustCompile(`(?i)\bAKIA[0-9A-Z]{16}\b`),
	regexp.MustCompile(`(?i)\bgh[pousr]_[A-Za-z0-9]{36}\b`),
	regexp.MustCompile(`(?i)\bxox[bpars]-[A-Za-z0-9-]{10,}\b`),
	regexp.MustCompile(`(?i)\bAIza[0-9A-Za-z_-]{35}\b`),
	regexp.MustCompile(`(?i)\bsk-[A-Za-z0-9]{20,}\b`),
}

// maxSecretScanFileBytes caps per-file secret scanning so a huge generated file
// cannot stall the audit.
const maxSecretScanFileBytes = 1 << 20

// scanFilesForSecrets scans relPaths (relative to workDir) line by line and
// returns one "rel:lineno:text" hit per matching line.
func scanFilesForSecrets(workDir string, relPaths []string) []string {
	var hits []string
	for _, rel := range relPaths {
		path := filepath.Join(workDir, rel)
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() > maxSecretScanFileBytes {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		for i, line := range strings.Split(string(data), "\n") {
			if line == "" {
				continue
			}
			for _, re := range secretScanPatterns {
				if re.MatchString(line) {
					hits = append(hits, fmt.Sprintf("%s:%d: %s", rel, i+1, strings.TrimSpace(line)))
					break
				}
			}
		}
	}
	return hits
}

// walkWorktreeFiles returns every file in workDir, relative to workDir, skipping
// the .git directory. Shared by the secret and forbidden-claim scans so the two
// cannot drift apart on which files they consider.
func walkWorktreeFiles(workDir string) ([]string, error) {
	var relPaths []string
	err := filepath.WalkDir(workDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return fs.SkipDir
			}
			return nil
		}
		rel, relErr := filepath.Rel(workDir, path)
		if relErr != nil {
			return nil
		}
		relPaths = append(relPaths, rel)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return relPaths, nil
}

// RunSecretScan runs the secret pattern scan over the whole worktree.
func RunSecretScan(workDir string) ([]string, error) {
	relPaths, err := walkWorktreeFiles(workDir)
	if err != nil {
		return nil, err
	}
	return scanFilesForSecrets(workDir, relPaths), nil
}

// maxClaimScanFileBytes caps per-file claim scanning so a huge generated file
// cannot stall the audit.
const maxClaimScanFileBytes = 1 << 20

// claimEvasions maps letters to the characters commonly substituted for them
// when an agent tries to slip a forbidden claim past a substring scan.
var claimEvasions = map[rune]string{
	'a': "aA4@", 'b': "bB8", 'e': "eE3", 'g': "gG9", 'i': "iI1l|!",
	'l': "lL1|", 'o': "oO0", 's': "sS5$", 't': "tT7", 'z': "zZ2",
}

// compileClaimPattern builds a case-insensitive regexp for a forbidden claim
// that also matches common evasion substitutions (pr0duct1on_ready, zero-width
// characters between letters, and similar tricks a substring grep would miss).
func compileClaimPattern(term string) (*regexp.Regexp, error) {
	var b strings.Builder
	b.WriteString("(?i)")
	for _, r := range strings.ToLower(term) {
		b.WriteString("[\\x{200b}\\x{200c}\\x{200d}\\x{feff}]*")
		if class, ok := claimEvasions[r]; ok {
			b.WriteString("[" + class + "]")
		} else {
			b.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	return regexp.Compile(b.String())
}

// compileClaimPatterns compiles every forbidden term up front so a bad term is
// reported instead of being skipped.
func compileClaimPatterns(terms []string) ([]*regexp.Regexp, error) {
	patterns := make([]*regexp.Regexp, 0, len(terms))
	for _, term := range terms {
		re, err := compileClaimPattern(term)
		if err != nil {
			return nil, fmt.Errorf("compile claim pattern for %q: %w", term, err)
		}
		patterns = append(patterns, re)
	}
	return patterns, nil
}

// scanFilesForClaims scans relPaths (relative to workDir) line by line and
// returns one "term: rel:lineno:text" hit per matching line. Both the full
// worktree scan and the diff-scoped scan go through here, so they cannot
// disagree about what counts as a hit.
func scanFilesForClaims(workDir string, relPaths, terms []string, patterns []*regexp.Regexp) []string {
	var hits []string
	for _, rel := range relPaths {
		path := filepath.Join(workDir, rel)
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() > maxClaimScanFileBytes {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		for i, line := range strings.Split(string(data), "\n") {
			if line == "" {
				continue
			}
			for j, term := range terms {
				if patterns[j].MatchString(line) {
					hits = append(hits, fmt.Sprintf("%s: %s:%d: %s", term, rel, i+1, strings.TrimSpace(line)))
				}
			}
		}
	}
	return hits
}

// GetChangedFiles extracts repo-relative changed file paths (b/ side)
// from a unified diff. workDir is reserved for a future git fallback.
func GetChangedFiles(workDir, diff string) ([]string, error) {
	var files []string
	seen := map[string]bool{}
	for _, line := range strings.Split(diff, "\n") {
		if !strings.HasPrefix(line, "diff --git") {
			continue
		}
		parts := strings.Fields(line)
		if len(parts) < 3 {
			continue
		}
		p := strings.TrimPrefix(parts[len(parts)-1], "b/")
		if p != "" && !seen[p] {
			seen[p] = true
			files = append(files, p)
		}
	}
	return files, nil
}

// RunForbiddenClaimsScanDiffScoped scans only changed files for forbidden terms.
// Falls back to a full worktree scan when changedFiles is empty.
func RunForbiddenClaimsScanDiffScoped(workDir string, forbiddenTerms, changedFiles []string) ([]string, error) {
	if len(changedFiles) == 0 {
		return RunForbiddenClaimsScan(workDir, forbiddenTerms)
	}
	patterns, err := compileClaimPatterns(forbiddenTerms)
	if err != nil {
		return nil, err
	}
	return scanFilesForClaims(workDir, changedFiles, forbiddenTerms, patterns), nil
}

// RunSecretScanDiffScoped runs the secret patterns over changed files only.
// Falls back to a full worktree scan when changedFiles is empty.
//
// It uses the full pattern set. An earlier version used a reduced two-pattern
// set, so runs scanned for hardcoded credentials but never for AWS, GitHub,
// Slack, Google or OpenAI tokens — the detectors existed but were unreachable
// from the run path.
func RunSecretScanDiffScoped(workDir string, changedFiles []string) ([]string, error) {
	if len(changedFiles) == 0 {
		return RunSecretScan(workDir)
	}
	return scanFilesForSecrets(workDir, changedFiles), nil
}

// CheckForbiddenFileEdit checks if any files outside allowed_files or inside forbidden_files were modified.
func CheckForbiddenFileEdit(diff, workDir string, allowedFiles, forbiddenFiles []string) (bool, string) {
	if diff == "" {
		return false, ""
	}
	lines := strings.Split(diff, "\n")
	for _, line := range lines {
		if !strings.HasPrefix(line, "diff --git") {
			continue
		}
		// Extract the file path (second path after "b/")
		parts := strings.Split(line, " ")
		if len(parts) < 3 {
			continue
		}
		filePath := strings.TrimPrefix(parts[len(parts)-1], "b/")

		// Check if file is in the forbidden list
		for _, forbidden := range forbiddenFiles {
			if strings.Contains(filePath, forbidden) {
				return true, fmt.Sprintf("forbidden file modified: %s (matches: %s)", filePath, forbidden)
			}
		}

		// Check if file is in the allowed list (if allowed list is non-empty)
		if len(allowedFiles) > 0 && !pathInAllowlist(filePath, allowedFiles) {
			return true, fmt.Sprintf("file outside allowed scope: %s", filePath)
		}
	}
	return false, ""
}

// pathInAllowlist reports whether relPath (repo-relative, slash-separated)
// matches any allowlist pattern. A pattern matches by exact path, glob
// (filepath.Match), or as a directory prefix: "src/", "src", "src/*" and
// "src/**" all allow everything under src/.
func pathInAllowlist(relPath string, patterns []string) bool {
	relPath = filepath.ToSlash(relPath)
	for _, pattern := range patterns {
		pattern = strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(pattern)), "./")
		if pattern == "" {
			continue
		}
		if relPath == pattern {
			return true
		}
		if strings.HasSuffix(pattern, "/**") {
			if strings.HasPrefix(relPath, strings.TrimSuffix(pattern, "**")) {
				return true
			}
			continue
		}
		if matched, err := filepath.Match(pattern, relPath); err == nil && matched {
			return true
		}
		if !strings.ContainsAny(pattern, "*?[") || strings.HasSuffix(pattern, "/") || strings.HasSuffix(pattern, "/*") {
			dir := strings.TrimSuffix(strings.TrimSuffix(pattern, "*"), "/")
			if strings.HasPrefix(relPath, dir+"/") {
				return true
			}
		}
	}
	return false
}

// C1BinaryInfo holds the result of binary discovery.
type C1BinaryInfo struct {
	Path     string     `json:"path"`
	Kind     BinaryKind `json:"kind"`
	Version  string     `json:"version"`
	Verified bool       `json:"verified"`
}

// DiscoverC1Binary finds the C1 Loop binary.
// It checks the explicit path first, then searches PATH.
// Returns the absolute path to the binary, or empty string if not found.
func DiscoverC1Binary(explicitPath string) string {
	info := DiscoverC1BinaryWithKind(explicitPath, false)
	return info.Path
}

// DiscoverC1BinaryWithKind finds the C1 Loop binary and returns metadata.
// If allowShim is true, c1-loop.sh is accepted; otherwise it is rejected.
// Preferred order:
//  1. explicit config runner.command
//  2. SELO_C1_BIN env var
//  3. SELO_OPENCODE_BIN env var
//  4. PATH lookup for c1
//  5. PATH lookup for opencode
//  6. PATH lookup for c1-loop / c1-loop.sh (only if allowShim)
func DiscoverC1BinaryWithKind(explicitPath string, allowShim bool) C1BinaryInfo {
	// 1. Explicit path from config
	if explicitPath != "" {
		if isExecutable(explicitPath) {
			info := C1BinaryInfo{Path: explicitPath, Verified: true}
			info.Kind, info.Version = classifyAndVersion(explicitPath)
			return info
		}
		absPath := filepathAbs(explicitPath)
		if absPath != explicitPath && isExecutable(absPath) {
			info := C1BinaryInfo{Path: absPath, Verified: true}
			info.Kind, info.Version = classifyAndVersion(absPath)
			return info
		}
		return C1BinaryInfo{Kind: BinaryKindUnknown}
	}

	// 2. Environment variable SELO_C1_BIN
	envPath := os.Getenv("SELO_C1_BIN")
	if envPath != "" {
		if isExecutable(envPath) {
			info := C1BinaryInfo{Path: envPath, Verified: true}
			info.Kind, info.Version = classifyAndVersion(envPath)
			return info
		}
		absEnv := filepathAbs(envPath)
		if absEnv != envPath && isExecutable(absEnv) {
			info := C1BinaryInfo{Path: absEnv, Verified: true}
			info.Kind, info.Version = classifyAndVersion(absEnv)
			return info
		}
	}

	// 3. Environment variable SELO_OPENCODE_BIN
	ocEnvPath := os.Getenv("SELO_OPENCODE_BIN")
	if ocEnvPath != "" {
		if isExecutable(ocEnvPath) {
			info := C1BinaryInfo{Path: ocEnvPath, Verified: true}
			info.Kind, info.Version = classifyAndVersion(ocEnvPath)
			return info
		}
		absOC := filepathAbs(ocEnvPath)
		if absOC != ocEnvPath && isExecutable(absOC) {
			info := C1BinaryInfo{Path: absOC, Verified: true}
			info.Kind, info.Version = classifyAndVersion(absOC)
			return info
		}
	}

	// 4-6. PATH lookup
	candidates := []string{"c1", "opencode"}
	if allowShim {
		candidates = append(candidates, "c1-loop", "c1-loop.sh")
	}

	for _, name := range candidates {
		path, err := exec.LookPath(name)
		if err == nil && isExecutable(path) {
			info := C1BinaryInfo{Path: path, Verified: true}
			info.Kind, info.Version = classifyAndVersion(path)
			return info
		}
	}

	return C1BinaryInfo{Kind: BinaryKindUnknown}
}

// DiscoverOpenCodeBinary finds the OpenCode binary specifically.
// Checks SELO_OPENCODE_BIN env var first, then PATH for opencode.
func DiscoverOpenCodeBinary() C1BinaryInfo {
	// 1. Environment variable SELO_OPENCODE_BIN
	ocEnvPath := os.Getenv("SELO_OPENCODE_BIN")
	if ocEnvPath != "" {
		if isExecutable(ocEnvPath) {
			info := C1BinaryInfo{Path: ocEnvPath, Verified: true}
			info.Kind, info.Version = classifyAndVersion(ocEnvPath)
			return info
		}
		absOC := filepathAbs(ocEnvPath)
		if absOC != ocEnvPath && isExecutable(absOC) {
			info := C1BinaryInfo{Path: absOC, Verified: true}
			info.Kind, info.Version = classifyAndVersion(absOC)
			return info
		}
	}

	// 2. PATH lookup for opencode
	path, err := exec.LookPath("opencode")
	if err == nil && isExecutable(path) {
		info := C1BinaryInfo{Path: path, Verified: true}
		info.Kind, info.Version = classifyAndVersion(path)
		return info
	}

	return C1BinaryInfo{Kind: BinaryKindUnknown}
}

// GetBinaryVersion runs the binary's version command and returns the output.
func GetBinaryVersion(binPath string) string {
	if binPath == "" {
		return ""
	}
	// Try --version first, then version subcommand
	for _, arg := range []string{"--version", "version"} {
		cmd := exec.Command(binPath, arg)
		out, err := cmd.Output()
		if err == nil {
			v := strings.TrimSpace(string(out))
			if v != "" {
				return v
			}
		}
	}
	return ""
}

// classifyAndVersion determines the binary kind and version.
func classifyAndVersion(binPath string) (BinaryKind, string) {
	baseName := filepathBase(binPath)
	kind := BinaryKindUnknown
	switch {
	case baseName == "c1":
		kind = BinaryKindRealC1
	case baseName == "opencode":
		kind = BinaryKindOpenCode
	case baseName == "c1-loop" || baseName == "c1-loop.sh":
		kind = BinaryKindShim
	case strings.HasPrefix(baseName, "c1_"):
		kind = BinaryKindRealC1
	}
	version := GetBinaryVersion(binPath)
	return kind, version
}

func isExecutable(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	// Check executable bit and not a directory
	return !info.IsDir() && (info.Mode().Perm()&0111 != 0)
}

// MapVerdict determines the appropriate verdict based on result, safety hits, and limits.
// This is the canonical verdict mapping for Phase 0.1+.
func MapVerdict(result *C1Result, safetyHits []string, limitViolation bool) string {
	// Safety violations take precedence
	if len(safetyHits) > 0 {
		for _, hit := range safetyHits {
			if strings.Contains(hit, "forbidden") || strings.Contains(hit, "secret") {
				return "FAILED_SAFETY"
			}
			if strings.Contains(hit, "exceeded") || strings.Contains(hit, "too many") {
				return "FAILED_LIMIT_EXCEEDED"
			}
		}
		// Non-critical safety hits → needs human review
		return "NEEDS_HUMAN"
	}

	if result.TimedOut {
		return "FAILED_TIMEOUT"
	}

	if limitViolation {
		return "FAILED_LIMIT_EXCEEDED"
	}

	// Non-zero exit with useful diff = partial failure
	if result.ExitCode != 0 {
		// If there's a meaningful diff, it's a partial failure (did work but tests fail)
		if len(result.Diff) > 50 {
			return "PARTIAL_FAILURE"
		}
		// No diff and exit non-zero = something went wrong
		// Check if there was some test output indicating failure
		if len(result.TestOutput) > 0 {
			return "PARTIAL_FAILURE"
		}
		// Otherwise it's a plain failure but not timeout/safety
		return "PARTIAL_FAILURE"
	}

	// Exit 0: check test output for failures
	if strings.Contains(result.TestOutput, "FAIL") || strings.Contains(result.TestOutput, "failed") {
		if len(result.Diff) > 50 {
			return "PARTIAL_FAILURE"
		}
		return "PARTIAL_FAILURE"
	}

	// Exit 0: check if anything actually happened
	if len(result.Diff) == 0 || len(result.Diff) < 50 {
		return "NOOP_WITH_RECEIPT"
	}

	return "SUCCESS_WITH_RECEIPT"
}
