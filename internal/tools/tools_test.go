package tools

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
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
	if rejectedSend(sendEmailInput{Account: "work", To: []string{"a@example.com"}, Body: "hi", Save: "Sent", NoSave: true}) == nil {
		t.Fatal("save and noSave together were accepted")
	}
	if rejectedSend(sendEmailInput{Account: "work", To: []string{"a@example.com"}, Body: "hi", ReplyTo: "bad\nid"}) == nil {
		t.Fatal("replyTo with a newline was accepted")
	}
	if _, err := createEventArgs(createEventInput{Summary: "x", Start: "2026-12-01", End: "2026-12-02", Duration: "P1D"}); err == nil {
		t.Fatal("end and duration together were accepted")
	}
	if _, err := updateContactArgs(updateContactInput{CardID: "id"}); err == nil {
		t.Fatal("update with no fields was accepted")
	}
	end, duration := "2026-12-02", "P1D"
	if _, err := updateEventArgs(updateEventInput{EventID: "id", End: &end, Duration: &duration}); err == nil {
		t.Fatal("update end and duration together were accepted")
	}
	if _, err := updateEventArgs(updateEventInput{EventID: "id"}); err == nil {
		t.Fatal("event update with no fields was accepted")
	}
	if _, err := searchEmailArgs(searchEmailsInput{}); err == nil {
		t.Fatal("empty email query was accepted")
	}
	if _, err := moveEmailArgs(moveEmailInput{Account: "work", MessageIDs: []string{"id"}}); err == nil {
		t.Fatal("move without a destination was accepted")
	}
	if _, err := moveEmailArgs(moveEmailInput{Account: "work", Destination: "Archive"}); err == nil {
		t.Fatal("move without ids was accepted")
	}
	if _, err := deleteEmailArgs(emailIDsInput{Account: "work", MessageIDs: []string{"1", ""}}); err == nil {
		t.Fatal("empty id was accepted")
	}
	if _, err := listEmailArgs(listEmailsInput{}); err == nil {
		t.Fatal("missing account was accepted")
	}
	if _, _, err := markEmailArgs(markEmailInput{Account: "work", MessageIDs: []string{"1"}}); err == nil {
		t.Fatal("mark with no flags was accepted")
	}
	if _, _, err := markEmailArgs(markEmailInput{Account: "work", MessageIDs: []string{"1"}, Add: []string{"deleted"}}); err == nil {
		t.Fatal("unknown flag was accepted")
	}
	if _, err := searchEmailArgs(searchEmailsInput{Account: "work", Query: "x", Sort: "relevance"}); err == nil {
		t.Fatal("unknown sort was accepted")
	}
	if rejectedSend(sendEmailInput{Account: "work", Body: "hi"}) == nil {
		t.Fatal("new email without to was accepted")
	}
	if rejectedSend(sendEmailInput{Account: "work", To: []string{"a@example.com"}, Body: "hi", ReplyAll: true}) == nil {
		t.Fatal("replyAll without replyTo was accepted")
	}
	if _, err := forwardEmailArgs(forwardEmailInput{Account: "work", MessageID: "1"}); err == nil {
		t.Fatal("forward without to was accepted")
	}
	if err := json.Unmarshal([]byte(`"/tmp/photo.jpg"`), new(sendAttachment)); err == nil {
		t.Fatal("attachment path string was accepted")
	}
	if err := json.Unmarshal([]byte(`{"path":"/tmp/photo.jpg"}`), new(sendAttachment)); err == nil {
		t.Fatal("attachment path object was accepted")
	}
	if rejectedSend(sendEmailInput{Account: "work", To: []string{"a@example.com"}, Body: "hi", Attachments: []sendAttachment{{URL: "file:///etc/passwd"}}}) == nil {
		t.Fatal("file url was accepted")
	}
	if rejectedSend(sendEmailInput{Account: "work", To: []string{"a@example.com"}, Body: "hi", Attachments: []sendAttachment{{URL: "ftp://example.com/a"}}}) == nil {
		t.Fatal("ftp url was accepted")
	}
	if rejectedSend(sendEmailInput{Account: "work", To: []string{"a@example.com"}, Body: "hi", Attachments: []sendAttachment{{Filename: "photo.jpg", MIME: "image/jpeg", Data: "!!!!"}}}) == nil {
		t.Fatal("invalid attachment base64 was accepted")
	}
	if rejectedSend(sendEmailInput{Account: "work", To: []string{"a@example.com"}, Body: "hi", Attachments: []sendAttachment{{}}}) == nil {
		t.Fatal("empty attachment was accepted")
	}
}

