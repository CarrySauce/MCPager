package tools

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/CarrySauce/mcpager/internal/accounts"
	"github.com/CarrySauce/mcpager/internal/cli"
	"github.com/CarrySauce/mcpager/internal/config"
	"github.com/CarrySauce/mcpager/internal/server"
)

func TestArgGuards(t *testing.T) {
	if _, err := withAccount("-work", "envelope", "list"); err == nil {
		t.Fatal("account starting with a dash was accepted")
	}
	if _, err := sendMessageArgs(sendMessageInput{To: []string{"a@example.com"}, Body: "hi", Save: "Sent", NoSave: true}); err == nil {
		t.Fatal("save and noSave together were accepted")
	}
	if _, err := createEventArgs(createEventInput{Summary: "x", Start: "2026-12-01", End: "2026-12-02", Duration: "P1D"}); err == nil {
		t.Fatal("end and duration together were accepted")
	}
	if _, err := updateContactArgs(updateContactInput{CardID: "id"}); err == nil {
		t.Fatal("update with no fields was accepted")
	}
}

func TestToolsOnLocalStores(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	smtpAddr, smtpBody := startSMTP(t)
	root := t.TempDir()
	mail := filepath.Join(root, "mail")
	for _, box := range []string{"INBOX", "Sent"} {
		for _, sub := range []string{"cur", "new", "tmp"} {
			if err := os.MkdirAll(filepath.Join(mail, box, sub), 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}
	msg := strings.Join([]string{
		"From: Ada <ada@example.com>",
		"To: Local <local@example.com>",
		"Subject: Hello from the fixture",
		"Date: Tue, 1 Jan 2026 12:00:00 +0000",
		"Message-ID: <fixture-1@example.com>",
		"",
		"This is the body.",
		"",
	}, "\r\n")
	if err := os.WriteFile(filepath.Join(mail, "INBOX", "new", "fixture.msg"), []byte(msg), 0o644); err != nil {
		t.Fatal(err)
	}
	cals := filepath.Join(root, "cals")
	cards := filepath.Join(root, "cards")
	if err := os.MkdirAll(cals, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cards, 0o755); err != nil {
		t.Fatal(err)
	}

	himalaya := filepath.Join(root, "himalaya.toml")
	calendula := filepath.Join(root, "calendula.toml")
	cardamum := filepath.Join(root, "cardamum.toml")
	writeFile(t, himalaya, fmt.Sprintf(`
[accounts.work]
default = true
email = "local@example.com"
display-name = "Local"
maildir.root = %q
maildir.layout = "fs"
smtp.server = "smtp://%s"
message.send.save-copy = false

[accounts.mailonly]
email = "mailonly@example.com"
maildir.root = %q
maildir.layout = "fs"
`, mail, smtpAddr, mail))
	writeFile(t, calendula, fmt.Sprintf(`
[accounts.work]
default = true
vdir.root = %q
calendar.default = "personal"

[accounts.calonly]
vdir.root = %q
`, cals, cals))
	writeFile(t, cardamum, fmt.Sprintf(`
[accounts.work]
default = true
vdir.root = %q
addressbook.default = "people"
`, cards))

	runner, err := cli.Materialize(map[string][]string{
		"himalaya":  {himalaya},
		"calendula": {calendula},
		"cardamum":  {cardamum},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(runner.Cleanup)

	if _, err := runner.RunJSON(ctx, "calendula", "-a", "work", "calendar", "create", "personal"); err != nil {
		t.Fatal(err)
	}
	if _, err := runner.RunJSON(ctx, "cardamum", "-a", "work", "addressbook", "create", "people"); err != nil {
		t.Fatal(err)
	}
	added, err := runner.RunJSON(ctx, "cardamum", "-a", "work", "card", "add", "--addressbook=people", "--full-name=Ada Lovelace", "--email=ada@example.com")
	if err != nil {
		t.Fatal(err)
	}
	cardID, _ := added["id"].(string)
	if cardID == "" {
		t.Fatalf("card add: %#v", added)
	}

	mcpServer := mcp.NewServer(&mcp.Implementation{Name: "mcpager", Version: "0.1.0"}, nil)
	Register(mcpServer, runner)
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return mcpServer }, &mcp.StreamableHTTPOptions{
		Stateless:    true,
		JSONResponse: true,
	})
	routes := server.Routes(config.File{Path: "/mcp"}, "secret-token", handler)
	ts := httptest.NewServer(routes)
	t.Cleanup(ts.Close)

	denied, err := http.Post(ts.URL+"/mcp", "application/json", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	if err != nil {
		t.Fatal(err)
	}
	denied.Body.Close()
	if denied.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated mcp: %d", denied.StatusCode)
	}

	listed := call(t, ts.URL, "tools/list", map[string]any{})
	names := map[string]bool{}
	for _, item := range listed["tools"].([]any) {
		names[item.(map[string]any)["name"].(string)] = true
	}
	for _, name := range Names {
		if !names[name] {
			t.Errorf("tools/list missing %s", name)
		}
	}

	joined := asAccounts(t, callTool(t, ts.URL, "list_accounts", map[string]any{}))
	byName := map[string]accounts.Account{}
	for _, account := range joined.Accounts {
		byName[account.Name] = account
	}
	work := byName["work"]
	if work.Mail == nil || !work.Mail.Default || work.Calendar == nil || !work.Calendar.Default || work.Contacts == nil || !work.Contacts.Default {
		t.Fatalf("work was not joined across the three CLIs: %+v", work)
	}
	if byName["mailonly"].Mail == nil || byName["mailonly"].Calendar != nil || byName["mailonly"].Contacts != nil {
		t.Fatalf("mailonly: %+v", byName["mailonly"])
	}
	if byName["calonly"].Calendar == nil || byName["calonly"].Mail != nil || byName["calonly"].Contacts != nil {
		t.Fatalf("calonly: %+v", byName["calonly"])
	}
	if len(joined.Unavailable) != 0 {
		t.Fatalf("unavailable: %+v", joined.Unavailable)
	}

	messages := callTool(t, ts.URL, "list_messages", map[string]any{"account": "work"})
	envelopes := messages["envelopes"].([]any)
	if len(envelopes) != 1 {
		t.Fatalf("envelopes: %#v", messages)
	}
	env := envelopes[0].(map[string]any)
	if env["subject"] != "Hello from the fixture" {
		t.Fatalf("subject: %#v", env)
	}
	read := callTool(t, ts.URL, "read_message", map[string]any{
		"account":   "work",
		"messageId": env["id"],
	})
	if !strings.Contains(read["text"].(string), "This is the body.") {
		t.Fatalf("body: %#v", read["text"])
	}

	sent := callTool(t, ts.URL, "send_message", map[string]any{
		"account": "work",
		"to":      []string{"ada@example.com"},
		"subject": "Note from mcpager",
		"body":    "Sent body",
		"noSave":  true,
	})
	if sent["sent"] != true {
		t.Fatalf("send: %#v", sent)
	}
	if !strings.Contains(smtpBody.String(), "Subject: Note from mcpager") || !strings.Contains(smtpBody.String(), "Sent body") {
		t.Fatalf("smtp capture:\n%s", smtpBody.String())
	}

	calendars := callTool(t, ts.URL, "list_calendars", map[string]any{"account": "work"})
	if len(calendars["calendars"].([]any)) != 1 {
		t.Fatalf("calendars: %#v", calendars)
	}
	created := callTool(t, ts.URL, "create_event", map[string]any{
		"account":     "work",
		"calendar":    "personal",
		"summary":     "Standup",
		"start":       "2026-12-01T09:00",
		"end":         "2026-12-01T09:30",
		"timeZone":    "Europe/Moscow",
		"description": "Daily",
	})
	if created["id"] == "" || created["queued"] != false {
		t.Fatalf("create event: %#v", created)
	}
	events := callTool(t, ts.URL, "list_events", map[string]any{
		"account":  "work",
		"calendar": "personal",
		"from":     "2026-12-01",
		"to":       "2026-12-01",
	})
	found := false
	for _, item := range events["events"].([]any) {
		if item.(map[string]any)["summary"] == "Standup" {
			found = true
		}
	}
	if !found {
		t.Fatalf("events: %#v", events)
	}

	books := callTool(t, ts.URL, "list_addressbooks", map[string]any{"account": "work"})
	if len(books["addressbooks"].([]any)) != 1 {
		t.Fatalf("addressbooks: %#v", books)
	}
	updated := callTool(t, ts.URL, "update_contact", map[string]any{
		"account":     "work",
		"addressbook": "people",
		"cardId":      cardID,
		"title":       "Mathematician",
		"note":        "First programmer",
	})
	if updated["id"] != cardID {
		t.Fatalf("update: %#v", updated)
	}
	contacts := callTool(t, ts.URL, "list_contacts", map[string]any{
		"account":     "work",
		"addressbook": "people",
	})
	card := contacts["cards"].([]any)[0].(map[string]any)
	if card["title"] != "Mathematician" || card["note"] != "First programmer" || card["fullName"] != "Ada Lovelace" {
		t.Fatalf("card: %#v", card)
	}

	bad := call(t, ts.URL, "tools/call", map[string]any{
		"name":      "list_mailboxes",
		"arguments": map[string]any{"account": "-nope"},
	})
	if bad["isError"] != true {
		t.Fatalf("dash account: %#v", bad)
	}
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(strings.TrimSpace(body)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func callTool(t *testing.T, base, name string, args any) map[string]any {
	t.Helper()
	result := call(t, base, "tools/call", map[string]any{"name": name, "arguments": args})
	if result["isError"] == true {
		t.Fatalf("%s: %#v", name, result["content"])
	}
	structured, ok := result["structuredContent"].(map[string]any)
	if !ok {
		t.Fatalf("%s structured: %#v", name, result)
	}
	return structured
}

func call(t *testing.T, base, method string, params map[string]any) map[string]any {
	t.Helper()
	if params == nil {
		params = map[string]any{}
	}
	params["_meta"] = map[string]any{
		"io.modelcontextprotocol/protocolVersion":    "2026-07-28",
		"io.modelcontextprotocol/clientCapabilities": map[string]any{},
	}
	rawParams, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":%q,"params":%s}`, method, rawParams)
	req, err := http.NewRequest(http.MethodPost, base+"/mcp", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer secret-token")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", "2026-07-28")
	req.Header.Set("Mcp-Method", method)
	if method == "tools/call" {
		name, _ := params["name"].(string)
		req.Header.Set("Mcp-Name", name)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	payload, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%s %d %s", method, resp.StatusCode, payload)
	}
	var rpc struct {
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
		Result map[string]any `json:"result"`
	}
	if err := json.Unmarshal(payload, &rpc); err != nil {
		t.Fatalf("decode %s: %v\n%s", method, err, payload)
	}
	if rpc.Error != nil {
		t.Fatalf("%s rpc error: %s", method, rpc.Error.Message)
	}
	return rpc.Result
}

type joinedAccounts struct {
	Accounts    []accounts.Account `json:"accounts"`
	Unavailable []struct {
		CLI   string `json:"cli"`
		Error string `json:"error"`
	} `json:"unavailable"`
}

func asAccounts(t *testing.T, obj map[string]any) joinedAccounts {
	t.Helper()
	raw, err := json.Marshal(obj)
	if err != nil {
		t.Fatal(err)
	}
	var list joinedAccounts
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	return list
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func startSMTP(t *testing.T) (string, *lockedBuffer) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	body := &lockedBuffer{}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go serveSMTP(conn, body)
		}
	}()
	return ln.Addr().String(), body
}

func serveSMTP(conn net.Conn, body *lockedBuffer) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
	r := bufio.NewReader(conn)
	_, _ = io.WriteString(conn, "220 local\r\n")
	inData := false
	var msg bytes.Buffer
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		if inData {
			if strings.TrimRight(line, "\r\n") == "." {
				_, _ = io.WriteString(conn, "250 queued\r\n")
				_, _ = body.Write(msg.Bytes())
				msg.Reset()
				inData = false
			} else {
				msg.WriteString(line)
			}
			continue
		}
		cmd := strings.ToUpper(strings.TrimSpace(line))
		switch {
		case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
			_, _ = io.WriteString(conn, "250 local\r\n")
		case strings.HasPrefix(cmd, "DATA"):
			_, _ = io.WriteString(conn, "354 go\r\n")
			inData = true
		case strings.HasPrefix(cmd, "QUIT"):
			_, _ = io.WriteString(conn, "221 bye\r\n")
			return
		default:
			_, _ = io.WriteString(conn, "250 ok\r\n")
		}
	}
}
