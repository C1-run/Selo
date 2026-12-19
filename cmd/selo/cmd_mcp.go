package main

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/C1-run/selo/internal/mcpserver"
	"github.com/spf13/cobra"
)

var mcpCmd = &cobra.Command{
	Use:   "mcp",
	Short: "Expose Selo's safety checks over the Model Context Protocol",
	Long: `Run Selo as an MCP server on stdio so coding agents (OpenCode, and any
MCP client) can call the real checks — forbidden files, allowlist, claims,
secrets, limits — instead of a reimplemented subset.`,
}

var mcpServeCmd = &cobra.Command{
	Use:   "serve",
	Short: "Serve the checks over stdio JSON-RPC (MCP)",
	RunE: func(cmd *cobra.Command, args []string) error {
		return mcpserver.New(os.Stdin, os.Stdout).Serve()
	},
}

var (
	mcpServeHTTPAddr    string
	mcpServeHTTPOrigins []string
)

// bindNeedsToken reports whether an address is reachable from outside this
// machine. An empty host, "localhost", and any loopback IP are local; a
// wildcard bind (":8742", "0.0.0.0:8742") is not.
func bindNeedsToken(addr string) (bool, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false, fmt.Errorf("invalid --addr %q: %w", addr, err)
	}
	if host == "" {
		return true, nil
	}
	if strings.EqualFold(host, "localhost") {
		return false, nil
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return true, nil // hostname: assume it may resolve off-box
	}
	return !ip.IsLoopback(), nil
}

var mcpServeHTTPCmd = &cobra.Command{
	Use:   "serve-http",
	Short: "Serve the checks over HTTP/SSE (for Orca, T3 Code, and remote clients)",
	Long: `Start an HTTP server so an MCP client can connect with a URL instead of
a local binary. Defaults to loopback only. Set SELO_MCP_TOKEN to require
bearer auth; a non-loopback bind is refused without a token.

Local mcp.json (no token needed on loopback):
  "selo": { "type": "sse", "url": "http://127.0.0.1:8742/mcp" }

Remote client (token required, TLS terminator in front):
  "selo": {
    "type": "sse",
    "url": "https://selo.example.com/mcp",
    "headers": { "Authorization": "Bearer <token>" }
  }

POST /mcp   — JSON-RPC request, JSON-RPC response
GET  /mcp   — SSE stream (connected event, then held open)
GET  /health — {"status":"ok"}

Selo does not terminate TLS. Use a reverse proxy before exposing a token over
a network. Browser access requires --allow-origin with explicit origins.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		token := strings.TrimSpace(os.Getenv("SELO_MCP_TOKEN"))
		needsToken, err := bindNeedsToken(mcpServeHTTPAddr)
		if err != nil {
			return err
		}
		if needsToken && token == "" {
			return errors.New("--addr is not loopback: set SELO_MCP_TOKEN before binding to a reachable address")
		}
		if token == "" {
			fmt.Fprintln(os.Stderr, "selo-mcp: no SELO_MCP_TOKEN — loopback-only, unauthenticated")
		} else {
			fmt.Fprintln(os.Stderr, "selo-mcp: bearer auth enabled (SELO_MCP_TOKEN set)")
		}

		srv := mcpserver.NewSSE(token)
		if len(mcpServeHTTPOrigins) > 0 {
			if err := srv.SetAllowedOrigins(mcpServeHTTPOrigins); err != nil {
				return err
			}
			fmt.Fprintf(os.Stderr, "selo-mcp: CORS allowlist: %s\n", strings.Join(mcpServeHTTPOrigins, ", "))
		}
		fmt.Fprintf(os.Stderr, "selo-mcp: listening on %s\n", mcpServeHTTPAddr)

		httpServer := &http.Server{
			Addr:              mcpServeHTTPAddr,
			Handler:           srv,
			ReadHeaderTimeout: 10 * time.Second,
			IdleTimeout:       60 * time.Second,
		}
		return httpServer.ListenAndServe()
	},
}

func init() {
	mcpServeHTTPCmd.Flags().StringVarP(&mcpServeHTTPAddr, "addr", "a", "127.0.0.1:8742", "listen address (default: loopback; non-loopback requires SELO_MCP_TOKEN)")
	mcpServeHTTPCmd.Flags().StringSliceVar(&mcpServeHTTPOrigins, "allow-origin", nil, "explicit browser origins allowed by CORS (repeatable; never '*')")
	mcpCmd.AddCommand(mcpServeCmd)
	mcpCmd.AddCommand(mcpServeHTTPCmd)
}
