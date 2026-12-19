package mcpserver

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
)

const (
	// maxSSEBodyBytes caps a single JSON-RPC request. Tool arguments are small
	// by design (a diff, a path, a couple of integers); an unbounded body lets
	// an unauthenticated localhost client exhaust memory.
	maxSSEBodyBytes = 1 << 20
	mcpPath         = "/mcp"
)

// SSEServer exposes the same MCP tools over HTTP. Clients POST JSON-RPC
// requests to /mcp and receive JSON-RPC responses; GET /mcp is an SSE stream
// that emits a connected event and stays open until the client disconnects.
//
// Security model:
//   - token is compared in constant time. Empty token means no auth, which is
//     only permitted on a loopback bind (enforced by the CLI, not here).
//   - No CORS headers are emitted by default. Browser clients must be
//     explicitly allowed via SetAllowedOrigins; a wildcard is never emitted.
//   - Request bodies are capped at maxSSEBodyBytes.
//
// This server does not terminate TLS. Put it behind a TLS reverse proxy before
// exposing a bearer token over any network.
type SSEServer struct {
	tools          []Tool
	token          string
	allowedOrigins map[string]bool
}

// NewSSE returns an SSE MCP server with the default tools and no auth.
func NewSSE(token string) *SSEServer {
	return &SSEServer{tools: defaultTools(), token: token}
}

// SetAllowedOrigins restricts browser CORS to an explicit allowlist. An empty
// list means no CORS headers at all. "*" is rejected; use real origins only.
func (s *SSEServer) SetAllowedOrigins(origins []string) error {
	m := make(map[string]bool, len(origins))
	for _, o := range origins {
		o = strings.TrimSpace(o)
		if o == "" || o == "*" {
			return fmt.Errorf("CORS origin must be a specific origin, not %q", o)
		}
		m[o] = true
	}
	s.allowedOrigins = m
	return nil
}

// Handler returns an http.Handler suitable for http.ListenAndServe.
func (s *SSEServer) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc(mcpPath, s.handleMCP)
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		fmt.Fprintf(w, `{"status":"ok","server":"selo-mcp","version":"%s"}`, serverVersion)
	})
	return mux
}

// ServeHTTP makes SSEServer itself usable as an http.Handler.
func (s *SSEServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.Handler().ServeHTTP(w, r)
}

func (s *SSEServer) checkAuth(r *http.Request) bool {
	if s.token == "" {
		return true
	}
	header := r.Header.Get("Authorization")
	if !strings.HasPrefix(header, "Bearer ") {
		return false
	}
	provided := strings.TrimPrefix(header, "Bearer ")
	return subtle.ConstantTimeCompare([]byte(provided), []byte(s.token)) == 1
}

func (s *SSEServer) applyCORS(w http.ResponseWriter, r *http.Request) {
	origin := r.Header.Get("Origin")
	if origin == "" || !s.allowedOrigins[origin] {
		return
	}
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Set("Vary", "Origin")
	w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
}

func writeJSONError(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	fmt.Fprintln(w, body)
}

// handleMCP handles both GET (SSE stream) and POST (JSON-RPC request).
func (s *SSEServer) handleMCP(w http.ResponseWriter, r *http.Request) {
	s.applyCORS(w, r)
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if !s.checkAuth(r) {
		writeJSONError(w, http.StatusUnauthorized, `{"error":"unauthorized"}`)
		return
	}

	switch r.Method {
	case http.MethodGet:
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusOK)
		if f, ok := w.(http.Flusher); ok {
			fmt.Fprintf(w, "event: connected\ndata: {\"server\":\"selo\",\"version\":\"%s\"}\n\n", serverVersion)
			f.Flush()
			<-r.Context().Done()
		}

	case http.MethodPost:
		body := http.MaxBytesReader(w, r.Body, maxSSEBodyBytes)
		defer body.Close()
		raw, readErr := io.ReadAll(body)
		if readErr != nil {
			writeJSONError(w, http.StatusRequestEntityTooLarge, `{"jsonrpc":"2.0","error":{"code":-32700,"message":"request body too large"}}`)
			return
		}
		var req rpcRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			writeJSONError(w, http.StatusBadRequest, `{"jsonrpc":"2.0","error":{"code":-32700,"message":"parse error"}}`)
			return
		}

		srv := &Server{tools: s.tools}
		resp := srv.handle(&req)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		if resp == nil {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if err := json.NewEncoder(w).Encode(resp); err != nil {
			log.Printf("selo-mcp: encode response: %v", err)
		}

	default:
		w.Header().Set("Allow", "GET, POST, OPTIONS")
		writeJSONError(w, http.StatusMethodNotAllowed, `{"error":"method not allowed"}`)
	}
}
