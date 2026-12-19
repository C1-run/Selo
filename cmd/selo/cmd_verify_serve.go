package main

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/C1-run/selo/internal/receipt"
	"github.com/spf13/cobra"
)

const maxVerifyBodyBytes = 1 << 20

var (
	verifyServeAddr         string
	verifyServeReceiptsDir  string
	verifyServeToken        string
	verifyServeOrigins      []string
	verifyServePubKey       string
	verifyServeTrustStore   string
	verifyServeRequireTrust bool
	verifyServeKeySource    string
	verifyServeRepoPath     string
)

var verifyServeCmd = &cobra.Command{
	Use:   "serve",
	Short: "Serve remote verification and a queryable receipt log over HTTP",
	Long: `Start a small HTTP verifier. Defaults to loopback only. Off-loopback
binds require SELO_VERIFY_TOKEN (or --token), and CORS is denied unless an
origin is explicitly allowed with --allow-origin.

  GET  /health              liveness
  POST /verify              verify a receipt or DSSE envelope
  GET  /receipts            query the local receipt archive
  GET  /receipts/{id}       fetch one receipt

This server verifies locally; it does not sign, and it does not trust a
caller-supplied verdict. A receipt with a revoked signing key fails even when
its signature is mathematically valid.`,
	RunE: runVerifyServe,
}

func init() {
	verifyServeCmd.Flags().StringVar(&verifyServeAddr, "addr", "127.0.0.1:8743", "Listen address (loopback by default)")
	verifyServeCmd.Flags().StringVar(&verifyServeReceiptsDir, "receipts-dir", "receipts", "Directory of archived receipt JSON files")
	verifyServeCmd.Flags().StringVar(&verifyServeToken, "token", os.Getenv("SELO_VERIFY_TOKEN"), "Bearer token (required off-loopback; defaults to SELO_VERIFY_TOKEN)")
	verifyServeCmd.Flags().StringSliceVar(&verifyServeOrigins, "allow-origin", nil, "Explicit CORS origin allowlist (repeatable; no wildcard)")
	verifyServeCmd.Flags().StringVar(&verifyServePubKey, "pubkey", os.Getenv("SELO_VERIFY_PUBKEY"), "Default pinned signer for /verify")
	verifyServeCmd.Flags().StringVar(&verifyServeTrustStore, "trust-store", os.Getenv("SELO_VERIFY_TRUST_STORE"), "Default trust store for /verify")
	verifyServeCmd.Flags().BoolVar(&verifyServeRequireTrust, "require-trusted-signer", false, "Default to rejecting keys absent from the trust store")
	verifyServeCmd.Flags().StringVar(&verifyServeKeySource, "require-keysource", os.Getenv("SELO_VERIFY_REQUIRE_KEYSOURCE"), "Default --require-keysource gate for /verify")
	verifyServeCmd.Flags().StringVar(&verifyServeRepoPath, "repo", ".", "Repo path for optional git anchor verification")
	verifyCmd.AddCommand(verifyServeCmd)
}

// verifyServer serves stateless verification plus a read-only view of the
// local receipt archive. Every request gets its own options copy, so a caller
// cannot change another caller's gates.
type verifyServer struct {
	receiptsDir string
	token       string
	origins     map[string]bool
	baseOpts    verifyOptions
}

type verifyAPIError struct {
	Error string `json:"error"`
}

func (s *verifyServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")

	if !s.checkOrigin(w, r) {
		return
	}
	if !s.checkAuth(w, r) {
		return
	}

	switch {
	case r.URL.Path == "/health" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": Version})
	case r.URL.Path == "/verify":
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, verifyAPIError{Error: "POST required"})
			return
		}
		s.handleVerify(w, r)
	case r.URL.Path == "/receipts" && r.Method == http.MethodGet:
		s.handleReceipts(w, r)
	case strings.HasPrefix(r.URL.Path, "/receipts/") && r.Method == http.MethodGet:
		s.handleReceiptByID(w, r)
	default:
		writeJSON(w, http.StatusNotFound, verifyAPIError{Error: "not found"})
	}
}