func TestToolsOnLocalStores(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	smtpAddr, smtpBody := startSMTP(t)
	root := t.TempDir()
	mail := filepath.Join(root, "mail")
	for _, box := range []string{"INBOX", "Sent", "Trash", "Archive"} {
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
		"References: <older@example.com>",
		"",
		"This is the body.",
		"",
	}, "\r\n")
	if err := os.WriteFile(filepath.Join(mail, "INBOX", "new", "fixture.msg"), []byte(msg), 0o644); err != nil {
		t.Fatal(err)
	}
	archived := strings.Join([]string{
		"From: Grace <grace@example.com>",
		"To: Local <local@example.com>",
		"Subject: Archived thread",
		"Date: Wed, 2 Jan 2026 12:00:00 +0000",
		"Message-ID: <archive-1@example.com>",
		"",
		"Archived body.",
		"",
	}, "\r\n")
	if err := os.WriteFile(filepath.Join(mail, "Archive", "new", "archive.msg"), []byte(archived), 0o644); err != nil {
		t.Fatal(err)
	}
	newsletter := strings.Join([]string{
		"From: News <news@example.com>",
		"To: Local <local@example.com>",
		"Subject: Newsletter",
		"Date: Thu, 3 Jan 2026 12:00:00 +0000",
		"Message-ID: <news-1@example.com>",
		"MIME-Version: 1.0",
		"Content-Type: text/html; charset=utf-8",
		"",
		"<html><head><style>p { color: red; }</style></head><body>",
		"<script>alert(1)</script><h1>Big&nbsp;news</h1>",
		"<p>First paragraph of the newsletter with plenty of words in it.</p>",
		"<ul><li>One</li><li>Two</li></ul>",
		"<p><a href=\"https://example.com/post\">Read more</a></p>",
		"</body></html>",
		"",
	}, "\r\n")
	if err := os.WriteFile(filepath.Join(mail, "Archive", "new", "news.msg"), []byte(newsletter), 0o644); err != nil {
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
mailbox.alias.trash = "Trash"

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
	Register(mcpServer, runner, map[string]string{
		"work":  "Work mail and calendar",
		"ghost": "Not a CLI account",
	})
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

	rawAccounts := callTool(t, ts.URL, "list_accounts", map[string]any{})
	joined := asAccounts(t, rawAccounts)
	byName := map[string]accounts.Account{}
	for _, account := range joined.Accounts {
		byName[account.Name] = account
	}
	work := byName["work"]
	if work.Mail == nil || !work.Mail.Default || work.Calendar == nil || !work.Calendar.Default || work.Contacts == nil || !work.Contacts.Default {
		t.Fatalf("work was not joined across the three CLIs: %+v", work)
	}
	if work.Description != "Work mail and calendar" {
		t.Fatalf("work description: %+v", work)
	}
	for _, item := range rawAccounts["accounts"].([]any) {
		row := item.(map[string]any)
		switch row["name"] {
		case "work":
			if row["description"] != "Work mail and calendar" {
				t.Fatalf("work description json: %#v", row)
			}
		case "mailonly", "calonly":
			if _, ok := row["description"]; ok {
				t.Fatalf("%s has a description: %#v", row["name"], row)
			}
		case "ghost":
			t.Fatalf("description created an account: %#v", row)
		}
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

	messages := callTool(t, ts.URL, "list_emails", map[string]any{"account": "work"})
	envelopes := messages["envelopes"].([]any)
	if len(envelopes) != 1 {
		t.Fatalf("envelopes: %#v", messages)
	}
	env := envelopes[0].(map[string]any)
	if env["subject"] != "Hello from the fixture" {
		t.Fatalf("subject: %#v", env)
	}
	read := callTool(t, ts.URL, "read_email", map[string]any{
		"account":   "work",
		"messageId": env["id"],
	})
	if !strings.Contains(read["text"].(string), "This is the body.") {
		t.Fatalf("body: %#v", read["text"])
	}
	replyID, _ := env["id"].(string)
	if replyID == "" {
		t.Fatalf("id: %#v", env["id"])
	}
	replyArgs := sendArgs(t, sendEmailInput{
		Account: "work",
		To:      []string{"ada@example.com"},
		Subject: "Threaded note",
		Body:    "Reply body",
		ReplyTo: replyID,
	})
	// Print the message reply would send. --send is what puts it on the
	// wire; dropping it here keeps the test from sending mail.
	rawReply := printUnsent(t, ctx, runner, himalaya, replyArgs)
	if !strings.Contains(rawReply, "In-Reply-To:") || !strings.Contains(rawReply, "fixture-1@example.com") {
		t.Fatalf("In-Reply-To missing:\n%s", rawReply)
	}
	if !strings.Contains(rawReply, "References:") || !strings.Contains(rawReply, "older@example.com") || !strings.Contains(rawReply, "fixture-1@example.com") {
		t.Fatalf("References missing:\n%s", rawReply)
	}
	if !strings.Contains(rawReply, "Subject: Threaded note") || strings.Contains(rawReply, "Subject: Re:") {
		t.Fatalf("subject:\n%s", rawReply)
	}
	searched := callTool(t, ts.URL, "search_emails", map[string]any{
		"account": "work",
		"query":   "subject:Hello",
	})
	if len(searched["envelopes"].([]any)) != 1 {
		t.Fatalf("search: %#v", searched)
	}
	moved := callTool(t, ts.URL, "move_email", map[string]any{
		"account":     "work",
		"folder":      "INBOX",
		"destination": "Sent",
		"messageIds":  []any{env["id"]},
	})
	if moved["count"] != float64(1) {
		t.Fatalf("move: %#v", moved)
	}
	sentBox := callTool(t, ts.URL, "list_emails", map[string]any{
		"account": "work",
		"folder":  "Sent",
	})
	movedID := sentBox["envelopes"].([]any)[0].(map[string]any)["id"]
	deletedMsg := callTool(t, ts.URL, "delete_email", map[string]any{
		"account":    "work",
		"folder":     "Sent",
		"messageIds": []any{movedID},
	})
	if deletedMsg["count"] != float64(1) {
		t.Fatalf("delete message: %#v", deletedMsg)
	}

	sent := callTool(t, ts.URL, "send_email", map[string]any{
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
	if strings.Contains(smtpBody.String(), "In-Reply-To") || strings.Contains(smtpBody.String(), "References:") {
		t.Fatalf("new email was threaded:\n%s", smtpBody.String())
	}

	archive := callTool(t, ts.URL, "list_emails", map[string]any{"account": "work", "folder": "Archive"})
	var archiveID, newsID string
	for _, item := range archive["envelopes"].([]any) {
		row := item.(map[string]any)
		for _, dropped := range []string{"messageId", "inReplyTo", "size"} {
			if _, ok := row[dropped]; ok {
				t.Fatalf("envelope keeps %s: %#v", dropped, row)
			}
		}
		from, _ := row["from"].([]any)
		switch row["subject"] {
		case "Archived thread":
			archiveID, _ = row["id"].(string)
			if len(from) != 1 || from[0] != "Grace <grace@example.com>" {
				t.Fatalf("compact from: %#v", row)
			}
		case "Newsletter":
			newsID, _ = row["id"].(string)
		}
	}
	if archiveID == "" || newsID == "" {
		t.Fatalf("archive: %#v", archive)
	}

	rawArchiveReply := printUnsent(t, ctx, runner, himalaya, sendArgs(t, sendEmailInput{
		Account:       "work",
		Body:          "Thanks",
		ReplyTo:       archiveID,
		ReplyToFolder: "Archive",
	}))
	if !strings.Contains(rawArchiveReply, "archive-1@example.com") || !strings.Contains(rawArchiveReply, "Subject: Re: Archived thread") || !strings.Contains(rawArchiveReply, "grace@example.com") {
		t.Fatalf("reply in Archive:\n%s", rawArchiveReply)
	}

	plain := callTool(t, ts.URL, "read_email", map[string]any{"account": "work", "folder": "Archive", "messageId": archiveID})
	if _, ok := plain["html"]; ok || plain["truncated"] != nil || !strings.Contains(plain["text"].(string), "Archived body.") {
		t.Fatalf("plain read: %#v", plain)
	}
	short := callTool(t, ts.URL, "read_email", map[string]any{"account": "work", "folder": "Archive", "messageId": newsID, "maxChars": 20})
	if short["textFromHtml"] != true || short["truncated"] != true || len([]rune(short["text"].(string))) != 20 {
		t.Fatalf("short read: %#v", short)
	}
	if _, ok := short["html"]; ok {
		t.Fatalf("html kept: %#v", short)
	}
	full := callTool(t, ts.URL, "read_email", map[string]any{"account": "work", "folder": "Archive", "messageId": newsID, "maxChars": 0})
	text := full["text"].(string)
	for _, want := range []string{"Big news", "First paragraph", "- One", "Read more (https://example.com/post)"} {
		if !strings.Contains(text, want) {
			t.Fatalf("html text missing %q:\n%s", want, text)
		}
	}
	for _, unwanted := range []string{"alert", "color", "<p>"} {
		if strings.Contains(text, unwanted) {
			t.Fatalf("html text keeps %q:\n%s", unwanted, text)
		}
	}
	withHTML := callTool(t, ts.URL, "read_email", map[string]any{"account": "work", "folder": "Archive", "messageId": newsID, "includeHtml": true})
	if !strings.Contains(fmt.Sprint(withHTML["html"]), "<h1>") {
		t.Fatalf("includeHtml: %#v", withHTML["html"])
	}

	marked := callTool(t, ts.URL, "mark_email", map[string]any{
		"account":    "work",
		"folder":     "Archive",
		"messageIds": []any{archiveID, newsID},
		"add":        []any{"flagged", "seen"},
	})
	if marked["added"] == nil || marked["removed"] != nil {
		t.Fatalf("mark: %#v", marked)
	}
	unmarked := callTool(t, ts.URL, "mark_email", map[string]any{
		"account":    "work",
		"folder":     "Archive",
		"messageIds": []any{newsID},
		"remove":     []any{"seen"},
	})
	if unmarked["removed"] == nil {
		t.Fatalf("unmark: %#v", unmarked)
	}
	archive = callTool(t, ts.URL, "list_emails", map[string]any{"account": "work", "folder": "Archive"})
	for _, item := range archive["envelopes"].([]any) {
		row := item.(map[string]any)
		flags := fmt.Sprint(row["flags"])
		wantSeen := row["id"] == archiveID
		if !strings.Contains(flags, "flagged") || strings.Contains(flags, "seen") != wantSeen {
			t.Fatalf("flags after mark (stale cache?): %#v", row)
		}
	}
	flagged := callTool(t, ts.URL, "search_emails", map[string]any{
		"account": "work",
		"folder":  "Archive",
		"query":   "is:flagged is:unread",
		"sort":    "newest-first",
	})
	if rows := flagged["envelopes"].([]any); len(rows) != 1 || rows[0].(map[string]any)["id"] != newsID {
		t.Fatalf("search is:flagged is:unread: %#v", flagged)
	}

	forwarded := callTool(t, ts.URL, "forward_email", map[string]any{
		"account":   "work",
		"folder":    "Archive",
		"messageId": archiveID,
		"to":        []any{"bob@example.com"},
		"body":      "FYI below",
		"noSave":    true,
	})
	if forwarded["sent"] != true {
		t.Fatalf("forward: %#v", forwarded)
	}
	if body := smtpBody.String(); !strings.Contains(body, "FYI below") || !strings.Contains(body, "Archived thread") || !strings.Contains(body, "bob@example.com") {
		t.Fatalf("forward capture:\n%s", body)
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
	got := callTool(t, ts.URL, "get_event", map[string]any{
		"account":  "work",
		"calendar": "personal",
		"eventId":  created["id"],
	})
	if got["events"].([]any)[0].(map[string]any)["summary"] != "Standup" {
		t.Fatalf("get event: %#v", got)
	}
	updatedEvent := callTool(t, ts.URL, "update_event", map[string]any{
		"account":  "work",
		"calendar": "personal",
		"eventId":  created["id"],
		"summary":  "Standup later",
	})
	if updatedEvent["id"] != created["id"] {
		t.Fatalf("update event: %#v", updatedEvent)
	}
	events = callTool(t, ts.URL, "list_events", map[string]any{
		"account":  "work",
		"calendar": "personal",
		"from":     "2026-12-01",
		"to":       "2026-12-01",
	})
	kept := events["events"].([]any)[0].(map[string]any)
	if kept["summary"] != "Standup later" || kept["description"] != "Daily" {
		t.Fatalf("updated event: %#v", kept)
	}
	removed := callTool(t, ts.URL, "delete_event", map[string]any{
		"account":  "work",
		"calendar": "personal",
		"eventId":  created["id"],
	})
	if removed["id"] != created["id"] {
		t.Fatalf("delete event: %#v", removed)
	}

	books := callTool(t, ts.URL, "list_address_books", map[string]any{"account": "work"})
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
		"name":      "list_email_folders",
		"arguments": map[string]any{"account": "-nope"},
	})
	if bad["isError"] != true {
		t.Fatalf("dash account: %#v", bad)
	}
}

func TestDescriptionsOmitCLINames(t *testing.T) {
	ctx := context.Background()
	mcpServer := mcp.NewServer(&mcp.Implementation{Name: "mcpager", Version: "0.3.0"}, &mcp.ServerOptions{
		Instructions: Instructions("", nil),
	})
	Register(mcpServer, nil, nil)
	instructions := Instructions("", nil)
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := mcpServer.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = serverSession.Close() })
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = clientSession.Close() })

	init := clientSession.InitializeResult()
	if init == nil || init.Instructions != instructions {
		t.Fatalf("instructions: %#v", init)
	}
	assertNoCLI(t, "instructions", instructions)
	if !strings.Contains(instructions, "call list_accounts") || !strings.Contains(instructions, "descriptions") {
		t.Fatalf("instructions do not name descriptions: %s", instructions)
	}
	if strings.Contains(instructions, "omit account") {
		t.Fatalf("instructions still tell the client to omit account: %s", instructions)
	}
	for _, part := range []string{
		"Always pass account",
		"search_emails is slow, often a minute on Gmail",
		"use list_emails with a short page",
		"do not call search_emails and list_emails for the same folder in one turn",
		"replyToFolder",
		"safe to retry",
	} {
		if !strings.Contains(instructions, part) {
			t.Errorf("instructions missing %q: %s", part, instructions)
		}
	}
	for _, name := range []string{"work-pinely", "work-marketmaking"} {
		if strings.Contains(instructions, name) {
			t.Errorf("built-in instructions name account %s", name)
		}
	}
	for _, name := range Names {
		if writesTool(name) && !strings.Contains(instructions, name) {
			t.Errorf("instructions do not name write tool %s", name)
		}
	}

	listed, err := clientSession.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(listed.Tools))
	writes := map[string]bool{
		"send_email":     true,
		"forward_email":  true,
		"mark_email":     true,
		"delete_email":   true,
		"move_email":     true,
		"create_event":   true,
		"update_event":   true,
		"delete_event":   true,
		"update_contact": true,
	}
	folderTools := map[string]bool{
		"list_emails":   true,
		"read_email":    true,
		"search_emails": true,
		"delete_email":  true,
		"move_email":    true,
		"mark_email":    true,
		"forward_email": true,
	}
	for _, tool := range listed.Tools {
		names = append(names, tool.Name)
		assertNoCLI(t, tool.Name, tool.Description)
		if strings.Count(tool.Description, ".") != 1 {
			t.Errorf("%s description is not one sentence: %s", tool.Name, tool.Description)
		}
		props := schemaProperties(t, tool)
		if _, ok := props["mailbox"]; ok {
			t.Errorf("%s schema still has mailbox", tool.Name)
		}
		if folderTools[tool.Name] {
			folder, ok := props["folder"].(map[string]any)
			if !ok {
				t.Errorf("%s schema has no folder", tool.Name)
			} else if !strings.Contains(fmt.Sprint(folder["description"]), "Inbox") {
				t.Errorf("%s folder description = %#v", tool.Name, folder["description"])
			}
		}
		if tool.Name == "list_accounts" && !strings.Contains(tool.Description, "description") {
			t.Errorf("list_accounts description = %s", tool.Description)
		}
		if account, ok := props["account"].(map[string]any); ok {
			text := fmt.Sprint(account["description"])
			if strings.Contains(text, "Omit for the default") {
				t.Errorf("%s account description = %s", tool.Name, text)
			}
		}
		if tool.Name == "send_email" {
			replyTo, ok := props["replyTo"].(map[string]any)
			if !ok || !strings.Contains(fmt.Sprint(replyTo["description"]), "Omit to send a new email.") {
				t.Errorf("send_email replyTo = %#v", props["replyTo"])
			}
			attachments, ok := props["attachments"].(map[string]any)
			text := fmt.Sprint(attachments["description"])
			if !ok || !strings.Contains(text, "filename") || !strings.Contains(text, "base64") || !strings.Contains(text, "url") || strings.Contains(text, "path") {
				t.Errorf("send_email attachments = %#v", props["attachments"])
			}
		}
		if tool.Name == "read_email" {
			attachments, ok := props["attachments"].(map[string]any)
			if !ok || !strings.Contains(fmt.Sprint(attachments["description"]), "base64") {
				t.Errorf("read_email attachments = %#v", props["attachments"])
			}
		}
		if tool.Name == "delete_email" {
			if _, ok := props["attachments"]; ok {
				t.Errorf("delete_email schema advertises attachments: %#v", props["attachments"])
			}
		}
		if tool.Name == "read_email" {
			id, _ := props["messageId"].(map[string]any)
			if id["description"] != "Email id from list_emails or search_emails." {
				t.Errorf("%s messageId = %#v", tool.Name, props["messageId"])
			}
		}
		if tool.Name == "delete_email" || tool.Name == "move_email" || tool.Name == "mark_email" {
			ids, _ := props["messageIds"].(map[string]any)
			if ids["type"] != "array" {
				t.Errorf("%s messageIds = %#v", tool.Name, props["messageIds"])
			}
		}
		if tool.Name != "list_accounts" && !slices.Contains(requiredProps(t, tool), "account") {
			t.Errorf("%s does not require account", tool.Name)
		}
		if tool.Name == "search_emails" {
			sort, _ := props["sort"].(map[string]any)
			if fmt.Sprint(sort["enum"]) != "[newest-first oldest-first title sender]" {
				t.Errorf("search_emails sort = %#v", props["sort"])
			}
			query, _ := props["query"].(map[string]any)
			for _, term := range []string{"is:unread", "has:attachment", "date:7d..", "@domain"} {
				if !strings.Contains(fmt.Sprint(query["description"]), term) {
					t.Errorf("search_emails query does not document %s", term)
				}
			}
		}
		if tool.Name == "mark_email" {
			add, _ := props["add"].(map[string]any)
			items, _ := add["items"].(map[string]any)
			if !strings.Contains(fmt.Sprint(items["enum"]), "seen") {
				t.Errorf("mark_email add = %#v", props["add"])
			}
		}
		raw, err := json.Marshal(tool)
		if err != nil {
			t.Fatal(err)
		}
		var obj any
		if err := json.Unmarshal(raw, &obj); err != nil {
			t.Fatal(err)
		}
		walkDescriptions(t, tool.Name, obj)
		if writes[tool.Name] {
			if tool.Annotations == nil || tool.Annotations.DestructiveHint == nil || !*tool.Annotations.DestructiveHint || tool.Annotations.ReadOnlyHint {
				t.Errorf("%s annotations = %#v, want destructive", tool.Name, tool.Annotations)
			}
			continue
		}
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("%s annotations = %#v, want read-only", tool.Name, tool.Annotations)
		}
	}
	want := slices.Clone(Names)
	slices.Sort(names)
	slices.Sort(want)
	if !slices.Equal(names, want) {
		t.Fatalf("tools = %v, want %v", names, want)
	}
}

