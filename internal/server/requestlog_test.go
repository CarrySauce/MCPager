package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/CarrySauce/mcpager/internal/cli"
)

func TestSlowToolAfter(t *testing.T) {
	if SlowToolAfter != 3*time.Second {
		t.Fatalf("SlowToolAfter = %s, want 3s", SlowToolAfter)
	}
}

func TestRequestLogSkipsNotifications(t *testing.T) {
	logger, buf := lineLogger()
	called := false
	handler := requestLog(logger, time.Hour)(func(context.Context, string, mcp.Request) (mcp.Result, error) {
		called = true
		return nil, nil
	})
	if _, err := handler(context.Background(), "notifications/initialized", nil); err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("notification was not passed on")
	}
	if buf.Len() != 0 {
		t.Fatalf("notification logged: %s", buf.String())
	}
}

func TestRequestLogListTools(t *testing.T) {
	logger, buf := lineLogger()
	handler := requestLog(logger, time.Hour)(func(context.Context, string, mcp.Request) (mcp.Result, error) {
		return &mcp.ListToolsResult{}, nil
	})
	if _, err := handler(context.Background(), "tools/list", &mcp.ListToolsRequest{}); err != nil {
		t.Fatal(err)
	}
	got := buf.String()
	if !strings.Contains(got, "mcp request method=tools/list status=ok duration=") {
		t.Fatalf("log: %s", got)
	}
	if strings.Contains(got, "tool=") || strings.Contains(got, "status=slow") {
		t.Fatalf("log: %s", got)
	}
	if strings.Count(got, "\n") != 1 {
		t.Fatalf("want one line, got %q", got)
	}
}

func TestRequestLogOmitsSecrets(t *testing.T) {
	logger, buf := lineLogger()
	const (
		body   = "secret-mail-body"
		token  = "secret-token-value"
		attach = "attachment-bytes-AAAA"
		pass   = "account-secret"
	)
	req := &mcp.CallToolRequest{
		Params: &mcp.CallToolParamsRaw{
			Name:      "read_email",
			Arguments: json.RawMessage(`{"body":"` + body + `","token":"` + token + `","data":"` + attach + `","password":"` + pass + `"}`),
		},
		Extra: &mcp.RequestExtra{
			Header: http.Header{"Authorization": []string{"Bearer " + token}},
		},
	}
	handler := requestLog(logger, time.Hour)(func(context.Context, string, mcp.Request) (mcp.Result, error) {
		return &mcp.CallToolResult{
			IsError: true,
			Content: []mcp.Content{&mcp.TextContent{Text: body + " " + token + " " + pass}},
		}, errors.New(pass + " " + body)
	})
	if _, err := handler(context.Background(), "tools/call", req); err == nil {
		t.Fatal("expected handler error")
	}
	got := buf.String()
	for _, secret := range []string{body, token, attach, pass, "Bearer", "Authorization"} {
		if strings.Contains(got, secret) {
			t.Fatalf("logged %q in %s", secret, got)
		}
	}
	if !strings.Contains(got, "mcp request method=tools/call tool=read_email status=error duration=") {
		t.Fatalf("log: %s", got)
	}
	if !strings.Contains(got, " wait=0s cold=0 idle=0s retry=0") {
		t.Fatalf("log has no session fields: %s", got)
	}
	if strings.Contains(got, "status=slow") {
		t.Fatalf("fast call logged slow: %s", got)
	}
}

func TestRequestLogCanceled(t *testing.T) {
	logger, buf := lineLogger()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{
		Name:      "list_emails",
		Arguments: json.RawMessage(`{"body":"secret-mail-body"}`),
	}}
	handler := requestLog(logger, time.Hour)(func(ctx context.Context, _ string, _ mcp.Request) (mcp.Result, error) {
		return nil, ctx.Err()
	})
	_, err := handler(ctx, "tools/call", req)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	got := buf.String()
	if !strings.Contains(got, "method=tools/call tool=list_emails status=canceled duration=") {
		t.Fatalf("log: %s", got)
	}
	if strings.Contains(got, "secret-mail-body") || strings.Contains(got, "status=slow") {
		t.Fatalf("log: %s", got)
	}
}