func (s *verifyServer) checkOrigin(w http.ResponseWriter, r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	if !s.origins[origin] {
		writeJSON(w, http.StatusForbidden, verifyAPIError{Error: "origin not allowed"})
		return false
	}
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Set("Vary", "Origin")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return false
	}
	return true
}

func (s *verifyServer) checkAuth(w http.ResponseWriter, r *http.Request) bool {
	if s.token == "" {
		return true
	}
	got := r.Header.Get("Authorization")
	want := "Bearer " + s.token
	if subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeJSON(w, http.StatusUnauthorized, verifyAPIError{Error: "unauthorized"})
		return false
	}
	return true
}

type verifyAPIRequest struct {
	Receipt              json.RawMessage `json:"receipt"`
	PubKey               string          `json:"pubkey"`
	TrustStore           string          `json:"trust_store"`
	RequireTrustedSigner *bool           `json:"require_trusted_signer"`
	RequireKeySource     string          `json:"require_keysource"`
	Anchor               bool            `json:"anchor"`
	RepoPath             string          `json:"repo_path"`
}

func (s *verifyServer) handleVerify(w http.ResponseWriter, r *http.Request) {
	body := http.MaxBytesReader(w, r.Body, maxVerifyBodyBytes)
	raw, err := io.ReadAll(body)
	if err != nil {
		writeJSON(w, http.StatusRequestEntityTooLarge, verifyAPIError{Error: "request body too large"})
		return
	}
	var req verifyAPIRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, verifyAPIError{Error: "malformed JSON: " + err.Error()})
		return
	}
	receiptBytes := raw
	if len(req.Receipt) > 0 {
		receiptBytes = req.Receipt
	}
	opts := s.baseOpts
	if req.PubKey != "" {
		opts.pinnedPubKey = req.PubKey
	}
	if req.TrustStore != "" {
		opts.trustStore = req.TrustStore
	}
	if req.RequireTrustedSigner != nil {
		opts.requireTrustedSigner = *req.RequireTrustedSigner
	}
	if req.RequireKeySource != "" {
		opts.requireKeySource = req.RequireKeySource
	}
	if req.Anchor {
		opts.wantAnchor = true
	}
	if req.RepoPath != "" {
		opts.repoPath = req.RepoPath
	}
	res := verifyReceiptBytes(receiptBytes, "request", opts)
	status := http.StatusOK
	if !res.Valid {
		status = http.StatusUnprocessableEntity
	}
	writeJSON(w, status, res)
}

type receiptSummary struct {
	ReceiptID   string `json:"receipt_id"`
	TaskID      string `json:"task_id"`
	Verdict     string `json:"verdict"`
	FinishedAt  string `json:"finished_at"`
	ReceiptHash string `json:"receipt_hash"`
	DiffHash    string `json:"diff_hash"`
	KeyID       string `json:"key_id"`
	SeloVersion string `json:"selo_version"`
}

func (s *verifyServer) readReceipts() ([]receiptSummary, error) {
	entries, err := os.ReadDir(s.receiptsDir)
	if err != nil {
		return nil, fmt.Errorf("read receipts dir: %w", err)
	}
	var out []receiptSummary
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.receiptsDir, e.Name()))
		if err != nil {
			continue
		}
		var r receipt.ForgeReceipt
		if err := json.Unmarshal(data, &r); err != nil {
			continue
		}
		keyID := ""
		if fp, ferr := receipt.PublicKeyFingerprint(r.PublicKey); ferr == nil {
			keyID = fp
		}
		out = append(out, receiptSummary{
			ReceiptID:   r.ReceiptID,
			TaskID:      r.TaskID,
			Verdict:     r.Verdict,
			FinishedAt:  r.FinishedAt.UTC().Format(time.RFC3339Nano),
			ReceiptHash: r.ReceiptHash,
			DiffHash:    r.DiffHash,
			KeyID:       keyID,
			SeloVersion: r.SeloVersion,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].FinishedAt > out[j].FinishedAt })
	return out, nil
}

