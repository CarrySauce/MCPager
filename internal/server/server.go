package server

import (
	"net"
	"net/http"
	"net/netip"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/CarrySauce/mcpager/internal/auth"
	"github.com/CarrySauce/mcpager/internal/config"
)

// StreamableOptions is the stateless JSON handler.
// A listen address of 127.0.0.1 or ::1 disables localhost protection.
// That port is not published, so a reverse proxy may send a non-local Host.
func StreamableOptions(listen string) *mcp.StreamableHTTPOptions {
	return &mcp.StreamableHTTPOptions{
		Stateless:                  true,
		JSONResponse:               true,
		DisableLocalhostProtection: loopbackListen(listen),
	}
}

func loopbackListen(listen string) bool {
	host, _, err := net.SplitHostPort(listen)
	if err != nil {
		host = strings.Trim(listen, "[]")
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	return ip == netip.MustParseAddr("127.0.0.1") || ip == netip.IPv6Loopback()
}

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
