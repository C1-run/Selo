package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/C1-run/selo/internal/receipt"
)

func newTestVerifyServer(t *testing.T, receiptsDir string) *verifyServer {
	t.Helper()
	return &verifyServer{receiptsDir: receiptsDir, origins: map[string]bool{}, baseOpts: verifyOptions{}}
}

func postVerify(t *testing.T, s *verifyServer, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/verify", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	return w
}

func TestVerifyAPIServeAndRejectTamperedReceipt(t *testing.T) {
	r := signedVerifyTestReceipt(t)
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	s := newTestVerifyServer(t, t.TempDir())

	w := postVerify(t, s, data)
	if w.Code != http.StatusOK {
		t.Fatalf("valid receipt: status %d body %s", w.Code, w.Body.String())
	}
	var res verifyResult
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if !res.Valid {
		t.Fatalf("valid receipt rejected: %#v", res)
	}

	tampered := append([]byte(nil), data...)
	tampered = bytes.Replace(tampered, []byte(`"verdict":"PASS"`), []byte(`"verdict":"FAIL"`), 1)
	if bytes.Equal(tampered, data) {
		t.Fatal("test fixture did not contain the verdict to tamper with")
	}
	w = postVerify(t, s, tampered)
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("tampered receipt: status %d body %s", w.Code, w.Body.String())
	}
}

func TestVerifyAPIAuthCORSAndBodyLimit(t *testing.T) {
	s := newTestVerifyServer(t, t.TempDir())
	s.token = "secret-token"
	s.origins["https://example.com"] = true

	req := httptest.NewRequest(http.MethodPost, "/verify", strings.NewReader("{}"))
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("missing bearer: status %d", w.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/verify", strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer secret-token")
	req.Header.Set("Origin", "https://evil.example")
	w = httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("disallowed origin: status %d", w.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/verify", strings.NewReader("{"))
	req.Header.Set("Authorization", "Bearer secret-token")
	req.Header.Set("Origin", "https://example.com")
	w = httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest || w.Header().Get("Access-Control-Allow-Origin") != "https://example.com" {
		t.Fatalf("allowed origin: status %d headers %v", w.Code, w.Header())
	}

	req = httptest.NewRequest(http.MethodPost, "/verify", strings.NewReader(strings.Repeat("x", maxVerifyBodyBytes+1)))
	req.Header.Set("Authorization", "Bearer secret-token")
	w = httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body: status %d", w.Code)
	}
}

func TestVerifyAPIReceiptQuery(t *testing.T) {
	dir := t.TempDir()
	r1 := signedVerifyTestReceipt(t)
	r1.TaskID = "query-task"
	r1.ReceiptID = "c1f-query-1"
	data, err := json.MarshalIndent(r1, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "receipt-1.json"), data, 0644); err != nil {
		t.Fatal(err)
	}
	r2 := signedVerifyTestReceipt(t)
	r2.TaskID = "other-task"
	r2.ReceiptID = "c1f-query-2"
	data2, err := json.MarshalIndent(r2, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "receipt-2.json"), data2, 0644); err != nil {
		t.Fatal(err)
	}
	s := newTestVerifyServer(t, dir)

	req := httptest.NewRequest(http.MethodGet, "/receipts?task_id=query-task", nil)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("query: status %d body %s", w.Code, w.Body.String())
	}
	var page struct {
		Count    int              `json:"count"`
		Receipts []receiptSummary `json:"receipts"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if page.Count != 1 || len(page.Receipts) != 1 || page.Receipts[0].ReceiptID != "c1f-query-1" {
		t.Fatalf("unexpected query result: %#v", page)
	}

	req = httptest.NewRequest(http.MethodGet, "/receipts/c1f-query-2", nil)
	w = httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "c1f-query-2") {
		t.Fatalf("fetch by id: status %d body %s", w.Code, w.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/receipts/..%2fetc", nil)
	w = httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("path traversal should be rejected: status %d", w.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/receipts/missing", nil)
	w = httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("missing receipt: status %d", w.Code)
	}
}

func TestVerifyAPIHealthAndPinOverride(t *testing.T) {
	dir := t.TempDir()
	s := newTestVerifyServer(t, dir)
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"status":"ok"`) {
		t.Fatalf("health: %d %s", w.Code, w.Body.String())
	}

	r := signedVerifyTestReceipt(t)
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	_, otherPub, _, err := receipt.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]interface{}{"receipt": json.RawMessage(data), "pubkey": otherPub})
	if err != nil {
		t.Fatal(err)
	}
	w = postVerify(t, s, body)
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("pinned mismatch should fail: %d %s", w.Code, w.Body.String())
	}
}
