package server

import (
	"crypto/sha256"
	"crypto/subtle"
	"log/slog"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Handler serves the MCP server over streamable HTTP at /mcp, and a health check at
// /healthz. With an empty token, anyone who can reach it may use it.
func Handler(s *mcp.Server, token string, log *slog.Logger) http.Handler {
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{
		// Nothing is kept between requests, so replicas and restarts don't matter.
		Stateless:    true,
		JSONResponse: true,
		// The access token already stops DNS rebinding, and the check would refuse a
		// reverse proxy on the same machine.
		DisableLocalhostProtection: token != "",
		Logger:                     log,
	})
	mux := http.NewServeMux()
	mux.Handle("/mcp", http.NewCrossOriginProtection().Handler(requireToken(token, handler)))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok\n")) })
	return mux
}

func requireToken(token string, next http.Handler) http.Handler {
	if token == "" {
		return next
	}
	want := sha256.Sum256([]byte(token))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scheme, value, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		got := sha256.Sum256([]byte(strings.TrimSpace(value)))
		if !strings.EqualFold(scheme, "Bearer") || subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "missing or wrong access token", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}
