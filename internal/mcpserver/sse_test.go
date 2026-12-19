package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func postRPC(t *testing.T, h http.Handler, method string, params any, token string) *httptest.ResponseRecorder {
	t.Helper()
	reqBody := map[string]any{"jsonrpc": "2.0", "id": 1, "method": method}
	if params != nil {
		reqBody["params"] = params
	}
	raw, err := json.Marshal(reqBody)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, mcpPath, bytes.NewReader(raw))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestSSEHealthAndInitialize(t *testing.T) {
	h := NewSSE("").Handler()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"ok"`) {
		t.Fatalf("health = %d %s", rec.Code, rec.Body.String())
	}

	rec = postRPC(t, h, "initialize", nil, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("initialize = %d %s", rec.Code, rec.Body.String())
	}
	var resp rpcResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	result, ok := resp.Result.(map[string]any)
	if !ok || result["protocolVersion"] != protocolVersion {
		t.Fatalf("unexpected initialize result: %#v", resp.Result)
	}
}

func TestSSEBearerAuthConstantTime(t *testing.T) {
	h := NewSSE("s3cret-token").Handler()

	rec := postRPC(t, h, "tools/list", nil, "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing token = %d, want 401", rec.Code)
	}
	rec = postRPC(t, h, "tools/list", nil, "wrong-token")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token = %d, want 401", rec.Code)
	}
	// Prefix-only and suffix-space variants must not pass.
	req := httptest.NewRequest(http.MethodPost, mcpPath, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	req.Header.Set("Authorization", "s3cret-token")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing Bearer prefix = %d, want 401", rec.Code)
	}
	rec = postRPC(t, h, "tools/list", nil, "s3cret-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("correct token = %d %s", rec.Code, rec.Body.String())
	}
}

func TestSSENoCORSByDefault(t *testing.T) {
	h := NewSSE("").Handler()
	req := httptest.NewRequest(http.MethodOptions, mcpPath, nil)
	req.Header.Set("Origin", "https://evil.example")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("wildcard/default CORS leaked: %q", got)
	}
	if rec.Code != http.StatusNoContent {
		t.Fatalf("preflight = %d, want 204", rec.Code)
	}

	srv := NewSSE("")
	if err := srv.SetAllowedOrigins([]string{"https://app.example"}); err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest(http.MethodPost, mcpPath, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	req.Header.Set("Origin", "https://app.example")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "https://app.example" {
		t.Fatalf("allowed origin = %q", got)
	}
	if err := srv.SetAllowedOrigins([]string{"*"}); err == nil {
		t.Fatal("wildcard CORS origin was accepted")
	}
}

func TestSSEBodyLimitAndBadJSON(t *testing.T) {
	h := NewSSE("").Handler()
	req := httptest.NewRequest(http.MethodPost, mcpPath, strings.NewReader("{not-json"))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad json = %d, want 400", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, mcpPath, strings.NewReader(strings.Repeat("x", maxSSEBodyBytes+1)))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body = %d, want 413", rec.Code)
	}
}

func TestSSEGetStreamAndMethod(t *testing.T) {
	h := NewSSE("").Handler()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req := httptest.NewRequest(http.MethodGet, mcpPath, nil).WithContext(ctx)
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() { h.ServeHTTP(rec, req); close(done) }()

	deadline := time.Now().Add(2 * time.Second)
	for !strings.Contains(rec.Body.String(), "event: connected") && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !strings.Contains(rec.Body.String(), "event: connected") {
		t.Fatal("SSE GET did not emit connected event")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("SSE GET did not unblock on context cancel")
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, mcpPath, nil))
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") == "" {
		t.Fatalf("DELETE = %d Allow=%q", rec.Code, rec.Header().Get("Allow"))
	}
}

func TestSSENotificationNoBody(t *testing.T) {
	h := NewSSE("").Handler()
	rec := postRPC(t, h, "notifications/initialized", nil, "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("notification = %d %s", rec.Code, rec.Body.String())
	}
}

func TestSSEServerImplementsHandler(t *testing.T) {
	var h http.Handler = NewSSE("")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("ServeHTTP health = %d", rec.Code)
	}
	_ = io.Discard
}