func TestMailAndEventArgv(t *testing.T) {
	page := 2
	size := 10
	got, err := listEmailArgs(listEmailsInput{Account: "work"})
	mustArgs(t, got, err, "-a", "work", "envelope", "list", "--page-size=10")
	got, err = listEmailArgs(listEmailsInput{Account: "work", Folder: "INBOX", PageSize: &page})
	mustArgs(t, got, err, "-a", "work", "envelope", "list", "--mailbox=INBOX", "--page-size=2")
	got, err = searchEmailArgs(searchEmailsInput{Account: "work", Query: "is:unread", Sort: "newest-first"})
	mustArgs(t, got, err, "-a", "work", "envelope", "search", "--page-size=10", "--sort=newest-first", "--", "is:unread")
	got, err = searchEmailArgs(searchEmailsInput{
		Account:  "work",
		Folder:   "INBOX",
		Query:    "from:ada subject:hi",
		Page:     &page,
		PageSize: &size,
	})
	mustArgs(t, got, err, "-a", "work", "envelope", "search", "--mailbox=INBOX", "--page=2", "--page-size=10", "--", "from:ada subject:hi")
	got, err = readEmailArgs(readEmailInput{Account: "work", Folder: "INBOX", MessageID: "42"})
	mustArgs(t, got, err, "-a", "work", "message", "read", "--mailbox=INBOX", "--", "42")
	got, err = deleteEmailArgs(emailIDsInput{Account: "work", Folder: "INBOX", MessageIDs: []string{"42", "43"}})
	mustArgs(t, got, err, "-a", "work", "message", "delete", "--mailbox=INBOX", "--", "42", "43")
	got, err = moveEmailArgs(moveEmailInput{Account: "work", Folder: "INBOX", Destination: "Archive", MessageIDs: []string{"42"}})
	mustArgs(t, got, err, "-a", "work", "message", "move", "--from=INBOX", "--to=Archive", "--", "42")
	addArgs, removeArgs, err := markEmailArgs(markEmailInput{Account: "work", Folder: "Archive", MessageIDs: []string{"1", "2"}, Add: []string{"flagged"}, Remove: []string{"seen"}})
	mustArgs(t, addArgs, err, "-a", "work", "flag", "add", "--mailbox=Archive", "--flag=flagged", "--", "1", "2")
	mustArgs(t, removeArgs, err, "-a", "work", "flag", "remove", "--mailbox=Archive", "--flag=seen", "--", "1", "2")
	got, err = forwardEmailArgs(forwardEmailInput{Account: "work", Folder: "Archive", MessageID: "7", To: []string{"bob@example.com"}, NoAttachments: true, NoSave: true})
	mustArgs(t, got, err, "-a", "work", "message", "forward", "--send", "--mailbox=Archive", "--to=bob@example.com", "--body=", "--no-attachments", "--no-save", "--", "7")
	got = sendArgs(t, sendEmailInput{Account: "work", Body: "Thanks", ReplyTo: "9", ReplyToFolder: "Archive", ReplyAll: true})
	mustArgs(t, got, nil, "-a", "work", "message", "reply", "--send", "--mailbox=Archive", "--all", "--body=Thanks", "--", "9")
	got = sendArgs(t, sendEmailInput{
		Account: "work",
		To:      []string{"ada@example.com"},
		Subject: "Note",
		Body:    "Sent body",
		NoSave:  true,
	})
	mustArgs(t, got, nil, "-a", "work", "message", "compose", "--send", "--to=ada@example.com", "--subject=Note", "--body=Sent body", "--no-save")
	got = sendArgs(t, sendEmailInput{
		Account: "work",
		To:      []string{"ada@example.com"},
		Subject: "Note",
		Body:    "Sent body",
		NoSave:  true,
		Attachments: []sendAttachment{
			{Filename: "note.txt", MIME: "text/plain", Data: base64.StdEncoding.EncodeToString([]byte("hello attachment"))},
			{Filename: "other.txt", MIME: "text/plain", Data: base64.StdEncoding.EncodeToString([]byte("second"))},
		},
	})
	got = stripAttach(t, got, "note.txt", "other.txt")
	mustArgs(t, got, nil, "-a", "work", "message", "compose", "--send", "--to=ada@example.com", "--subject=Note", "--body=Sent body", "--no-save")
	got = sendArgs(t, sendEmailInput{
		Account: "work",
		To:      []string{"ada@example.com"},
		Subject: "Threaded note",
		Body:    "Reply body",
		NoSave:  true,
		ReplyTo: "42",
	})
	mustArgs(t, got, nil, "-a", "work", "message", "reply", "--send", "--to=ada@example.com", "--subject=Threaded note", "--body=Reply body", "--no-save", "--", "42")
	got = sendArgs(t, sendEmailInput{
		Account: "work",
		To:      []string{"ada@example.com"},
		Subject: "Threaded note",
		Body:    "Reply body",
		NoSave:  true,
		ReplyTo: "42",
		Attachments: []sendAttachment{
			{Filename: "note.txt", MIME: "text/plain", Data: base64.StdEncoding.EncodeToString([]byte("hello attachment"))},
		},
	})
	got = stripAttach(t, got, "note.txt")
	mustArgs(t, got, nil, "-a", "work", "message", "reply", "--send", "--to=ada@example.com", "--subject=Threaded note", "--body=Reply body", "--no-save", "--", "42")

	got, err = getEventArgs(eventRefInput{Account: "work", Calendar: "personal", EventID: "evt-1"})
	mustArgs(t, got, err, "-a", "work", "event", "read", "--calendar=personal", "--", "evt-1")
	got, err = deleteEventArgs(eventRefInput{Account: "work", Calendar: "personal", EventID: "evt-1"})
	mustArgs(t, got, err, "-a", "work", "event", "delete", "--calendar=personal", "--", "evt-1")
	summary := "Standup"
	location := "Room"
	got, err = updateEventArgs(updateEventInput{
		Account:  "work",
		Calendar: "personal",
		EventID:  "evt-1",
		Summary:  &summary,
		Location: &location,
	})
	mustArgs(t, got, err, "-a", "work", "event", "update", "--calendar=personal", "--summary=Standup", "--location=Room", "--", "evt-1")
	got, err = searchEventArgs(searchEventsInput{Account: "work", Calendar: "personal", Query: "summary:standup"})
	mustArgs(t, got, err, "-a", "work", "event", "search", "--calendar=personal", "--", "summary:standup")
}