func (s *verifyServer) handleReceipts(w http.ResponseWriter, r *http.Request) {
	all, err := s.readReceipts()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, verifyAPIError{Error: err.Error()})
		return
	}
	q := r.URL.Query()
	taskID := q.Get("task_id")
	verdict := q.Get("verdict")
	keyID := q.Get("key_id")
	since := q.Get("since")
	until := q.Get("until")
	limit := 100
	offset := 0
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 1000 {
			writeJSON(w, http.StatusBadRequest, verifyAPIError{Error: "limit must be 1..1000"})
			return
		}
		limit = n
	}
	if v := q.Get("offset"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			writeJSON(w, http.StatusBadRequest, verifyAPIError{Error: "offset must be >= 0"})
			return
		}
		offset = n
	}
	filtered := make([]receiptSummary, 0, len(all))
	for _, rec := range all {
		if taskID != "" && rec.TaskID != taskID {
			continue
		}
		if verdict != "" && rec.Verdict != verdict {
			continue
		}
		if keyID != "" && !strings.HasPrefix(strings.ToLower(rec.KeyID), strings.ToLower(keyID)) {
			continue
		}
		if since != "" && rec.FinishedAt < since {
			continue
		}
		if until != "" && rec.FinishedAt > until {
			continue
		}
		filtered = append(filtered, rec)
	}
	page := filtered
	if offset >= len(page) {
		page = []receiptSummary{}
	} else {
		page = page[offset:]
		if len(page) > limit {
			page = page[:limit]
		}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"count":    len(filtered),
		"limit":    limit,
		"offset":   offset,
		"receipts": page,
	})
}

var safeReceiptID = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

func (s *verifyServer) handleReceiptByID(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/receipts/")
	if id == "" || !safeReceiptID.MatchString(id) {
		writeJSON(w, http.StatusBadRequest, verifyAPIError{Error: "invalid receipt id"})
		return
	}
	entries, err := os.ReadDir(s.receiptsDir)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, verifyAPIError{Error: err.Error()})
		return
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.receiptsDir, e.Name()))
		if err != nil {
			continue
		}
		var probe struct {
			ReceiptID string `json:"receipt_id"`
		}
		if json.Unmarshal(data, &probe) != nil {
			continue
		}
		if probe.ReceiptID == id || strings.TrimSuffix(e.Name(), ".json") == id {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)
			return
		}
	}
	writeJSON(w, http.StatusNotFound, verifyAPIError{Error: "receipt not found"})
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func runVerifyServe(cmd *cobra.Command, args []string) error {
	needsToken, err := bindNeedsToken(verifyServeAddr)
	if err != nil {
		return err
	}
	if needsToken && strings.TrimSpace(verifyServeToken) == "" {
		return fmt.Errorf("--addr %s is reachable off-loopback: set SELO_VERIFY_TOKEN or --token", verifyServeAddr)
	}
	if strings.TrimSpace(verifyServeReceiptsDir) == "" {
		return fmt.Errorf("--receipts-dir is required")
	}
	if info, statErr := os.Stat(verifyServeReceiptsDir); statErr != nil || !info.IsDir() {
		return fmt.Errorf("receipts dir %q is not a directory (create it first)", verifyServeReceiptsDir)
	}
	origins := map[string]bool{}
	for _, o := range verifyServeOrigins {
		o = strings.TrimSpace(o)
		if o == "" || o == "*" {
			return fmt.Errorf("--allow-origin must be an explicit origin, not empty or *")
		}
		origins[o] = true
	}
	srv := &verifyServer{
		receiptsDir: verifyServeReceiptsDir,
		token:       verifyServeToken,
		origins:     origins,
		baseOpts: verifyOptions{
			repoPath:             verifyServeRepoPath,
			pinnedPubKey:         verifyServePubKey,
			requireKeySource:     verifyServeKeySource,
			trustStore:           verifyServeTrustStore,
			requireTrustedSigner: verifyServeRequireTrust,
		},
	}
	httpServer := &http.Server{
		Addr:              verifyServeAddr,
		Handler:           srv,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	fmt.Printf("[selo] verification API on http://%s (receipts: %s)\n", verifyServeAddr, verifyServeReceiptsDir)
	return httpServer.ListenAndServe()
}
