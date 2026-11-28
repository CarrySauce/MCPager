package server

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/CarrySauce/mcpager/internal/config"
)

func TestHealthAndBearerInFrontOfStreamableHTTP(t *testing.T) {
	mcpServer := mcp.NewServer(&mcp.Implementation{Name: "mcpager", Version: "0.1.0"}, nil)
	handler := mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return mcpServer },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true},
	)
	routes := Routes(config.File{Path: "/mcp"}, "secret-token", handler)
	ts := httptest.NewServer(routes)
	t.Cleanup(ts.Close)

	health, err := http.Get(ts.URL + "/health")
	if err != nil {
		t.Fatal(err)
	}
	healthBody, _ := io.ReadAll(health.Body)
	health.Body.Close()
	if health.StatusCode != http.StatusOK || string(healthBody) != "ok\n" {
		t.Fatalf("health %d %q", health.StatusCode, healthBody)
	}

	denied, err := http.Post(ts.URL+"/mcp", "application/json", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	if err != nil {
		t.Fatal(err)
	}
	denied.Body.Close()
	if denied.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated mcp: %d", denied.StatusCode)
	}

	body := `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}}`
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/mcp", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer secret-token")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", "2026-07-28")
	req.Header.Set("Mcp-Method", "tools/list")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	payload, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("tools/list %d %s", resp.StatusCode, payload)
	}
	if !strings.Contains(string(payload), `"tools"`) {
		t.Fatalf("tools/list body: %s", payload)
	}
}

func TestStreamableOptionsDisableLocalhostProtection(t *testing.T) {
	cases := []struct {
		listen  string
		disable bool
	}{
		{listen: "127.0.0.1:8080", disable: true},
		{listen: "[::1]:8080", disable: true},
		{listen: "0.0.0.0:8080", disable: false},
		{listen: ":8080", disable: false},
		{listen: "localhost:8080", disable: false},
		{listen: "127.0.0.2:8080", disable: false},
	}
	for _, tc := range cases {
		opts := StreamableOptions(tc.listen)
		if !opts.Stateless || !opts.JSONResponse || opts.DisableLocalhostProtection != tc.disable {
			t.Fatalf("listen %q: stateless=%v json=%v disable=%v", tc.listen, opts.Stateless, opts.JSONResponse, opts.DisableLocalhostProtection)
		}
	}
}

func TestLoopbackListenAcceptsNonLocalHost(t *testing.T) {
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}}`
	cases := []struct {
		listen string
		want   int
	}{
		{listen: "127.0.0.1:8080", want: http.StatusOK},
		{listen: "[::1]:8080", want: http.StatusOK},
		{listen: "0.0.0.0:8080", want: http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.listen, func(t *testing.T) {
			mcpServer := mcp.NewServer(&mcp.Implementation{Name: "mcpager", Version: "0.3.1"}, nil)
			handler := mcp.NewStreamableHTTPHandler(
				func(*http.Request) *mcp.Server { return mcpServer },
				StreamableOptions(tc.listen),
			)
			routes := Routes(config.File{Path: "/mcp"}, "secret-token", handler)
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			srv := &http.Server{Handler: routes, ReadHeaderTimeout: 5 * time.Second}
			go func() { _ = srv.Serve(ln) }()
			t.Cleanup(func() { _ = srv.Close() })

			req, err := http.NewRequest(http.MethodPost, "http://"+ln.Addr().String()+"/mcp", strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			req.Host = "mcpager.plex.pet"
			req.Header.Set("Authorization", "Bearer secret-token")
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json, text/event-stream")
			req.Header.Set("MCP-Protocol-Version", "2026-07-28")
			req.Header.Set("Mcp-Method", "tools/list")

			client := &http.Client{Timeout: 5 * time.Second}
			resp, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			payload, _ := io.ReadAll(resp.Body)
			if resp.StatusCode != tc.want {
				t.Fatalf("host mcpager.plex.pet: %d %s", resp.StatusCode, payload)
			}
			if tc.want == http.StatusForbidden && !strings.Contains(string(payload), "invalid Host header") {
				t.Fatalf("forbidden body: %s", payload)
			}
			if tc.want == http.StatusOK && !strings.Contains(string(payload), `"tools"`) {
				t.Fatalf("tools/list body: %s", payload)
			}
		})
	}
}