func TestEmailAttachments(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	root := t.TempDir()
	mail := filepath.Join(root, "mail")
	for _, sub := range []string{"cur", "new", "tmp"} {
		if err := os.MkdirAll(filepath.Join(mail, "INBOX", sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	payload := []byte("Note body")
	msg := strings.Join([]string{
		"From: Ada <ada@example.com>",
		"To: Local <local@example.com>",
		"Subject: With a file",
		"Date: Tue, 1 Jan 2026 12:00:00 +0000",
		"Message-ID: <fixture-attach@example.com>",
		"MIME-Version: 1.0",
		"Content-Type: multipart/mixed; boundary=\"mcpager-bound\"",
		"",
		"--mcpager-bound",
		"Content-Type: text/plain; charset=utf-8",
		"",
		"This is the body.",
		"--mcpager-bound",
		"Content-Type: text/plain; name=\"note.txt\"",
		"Content-Disposition: attachment; filename=\"note.txt\"",
		"Content-Transfer-Encoding: base64",
		"",
		base64.StdEncoding.EncodeToString(payload),
		"--mcpager-bound--",
		"",
	}, "\r\n")
	if err := os.WriteFile(filepath.Join(mail, "INBOX", "new", "attach.msg"), []byte(msg), 0o644); err != nil {
		t.Fatal(err)
	}
	himalaya := filepath.Join(root, "himalaya.toml")
	writeFile(t, himalaya, fmt.Sprintf(`
[accounts.work]
default = true
email = "local@example.com"
display-name = "Local"
maildir.root = %q
maildir.layout = "fs"
message.send.save-copy = false
`, mail))

	runner, err := cli.Materialize(map[string][]string{"himalaya": {himalaya}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(runner.Cleanup)

	mcpServer := mcp.NewServer(&mcp.Implementation{Name: "mcpager", Version: "0.4.3"}, nil)
	Register(mcpServer, runner, nil)
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return mcpServer }, &mcp.StreamableHTTPOptions{
		Stateless:    true,
		JSONResponse: true,
	})
	ts := httptest.NewServer(server.Routes(config.File{Path: "/mcp"}, "secret-token", handler))
	t.Cleanup(ts.Close)

	messages := callTool(t, ts.URL, "list_emails", map[string]any{"account": "work"})
	envelopes := messages["envelopes"].([]any)
	if len(envelopes) != 1 {
		t.Fatalf("envelopes: %#v", messages)
	}
	id := envelopes[0].(map[string]any)["id"]
	plain := callTool(t, ts.URL, "read_email", map[string]any{
		"account":   "work",
		"messageId": id,
	})
	if _, ok := plain["attachments"]; ok {
		t.Fatalf("attachments were returned without being asked: %#v", plain["attachments"])
	}
	if !strings.Contains(plain["text"].(string), "This is the body.") {
		t.Fatalf("body: %#v", plain["text"])
	}
	read := callTool(t, ts.URL, "read_email", map[string]any{
		"account":     "work",
		"messageId":   id,
		"attachments": true,
	})
	if !strings.Contains(read["text"].(string), "This is the body.") {
		t.Fatalf("body with attachments: %#v", read["text"])
	}
	files, ok := read["attachments"].([]any)
	if !ok || len(files) != 1 {
		t.Fatalf("attachments: %#v", read["attachments"])
	}
	file := files[0].(map[string]any)
	if file["filename"] != "note.txt" {
		t.Fatalf("filename: %#v", file)
	}
	decoded, err := base64.StdEncoding.DecodeString(file["data"].(string))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(decoded, payload) {
		t.Fatalf("content: %q", decoded)
	}

	photo := []byte("photo-bytes")
	byteArgs, byteCleanup, err := sendEmailArgs(context.Background(), sendEmailInput{
		Account: "work",
		To:      []string{"ada@example.com"},
		Subject: "Photo",
		Body:    "See attached",
		NoSave:  true,
		Attachments: []sendAttachment{{
			Filename: "photo.jpg",
			MIME:     "image/jpeg",
			Data:     base64.StdEncoding.EncodeToString(photo),
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer byteCleanup()
	var temp string
	for _, arg := range byteArgs {
		if strings.HasPrefix(arg, "--attach=") {
			temp = strings.TrimPrefix(arg, "--attach=")
		}
	}
	if filepath.Base(temp) != "photo.jpg" {
		t.Fatalf("temp name: %q", temp)
	}
	// --send is stripped here too. The bytes came from the client, not a server path.
	printed := printUnsent(t, ctx, runner, himalaya, byteArgs)
	if !strings.Contains(printed, "photo.jpg") || !strings.Contains(printed, base64.StdEncoding.EncodeToString(photo)) {
		t.Fatalf("photo missing:\n%s", printed)
	}
	byteCleanup()
	if _, err := os.Stat(temp); !os.IsNotExist(err) {
		t.Fatalf("temp attachment remains: %v", err)
	}
}

func TestAttachmentURLBlocked(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		http.Error(w, "should not be fetched", http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	blocked := []string{
		srv.URL + "/note.txt",
		"http://127.0.0.1/x",
		"http://10.1.2.3/x",
		"http://192.168.1.9/x",
		"http://172.16.0.1/x",
		"http://169.254.169.254/latest/meta-data",
		"http://[::1]/x",
		"http://localhost/x",
		"http://0.0.0.0/x",
		"https://[fd00::1]/x",
		"file:///etc/passwd",
	}
	for _, raw := range blocked {
		if _, _, err := downloadAttachment(context.Background(), raw); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	if called {
		t.Fatal("loopback url was fetched")
	}
	if err := attachmentHostAllowed(context.Background(), "169.254.169.254"); err == nil {
		t.Fatal("metadata address was allowed")
	}
}

func TestSharedAndThisNetworkAreNotPublic(t *testing.T) {
	// Go's IsPrivate is RFC 1918 only, and IsUnspecified is only 0.0.0.0 and ::.
	// These addresses must still be refused before a download starts.
	blocked := []string{
		"100.64.0.1",
		"100.127.255.254",
		"100.100.100.200",
		"0.0.0.1",
		"0.255.255.255",
		"::ffff:100.64.0.1",
		"::ffff:0.1.2.3",
	}
	for _, raw := range blocked {
		ip := net.ParseIP(raw)
		if ip == nil {
			t.Fatalf("parse %s", raw)
		}
		if publicAttachmentIP(ip) {
			t.Errorf("%s treated as public", raw)
		}
		rawURL := "http://" + raw + "/"
		if strings.Contains(raw, ":") {
			rawURL = "http://[" + raw + "]/"
		}
		if _, _, err := downloadAttachment(context.Background(), rawURL); err == nil || !strings.Contains(err.Error(), "not public") {
			t.Errorf("download %s: %v", rawURL, err)
		}
	}
	for _, raw := range []string{"100.63.255.255", "100.128.0.1", "1.1.1.1", "8.8.8.8"} {
		if !publicAttachmentIP(net.ParseIP(raw)) {
			t.Errorf("%s was rejected", raw)
		}
	}
}

func TestAttachmentNames(t *testing.T) {
	if urlBase("https://example.com/") != "" || urlBase("https://example.com") != "" {
		t.Fatalf("slash url base: %q %q", urlBase("https://example.com/"), urlBase("https://example.com"))
	}
	name, err := attachmentName("/", "")
	if err != nil || name != "attachment" {
		t.Fatalf("slash name: %q %v", name, err)
	}
	name, err = attachmentName(urlBase("https://example.com/"), "image/jpeg")
	if err != nil || name != "attachment.jpg" {
		t.Fatalf("slash jpeg name: %q %v", name, err)
	}

	files := []sendAttachment{
		{Filename: "note.txt", MIME: "text/plain", Data: base64.StdEncoding.EncodeToString([]byte("one"))},
		{Filename: "note.txt", MIME: "text/plain", Data: base64.StdEncoding.EncodeToString([]byte("two"))},
		{Filename: "note-2.txt", MIME: "text/plain", Data: base64.StdEncoding.EncodeToString([]byte("three"))},
	}
	args, cleanup, err := sendEmailArgs(context.Background(), sendEmailInput{
		Account:     "work",
		To:          []string{"a@example.com"},
		Body:        "hi",
		Attachments: files,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	got := map[string]string{}
	for _, arg := range args {
		path, ok := strings.CutPrefix(arg, "--attach=")
		if !ok {
			continue
		}
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		got[filepath.Base(path)] = string(body)
	}
	if len(got) != 3 || got["note.txt"] != "one" || got["note-2.txt"] != "two" {
		t.Fatalf("names collided: %#v", got)
	}
	kept := false
	for name, body := range got {
		if body != "three" {
			continue
		}
		if name == "note.txt" || name == "note-2.txt" {
			t.Fatalf("third file overwrote %s", name)
		}
		kept = true
	}
	if !kept {
		t.Fatalf("third file missing: %#v", got)
	}
}

func TestSendAttachmentBytes(t *testing.T) {
	photo := []byte{0xff, 0xd8, 0xff, 0xd9}
	encoded := base64.StdEncoding.EncodeToString(photo)
	shapes := []string{
		`{"filename":"photo.jpg","mime":"image/jpeg","data":"` + encoded + `","id":"3","size":4,"path":null}`,
		`{"type":"image","mimeType":"image/jpeg","data":"` + encoded + `","name":"photo.jpg"}`,
		`{"type":"resource","resource":{"uri":"file:///chat/photo.jpg","mimeType":"image/jpeg","blob":"` + encoded + `"}}`,
	}
	for _, shape := range shapes {
		var item sendAttachment
		if err := json.Unmarshal([]byte(shape), &item); err != nil {
			t.Fatal(err)
		}
		if item.URL != "" {
			t.Fatalf("url was required for %s", shape)
		}
		args, cleanup, err := sendEmailArgs(context.Background(), sendEmailInput{
			Account:     "work",
			To:          []string{"a@example.com"},
			Body:        "hi",
			Attachments: []sendAttachment{item},
		})
		if err != nil {
			t.Fatal(err)
		}
		var temp string
		for _, arg := range args {
			if strings.HasPrefix(arg, "--attach=") {
				temp = strings.TrimPrefix(arg, "--attach=")
			}
		}
		if filepath.Base(temp) != "photo.jpg" {
			cleanup()
			t.Fatalf("name %q from %s", temp, shape)
		}
		got, err := os.ReadFile(temp)
		cleanup()
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, photo) {
			t.Fatalf("bytes %q from %s", got, shape)
		}
		if _, err := os.Stat(temp); !os.IsNotExist(err) {
			t.Fatalf("temp file remains after cleanup: %v", err)
		}
	}

	var sneaky sendAttachment
	if err := json.Unmarshal([]byte(`{"filename":"../../photo.jpg","mime":"image/jpeg","data":"`+encoded+`"}`), &sneaky); err != nil {
		t.Fatal(err)
	}
	args, cleanup, err := sendEmailArgs(context.Background(), sendEmailInput{
		Account:     "work",
		To:          []string{"a@example.com"},
		Body:        "hi",
		Attachments: []sendAttachment{sneaky},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	for _, arg := range args {
		path := strings.TrimPrefix(arg, "--attach=")
		if path == arg {
			continue
		}
		if filepath.Base(path) != "photo.jpg" || strings.Contains(path, "..") {
			t.Fatalf("escaped temp path: %s", path)
		}
		if !strings.Contains(path, "mcpager-attach-") {
			t.Fatalf("temp path: %s", path)
		}
	}
}

func TestSendAttachmentSchema(t *testing.T) {
	schema := sendEmailSchema()
	resolved, err := schema.Resolve(&jsonschema.ResolveOptions{ValidateDefaults: true})
	if err != nil {
		t.Fatal(err)
	}
	encoded := base64.StdEncoding.EncodeToString([]byte("photo-bytes"))
	for _, raw := range []string{
		`{"account":"work","to":["a@example.com"],"body":"hi","attachments":[{"filename":"photo.jpg","mime":"image/jpeg","data":"` + encoded + `","id":"3","size":4,"path":null}]}`,
		`{"account":"work","to":["a@example.com"],"body":"hi","attachments":[{"type":"image","mimeType":"image/jpeg","data":"` + encoded + `","name":"photo.jpg"}]}`,
		`{"account":"work","to":["a@example.com"],"body":"hi","attachments":[{"type":"resource","resource":{"uri":"photo.jpg","mimeType":"image/jpeg","blob":"` + encoded + `"}}]}`,
		`{"account":"work","to":["a@example.com"],"body":"hi","attachments":[{"url":"https://example.com/photo.jpg"}]}`,
	} {
		var value any
		if err := json.Unmarshal([]byte(raw), &value); err != nil {
			t.Fatal(err)
		}
		if err := resolved.Validate(&value); err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
	}
	var pathString any
	if err := json.Unmarshal([]byte(`{"account":"work","to":["a@example.com"],"body":"hi","attachments":["/tmp/already-there"]}`), &pathString); err != nil {
		t.Fatal(err)
	}
	if err := resolved.Validate(&pathString); err == nil {
		t.Fatal("attachment path string validated")
	}
}

func stripAttach(t *testing.T, args []string, names ...string) []string {
	t.Helper()
	var rest []string
	var got []string
	for _, arg := range args {
		path, ok := strings.CutPrefix(arg, "--attach=")
		if !ok {
			rest = append(rest, arg)
			continue
		}
		got = append(got, filepath.Base(path))
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if len(body) == 0 {
			t.Fatalf("empty attachment %s", path)
		}
	}
	if !slices.Equal(got, names) {
		t.Fatalf("attachment names = %v, want %v", got, names)
	}
	return rest
}

func sendArgs(t *testing.T, in sendEmailInput) []string {
	t.Helper()
	args, cleanup, err := sendEmailArgs(context.Background(), in)
	t.Cleanup(cleanup)
	if err != nil {
		t.Fatal(err)
	}
	return args
}

func rejectedSend(in sendEmailInput) error {
	_, cleanup, err := sendEmailArgs(context.Background(), in)
	cleanup()
	return err
}

func schemaProperties(t *testing.T, tool *mcp.Tool) map[string]any {
	t.Helper()
	raw, err := json.Marshal(tool.InputSchema)
	if err != nil {
		t.Fatal(err)
	}
	var schema map[string]any
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatalf("%s schema: %v\n%s", tool.Name, err, raw)
	}
	props, _ := schema["properties"].(map[string]any)
	if props == nil {
		if schema["type"] == "object" {
			return map[string]any{}
		}
		t.Fatalf("%s schema has no properties: %s", tool.Name, raw)
	}
	return props
}

// printUnsent runs the send_email argv with --send removed, so the CLI
// prints the message it would send and the test does not send mail.
func printUnsent(t *testing.T, ctx context.Context, runner *cli.Runner, config string, args []string) string {
	t.Helper()
	printed := []string{"--log-level", "off"}
	for _, arg := range args {
		if arg == "--send" || arg == "--no-save" {
			continue
		}
		printed = append(printed, arg)
	}
	cmd, err := runner.Command(ctx, "himalaya", []string{config}, printed...)
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.Output()
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			t.Fatalf("reply print: %v\n%s", err, exit.Stderr)
		}
		t.Fatal(err)
	}
	return string(out)
}

func mustArgs(t *testing.T, got []string, err error, want ...string) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("argv = %#v, want %#v", got, want)
	}
}

func writesTool(name string) bool {
	switch name {
	case "send_email", "forward_email", "mark_email", "delete_email", "move_email",
		"create_event", "update_event", "delete_event", "update_contact":
		return true
	}
	return false
}

func requiredProps(t *testing.T, tool *mcp.Tool) []string {
	t.Helper()
	raw, err := json.Marshal(tool.InputSchema)
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Required []string `json:"required"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	return schema.Required
}

func assertNoCLI(t *testing.T, where, text string) {
	t.Helper()
	lower := strings.ToLower(text)
	for _, name := range []string{"himalaya", "calendula", "cardamum", "ortie"} {
		if strings.Contains(lower, name) {
			t.Errorf("%s mentions %s: %s", where, name, text)
		}
	}
	if strings.Contains(text, "--") {
		t.Errorf("%s contains a flag spelling: %s", where, text)
	}
}

func walkDescriptions(t *testing.T, tool string, v any) {
	t.Helper()
	switch x := v.(type) {
	case map[string]any:
		for key, child := range x {
			if key == "description" {
				if text, ok := child.(string); ok {
					assertNoCLI(t, tool, text)
				}
			}
			walkDescriptions(t, tool, child)
		}
	case []any:
		for _, child := range x {
			walkDescriptions(t, tool, child)
		}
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

func TestInstructionsNotesAndAccounts(t *testing.T) {
	got := Instructions("  Work mail means work.  ", []accounts.Account{
		{Name: "personal", Mail: &accounts.Domain{}},
		{Name: "work", Description: "Work mail and calendar", Mail: &accounts.Domain{}, Calendar: &accounts.Domain{}, Contacts: &accounts.Domain{}},
	})
	if !strings.HasPrefix(got, baseInstructions+"\n\nWork mail means work.\n\nAccounts:") {
		t.Fatalf("instructions:\n%s", got)
	}
	for _, line := range []string{
		"\n- personal (email)",
		"\n- work (email, calendars, contacts): Work mail and calendar",
	} {
		if !strings.Contains(got, line) {
			t.Fatalf("instructions missing %q:\n%s", line, got)
		}
	}
	if got := Instructions("", nil); !strings.HasPrefix(got, baseInstructions) || !strings.Contains(got, "call list_accounts first") {
		t.Fatalf("no account list: %s", got)
	}
}

func TestTrimMessage(t *testing.T) {
	msg := trimMessage(map[string]any{"text": "héllo wörld", "html": "<p>x</p>"}, false, 5)
	if msg["text"] != "héllo" || msg["truncated"] != true || msg["textLength"] != 11 {
		t.Fatalf("trim: %#v", msg)
	}
	if _, ok := msg["html"]; ok {
		t.Fatalf("html kept: %#v", msg)
	}
	msg = trimMessage(map[string]any{"text": nil, "html": "<p>a &amp; b</p>"}, false, 0)
	if msg["text"] != "a & b" || msg["textFromHtml"] != true {
		t.Fatalf("html fallback: %#v", msg)
	}
	links := htmlToText(`<a href="https://x.example/">https://x.example/</a> <a href="https://y.example/p">More</a> <a href="mailto:a@b">mail</a>`)
	if links != "https://x.example/ More (https://y.example/p) mail" {
		t.Fatalf("links = %q", links)
	}
	env := compactEnvelopes(map[string]any{"envelopes": []any{map[string]any{
		"id": "1", "subject": "s", "date": "d",
		"to":    []any{map[string]any{"name": nil, "email": "b@example.com"}},
		"flags": []any{map[string]any{"raw": "\\Seen", "iana": "seen"}, map[string]any{"raw": "Work", "iana": nil}},
	}}}, true)
	row := env["envelopes"].([]any)[0].(map[string]any)
	if fmt.Sprint(row["to"]) != "[b@example.com]" || fmt.Sprint(row["flags"]) != "[seen Work]" || row["from"] != nil {
		t.Fatalf("compact: %#v", row)
	}
}
