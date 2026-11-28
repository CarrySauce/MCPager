package server

import (
	"net/http"

	"github.com/CarrySauce/mcpager/internal/auth"
	"github.com/CarrySauce/mcpager/internal/config"
)

// Routes serves a small health check and the authenticated MCP endpoint.
func Routes(cfg config.File, token string, mcpHandler http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok\n"))
	})
	protected := auth.Bearer(token, auth.Origin(cfg.AllowedOrigins, mcpHandler))
	mux.Handle(cfg.Path, protected)
	return mux
}