func TestRequestLogTimeout(t *testing.T) {
	logger, buf := lineLogger()
	ctx, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
	defer cancel()
	time.Sleep(time.Millisecond)
	handler := requestLog(logger, time.Hour)(func(ctx context.Context, _ string, _ mcp.Request) (mcp.Result, error) {
		return nil, ctx.Err()
	})
	if _, err := handler(ctx, "ping", nil); err == nil {
		t.Fatal("expected timeout")
	}
	got := buf.String()
	if !strings.Contains(got, "method=ping status=timeout duration=") {
		t.Fatalf("log: %s", got)
	}
	if strings.Contains(got, "tool=") {
		t.Fatalf("log: %s", got)
	}
}

func TestRequestLogSlowTool(t *testing.T) {
	logger, buf := lineLogger()
	const slowAfter = 25 * time.Millisecond
	req := &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{
		Name:      "list_emails\nsecret-mail-body",
		Arguments: json.RawMessage(`{"data":"attachment-bytes-AAAA"}`),
	}}
	handler := requestLog(logger, slowAfter)(func(context.Context, string, mcp.Request) (mcp.Result, error) {
		time.Sleep(slowAfter * 4)
		return &mcp.CallToolResult{}, nil
	})
	if _, err := handler(context.Background(), "tools/call", req); err != nil {
		t.Fatal(err)
	}
	got := buf.String()
	slow := strings.Index(got, "status=slow")
	ok := strings.Index(got, "status=ok")
	if slow < 0 || ok < 0 || slow > ok {
		t.Fatalf("log:\n%s", got)
	}
	if !strings.Contains(got, "method=tools/call tool=list_emails_secret-mail-body status=slow") {
		t.Fatalf("log:\n%s", got)
	}
	if strings.Contains(got, "attachment-bytes") || strings.Contains(got, "\nsecret") {
		t.Fatalf("log:\n%s", got)
	}
	if strings.Count(got, "\n") != 2 {
		t.Fatalf("want two lines, got %q", got)
	}
}

func TestRequestLogToolCallSession(t *testing.T) {
	logger, buf := lineLogger()
	const (
		body  = "secret-mail-body"
		token = "secret-token-value"
		pass  = "account-secret"
	)
	srv := mcp.NewServer(&mcp.Implementation{Name: "mcpager", Version: "0.4.4"}, nil)
	srv.AddReceivingMiddleware(requestLog(logger, time.Hour))
	mcp.AddTool(srv, &mcp.Tool{Name: "read_email"}, func(context.Context, *mcp.CallToolRequest, map[string]any) (*mcp.CallToolResult, any, error) {
		return nil, nil, errors.New(body + " " + token + " " + pass)
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client-do-not-log", Version: "9.9.9"}, nil)
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	serverSession, err := srv.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = serverSession.Close() })
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = clientSession.Close() })

	_, err = clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "read_email",
		Arguments: map[string]any{
			"body":     body,
			"token":    token,
			"password": pass,
			"data":     "attachment-bytes-AAAA",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := buf.String()
	for _, secret := range []string{body, token, pass, "attachment-bytes-AAAA", "test-client-do-not-log", "9.9.9"} {
		if strings.Contains(got, secret) {
			t.Fatalf("logged %q in\n%s", secret, got)
		}
	}
	if !strings.Contains(got, "mcp request method=tools/call tool=read_email status=error duration=") {
		t.Fatalf("log:\n%s", got)
	}
	if strings.Contains(got, "status=slow") {
		t.Fatalf("fast call logged slow:\n%s", got)
	}
}

func TestRequestLogGivesToolsStats(t *testing.T) {
	ctx := context.Background()
	logger, _ := lineLogger()
	srv := mcp.NewServer(&mcp.Implementation{Name: "mcpager", Version: "0"}, nil)
	srv.AddReceivingMiddleware(requestLog(logger, time.Hour))
	sawStats := false
	mcp.AddTool(srv, &mcp.Tool{Name: "list_emails"}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		sawStats = cli.StatsFrom(ctx) != nil
		return nil, map[string]any{}, nil
	})
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	serverSession, err := srv.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = serverSession.Close() })
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = clientSession.Close() })
	if _, err := clientSession.CallTool(ctx, &mcp.CallToolParams{Name: "list_emails", Arguments: map[string]any{}}); err != nil {
		t.Fatal(err)
	}
	if !sawStats {
		t.Fatal("tool handler context has no session stats")
	}
}

func lineLogger() (*log.Logger, *bytes.Buffer) {
	var buf bytes.Buffer
	return log.New(&buf, "", 0), &buf
}
