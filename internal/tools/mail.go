package tools

import (
	"context"
	"fmt"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/CarrySauce/mcpager/internal/cli"
)

// mailFlags are the flags mark_email accepts, as `flag add` and
// `flag remove` spell them.
var mailFlags = []any{"seen", "flagged", "answered", "important", "junk", "draft"}

// searchSorts are the `envelope search --sort` orders.
var searchSorts = []any{"newest-first", "oldest-first", "title", "sender"}

func registerMail(server *mcp.Server, runner *cli.Runner) {
	// list_email_folders runs `himalaya mailbox list`.
	add(server, &mcp.Tool{
		Name:        "list_email_folders",
		Description: "List the email folders of one account.",
		Annotations: readOnly(),
	}, func(ctx context.Context, in accountInput) (any, error) {
		args, err := withAccount(in.Account, "mailbox", "list")
		if err != nil {
			return nil, err
		}
		return run(ctx, runner, "himalaya", args)
	})

	// list_emails runs `himalaya envelope list`, with --page-size=10 when the
	// call names none. Each envelope is reshaped by compactEnvelopes.
	add(server, &mcp.Tool{
		Name:        "list_emails",
		Description: "List the most recent emails in a folder, returning id, date, subject, sender, and flags such as seen, without the body.",
		Annotations: readOnly(),
	}, func(ctx context.Context, in listEmailsInput) (any, error) {
		args, err := listEmailArgs(in)
		if err != nil {
			return nil, err
		}
		return runEnvelopes(ctx, runner, args, in.Recipient)
	})

	// read_email runs `himalaya message read`. The result keeps one body:
	// html is dropped unless includeHtml is set, an email with no text part
	// gets text converted from html, and the body is cut at maxChars.
	// When attachments is set, it also runs `himalaya attachment list` and
	// `himalaya attachment download --stdout` for each part. Those parts,
	// including base64 data, are added to the read result. No file is written.
	// The bytes stay in the result. A current MCP client does not fetch an
	// HTTP URL from a tool result: resource_link is metadata, and Claude,
	// Cursor, and the reference client do not GET it.
	add(server, &mcp.Tool{
		Name:        "read_email",
		Description: "Read one email and return its headers and text body, plus attachment filename and base64 data when attachments is set.",
		Annotations: readOnly(),
	}, func(ctx context.Context, in readEmailInput) (any, error) {
		return readEmail(ctx, runner, in)
	})

	// search_emails runs `himalaya envelope search`. query is one string
	// the CLI already parses, passed after -- so a leading dash stays in it.
	// sort is --sort. The page size defaults to 10 as in list_emails.
	add(server, &mcp.Tool{
		Name:        "search_emails",
		Description: "Search one folder for emails matching a query of words, senders, dates, and flags such as is:unread.",
		Annotations: readOnly(),
		InputSchema: searchEmailsSchema(),
	}, func(ctx context.Context, in searchEmailsInput) (any, error) {
		args, err := searchEmailArgs(in)
		if err != nil {
			return nil, err
		}
		return runEnvelopes(ctx, runner, args, in.Recipient)
	})

	// send_email runs `himalaya message compose --send`.
	// A chat attachment is filename, mime, and base64 data, or an http(s)
	// url the server downloads. Those bytes are written to a temp file and
	// passed as `--attach`, then the file is removed. A server path is refused.
	// replyTo switches that same send to `himalaya message reply --send`,
	// which is how the pinned CLI sets In-Reply-To and References from the
	// source email. replyToFolder is that command's --mailbox, replyAll its
	// --all. The subject flag stays the caller's when set.
	add(server, &mcp.Tool{
		Name:        "send_email",
		Description: "Send a plain-text email, or a reply when replyTo is set, attaching any given files.",
		Annotations: destructive(),
		InputSchema: sendEmailSchema(),
	}, func(ctx context.Context, in sendEmailInput) (any, error) {
		args, cleanup, err := sendEmailArgs(ctx, in)
		defer cleanup()
		if err != nil {
			return nil, err
		}
		return run(ctx, runner, "himalaya", args)
	})

	// forward_email runs `himalaya message forward --send`. The source's
	// attachments go along unless noAttachments (--no-attachments) is set.
	add(server, &mcp.Tool{
		Name:        "forward_email",
		Description: "Forward one email with its attachments to new recipients, with an optional note above it.",
		Annotations: destructive(),
		InputSchema: arraySchema[forwardEmailInput]("to"),
	}, func(ctx context.Context, in forwardEmailInput) (any, error) {
		args, err := forwardEmailArgs(in)
		if err != nil {
			return nil, err
		}
		return run(ctx, runner, "himalaya", args)
	})

	// mark_email runs `himalaya flag add` for add and `himalaya flag remove`
	// for remove, each with one --flag per name.
	add(server, &mcp.Tool{
		Name:        "mark_email",
		Description: "Mark emails read or unread, flagged or unflagged, by adding or removing flags.",
		Annotations: destructive(),
		InputSchema: markEmailSchema(),
	}, func(ctx context.Context, in markEmailInput) (any, error) {
		addArgs, removeArgs, err := markEmailArgs(in)
		if err != nil {
			return nil, err
		}
		out := map[string]any{}
		if addArgs != nil {
			res, err := run(ctx, runner, "himalaya", addArgs)
			if err != nil {
				return nil, err
			}
			out["added"] = res
		}
		if removeArgs != nil {
			res, err := run(ctx, runner, "himalaya", removeArgs)
			if err != nil {
				if addArgs != nil {
					return nil, fmt.Errorf("the flags in add were set, but removing failed: %w", err)
				}
				return nil, err
			}
			out["removed"] = res
		}
		return out, nil
	})

	// delete_email runs `himalaya message delete` with every id at once.
	add(server, &mcp.Tool{
		Name:        "delete_email",
		Description: "Move emails to the trash, or delete them for good when they are already there.",
		Annotations: destructive(),
		InputSchema: arraySchema[emailIDsInput]("messageIds"),
	}, func(ctx context.Context, in emailIDsInput) (any, error) {
		args, err := deleteEmailArgs(in)
		if err != nil {
			return nil, err
		}
		return run(ctx, runner, "himalaya", args)
	})

	// move_email runs `himalaya message move` with every id at once.
	// folder is --from; destination is --to.
	add(server, &mcp.Tool{
		Name:        "move_email",
		Description: "Move emails into another folder of the same account.",
		Annotations: destructive(),
		InputSchema: arraySchema[moveEmailInput]("messageIds"),
	}, func(ctx context.Context, in moveEmailInput) (any, error) {
		args, err := moveEmailArgs(in)
		if err != nil {
			return nil, err
		}
		return run(ctx, runner, "himalaya", args)
	})
}

type accountInput struct {
	Account string `json:"account" jsonschema:"Account name from list_accounts."`
}

type listEmailsInput struct {
	Account       string `json:"account" jsonschema:"Account name from list_accounts."`
	Folder        string `json:"folder,omitempty" jsonschema:"Folder name, or a role such as inbox, sent, drafts, or trash. Omit for Inbox."`
	Page          *int   `json:"page,omitempty" jsonschema:"Page number starting at 1. The first page is the most recent email."`
	PageSize      *int   `json:"pageSize,omitempty" jsonschema:"Maximum emails on the page. Default 10."`
	PageToken     string `json:"pageToken,omitempty" jsonschema:"The nextPage value from a previous list_emails result."`
	Recipient     bool   `json:"recipient,omitempty" jsonschema:"Show recipients instead of senders, as a sent folder wants."`
	HasAttachment *bool  `json:"hasAttachment,omitempty" jsonschema:"When true, report which emails have an attachment. This can be slow."`
}

type emailIDsInput struct {
	Account    string   `json:"account" jsonschema:"Account name from list_accounts."`
	Folder     string   `json:"folder,omitempty" jsonschema:"Folder the emails are in. Omit for Inbox."`
	MessageIDs []string `json:"messageIds" jsonschema:"Email ids from list_emails or search_emails, all from that folder."`
}

type readEmailInput struct {
	Account     string `json:"account" jsonschema:"Account name from list_accounts."`
	Folder      string `json:"folder,omitempty" jsonschema:"Folder the email is in. Omit for Inbox."`
	MessageID   string `json:"messageId" jsonschema:"Email id from list_emails or search_emails."`
	Attachments bool   `json:"attachments,omitempty" jsonschema:"When true, also return attachments with filename and base64 data."`
	MaxChars    *int   `json:"maxChars,omitempty" jsonschema:"Longest body returned, in characters. Default 20000. A longer body is cut and marked truncated. Zero returns the whole body."`
	IncludeHTML bool   `json:"includeHtml,omitempty" jsonschema:"When true, also return the HTML body. Usually not needed: text is returned, converted from HTML when the email has no text part."`
}

func (in readEmailInput) idsInput() emailIDsInput {
	return emailIDsInput{Account: in.Account, Folder: in.Folder, MessageIDs: []string{in.MessageID}}
}

type searchEmailsInput struct {
	Account   string `json:"account" jsonschema:"Account name from list_accounts."`
	Folder    string `json:"folder,omitempty" jsonschema:"Folder to search. Omit for Inbox."`
	Query     string `json:"query" jsonschema:"Words, \"phrases\", and field terms, combined with or, not, - and parentheses. Fields: from:, to:, cc:, with: (any address field) take a name, address, or @domain; subject:, body:; is:unread, is:read, is:flagged, is:answered; has:attachment; date: takes a day 2026-11-14, a month 2026-11, today, yesterday, an age back from now such as 2h, 3d, 2w, 1mo, or a range a..b with either side open, such as date:7d.. for the last week. Example: from:@acme.com is:unread date:3d.."`
	Sort      string `json:"sort,omitempty" jsonschema:"Order of the results. Omit for the server's own order."`
	Recipient bool   `json:"recipient,omitempty" jsonschema:"Show recipients instead of senders."`
	Page      *int   `json:"page,omitempty" jsonschema:"Page number starting at 1."`
	PageSize  *int   `json:"pageSize,omitempty" jsonschema:"Maximum emails on the page. Default 10."`
	PageToken string `json:"pageToken,omitempty" jsonschema:"The nextPage value from a previous search_emails result."`
}

type moveEmailInput struct {
	Account     string   `json:"account" jsonschema:"Account name from list_accounts."`
	Folder      string   `json:"folder,omitempty" jsonschema:"Folder the emails are in. Omit for Inbox."`
	Destination string   `json:"destination" jsonschema:"Folder to move the emails into."`
	MessageIDs  []string `json:"messageIds" jsonschema:"Email ids from list_emails or search_emails, all from that folder."`
}

type markEmailInput struct {
	Account    string   `json:"account" jsonschema:"Account name from list_accounts."`
	Folder     string   `json:"folder,omitempty" jsonschema:"Folder the emails are in. Omit for Inbox."`
	MessageIDs []string `json:"messageIds" jsonschema:"Email ids from list_emails or search_emails, all from that folder."`
	Add        []string `json:"add,omitempty" jsonschema:"Flags to set. seen marks read, flagged stars."`
	Remove     []string `json:"remove,omitempty" jsonschema:"Flags to clear. Removing seen marks unread."`
}

type sendEmailInput struct {
	Account       string           `json:"account" jsonschema:"Account name from list_accounts."`
	From          string           `json:"from,omitempty" jsonschema:"Sender address. Omit for the account address."`
	To            []string         `json:"to,omitempty" jsonschema:"Recipient addresses. Required for a new email. For a reply, omit to answer the sender; any address given replaces the sender, so include the sender to keep them."`
	Cc            []string         `json:"cc,omitempty" jsonschema:"Carbon-copy addresses."`
	Bcc           []string         `json:"bcc,omitempty" jsonschema:"Blind carbon-copy addresses."`
	Subject       string           `json:"subject,omitempty" jsonschema:"Subject line, sent as given. Required for a new email. For a reply, omit for Re: and the original subject."`
	Body          string           `json:"body" jsonschema:"Plain-text body."`
	ReplyTo       string           `json:"replyTo,omitempty" jsonschema:"Id of the email this answers, from list_emails, search_emails, or read_email. The reply is threaded under it and quotes it. Omit to send a new email."`
	ReplyToFolder string           `json:"replyToFolder,omitempty" jsonschema:"Folder the replyTo email is in. Omit for Inbox. Ids are per folder, so set this for any other folder."`
	ReplyAll      bool             `json:"replyAll,omitempty" jsonschema:"With replyTo, also copy the original's other recipients."`
	Attachments   []sendAttachment `json:"attachments,omitempty" jsonschema:"Each file is an object with filename, mime, and base64 data, the same fields read_email returns, or an http or https url to download."`
	Save          string           `json:"save,omitempty" jsonschema:"Folder that receives the sent copy."`
	NoSave        bool             `json:"noSave,omitempty" jsonschema:"Keep no copy of the sent email."`
}

type forwardEmailInput struct {
	Account       string   `json:"account" jsonschema:"Account name from list_accounts."`
	Folder        string   `json:"folder,omitempty" jsonschema:"Folder the email is in. Omit for Inbox."`
	MessageID     string   `json:"messageId" jsonschema:"Id of the email to forward."`
	To            []string `json:"to" jsonschema:"Recipient addresses."`
	Cc            []string `json:"cc,omitempty" jsonschema:"Carbon-copy addresses."`
	Bcc           []string `json:"bcc,omitempty" jsonschema:"Blind carbon-copy addresses."`
	Subject       string   `json:"subject,omitempty" jsonschema:"Subject line. Omit for Fwd: and the original subject."`
	Body          string   `json:"body,omitempty" jsonschema:"Plain-text note above the forwarded email."`
	NoAttachments bool     `json:"noAttachments,omitempty" jsonschema:"Leave the original's attachments off."`
	Save          string   `json:"save,omitempty" jsonschema:"Folder that receives the sent copy."`
	NoSave        bool     `json:"noSave,omitempty" jsonschema:"Keep no copy of the sent email."`
}

// runEnvelopes runs a listing and returns compact envelopes.
func runEnvelopes(ctx context.Context, runner *cli.Runner, args []string, recipient bool) (any, error) {
	res, err := run(ctx, runner, "himalaya", args)
	if err != nil {
		return nil, err
	}
	obj, ok := res.(map[string]any)
	if !ok {
		return res, nil
	}
	return compactEnvelopes(obj, recipient), nil
}

func listEmailArgs(in listEmailsInput) ([]string, error) {
	args, err := withAccount(in.Account, "envelope", "list")
	if err != nil {
		return nil, err
	}
	args, err = appendFolder(args, "mailbox", in.Folder)
	if err != nil {
		return nil, err
	}
	args, err = appendPage(args, in.Page, emailPageSize(in.PageSize), in.PageToken)
	if err != nil {
		return nil, err
	}
	if in.Recipient {
		args = append(args, "--recipient")
	}
	if in.HasAttachment != nil && *in.HasAttachment {
		args = append(args, "--has-attachment")
	}
	return args, nil
}

func emailPageSize(size *int) *int {
	if size != nil {
		return size
	}
	n := defaultEmailPage
	return &n
}

func readEmail(ctx context.Context, runner *cli.Runner, in readEmailInput) (any, error) {
	args, err := readEmailArgs(in)
	if err != nil {
		return nil, err
	}
	obj, err := run(ctx, runner, "himalaya", args)
	if err != nil {
		return nil, err
	}
	message, ok := obj.(map[string]any)
	if !ok || message == nil {
		return nil, fmt.Errorf("read_email returned no message")
	}
	maxChars := defaultMaxChars
	if in.MaxChars != nil {
		maxChars = *in.MaxChars
	}
	message = trimMessage(message, in.IncludeHTML, maxChars)
	if !in.Attachments {
		return message, nil
	}
	files, err := readAttachments(ctx, runner, in)
	if err != nil {
		return nil, err
	}
	message["attachments"] = files
	return message, nil
}

func readAttachments(ctx context.Context, runner *cli.Runner, in readEmailInput) ([]any, error) {
	args, err := attachmentListArgs(in)
	if err != nil {
		return nil, err
	}
	listed, err := run(ctx, runner, "himalaya", args)
	if err != nil {
		return nil, err
	}
	obj, ok := listed.(map[string]any)
	if !ok || obj == nil {
		return nil, fmt.Errorf("attachment list returned no object")
	}
	rows, _ := obj["attachments"].([]any)
	files := make([]any, 0, len(rows))
	for _, row := range rows {
		item, ok := row.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("attachment list entry is not an object")
		}
		id, _ := item["id"].(string)
		if id == "" {
			return nil, fmt.Errorf("attachment list entry has no id")
		}
		downloadArgs, err := attachmentDownloadArgs(in, id)
		if err != nil {
			return nil, err
		}
		part, err := run(ctx, runner, "himalaya", downloadArgs)
		if err != nil {
			return nil, err
		}
		files = append(files, part)
	}
	return files, nil
}

func readEmailArgs(in readEmailInput) ([]string, error) {
	return emailIDArgs(in.idsInput(), "message", "read")
}

func attachmentListArgs(in readEmailInput) ([]string, error) {
	return emailIDArgs(in.idsInput(), "attachment", "list")
}

func attachmentDownloadArgs(in readEmailInput, partID string) ([]string, error) {
	if err := oneLine("attachment", partID); err != nil {
		return nil, err
	}
	if partID == "" {
		return nil, fmt.Errorf("attachment id is required")
	}
	args, err := emailIDArgs(in.idsInput(), "attachment", "download", "--stdout")
	if err != nil {
		return nil, err
	}
	return append(args, partID), nil
}

func deleteEmailArgs(in emailIDsInput) ([]string, error) {
	return emailIDArgs(in, "message", "delete")
}

// emailIDArgs is cmd, the folder as --mailbox, then -- and the ids.
func emailIDArgs(in emailIDsInput, cmd ...string) ([]string, error) {
	args, err := withAccount(in.Account, cmd...)
	if err != nil {
		return nil, err
	}
	args, err = appendFolder(args, "mailbox", in.Folder)
	if err != nil {
		return nil, err
	}
	return appendPositionals(args, in.MessageIDs, "messageIds")
}

func searchEmailArgs(in searchEmailsInput) ([]string, error) {
	args, err := withAccount(in.Account, "envelope", "search")
	if err != nil {
		return nil, err
	}
	args, err = appendFolder(args, "mailbox", in.Folder)
	if err != nil {
		return nil, err
	}
	args, err = appendPage(args, in.Page, emailPageSize(in.PageSize), in.PageToken)
	if err != nil {
		return nil, err
	}
	if in.Sort != "" {
		if !enumHas(searchSorts, in.Sort) {
			return nil, fmt.Errorf("sort must be one of newest-first, oldest-first, title, or sender")
		}
		args = append(args, "--sort="+in.Sort)
	}
	if in.Recipient {
		args = append(args, "--recipient")
	}
	return appendPositional(args, in.Query, "query")
}

func moveEmailArgs(in moveEmailInput) ([]string, error) {
	if in.Destination == "" {
		return nil, fmt.Errorf("destination is required")
	}
	args, err := withAccount(in.Account, "message", "move")
	if err != nil {
		return nil, err
	}
	args, err = appendFolder(args, "from", in.Folder)
	if err != nil {
		return nil, err
	}
	args, err = appendLine(args, "to", in.Destination)
	if err != nil {
		return nil, err
	}
	return appendPositionals(args, in.MessageIDs, "messageIds")
}

// markEmailArgs returns the flag add argv and the flag remove argv. Either
// is nil when that list is empty.
func markEmailArgs(in markEmailInput) ([]string, []string, error) {
	if len(in.Add) == 0 && len(in.Remove) == 0 {
		return nil, nil, fmt.Errorf("set add or remove")
	}
	build := func(verb string, flags []string) ([]string, error) {
		if len(flags) == 0 {
			return nil, nil
		}
		args, err := withAccount(in.Account, "flag", verb)
		if err != nil {
			return nil, err
		}
		args, err = appendFolder(args, "mailbox", in.Folder)
		if err != nil {
			return nil, err
		}
		for _, flag := range flags {
			if !enumHas(mailFlags, flag) {
				return nil, fmt.Errorf("flag %q is not one of seen, flagged, answered, important, junk, or draft", flag)
			}
			args = append(args, "--flag="+flag)
		}
		return appendPositionals(args, in.MessageIDs, "messageIds")
	}
	addArgs, err := build("add", in.Add)
	if err != nil {
		return nil, nil, err
	}
	removeArgs, err := build("remove", in.Remove)
	if err != nil {
		return nil, nil, err
	}
	return addArgs, removeArgs, nil
}

func sendEmailArgs(ctx context.Context, in sendEmailInput) ([]string, func(), error) {
	noop := func() {}
	if len(in.To) == 0 && in.ReplyTo == "" {
		return nil, noop, fmt.Errorf("to requires at least one address")
	}
	if in.Save != "" && in.NoSave {
		return nil, noop, fmt.Errorf("set save or noSave, not both")
	}
	if in.ReplyTo == "" && (in.ReplyToFolder != "" || in.ReplyAll) {
		return nil, noop, fmt.Errorf("replyToFolder and replyAll need replyTo")
	}
	command := []string{"message", "compose", "--send"}
	if in.ReplyTo != "" {
		command = []string{"message", "reply", "--send"}
	}
	args, err := withAccount(in.Account, command...)
	if err != nil {
		return nil, noop, err
	}
	if in.ReplyTo != "" {
		args, err = appendFolder(args, "mailbox", in.ReplyToFolder)
		if err != nil {
			return nil, noop, err
		}
		if in.ReplyAll {
			args = append(args, "--all")
		}
	}
	args, err = appendHeaders(args, in.From, in.To, in.Cc, in.Bcc, in.Subject)
	if err != nil {
		return nil, noop, err
	}
	args, err = appendEq(args, "body", in.Body)
	if err != nil {
		return nil, noop, err
	}
	paths, cleanup, err := materializeAttachments(ctx, in.Attachments)
	if err != nil {
		return nil, noop, err
	}
	fail := func(err error) ([]string, func(), error) {
		cleanup()
		return nil, noop, err
	}
	args, err = appendLines(args, "attach", paths)
	if err != nil {
		return fail(err)
	}
	args, err = appendSave(args, in.Save, in.NoSave)
	if err != nil {
		return fail(err)
	}
	if in.ReplyTo != "" {
		args, err = appendPositional(args, in.ReplyTo, "replyTo")
		if err != nil {
			return fail(err)
		}
	}
	return args, cleanup, nil
}

func forwardEmailArgs(in forwardEmailInput) ([]string, error) {
	if len(in.To) == 0 {
		return nil, fmt.Errorf("to requires at least one address")
	}
	if in.Save != "" && in.NoSave {
		return nil, fmt.Errorf("set save or noSave, not both")
	}
	args, err := withAccount(in.Account, "message", "forward", "--send")
	if err != nil {
		return nil, err
	}
	args, err = appendFolder(args, "mailbox", in.Folder)
	if err != nil {
		return nil, err
	}
	args, err = appendHeaders(args, "", in.To, in.Cc, in.Bcc, in.Subject)
	if err != nil {
		return nil, err
	}
	// The body is always passed, even empty, so the CLI never asks for one
	// on stdin. A send runs as its own process with no stdin; inside a
	// session the CLI would refuse with stdin-taken.
	args, err = appendEq(args, "body", in.Body)
	if err != nil {
		return nil, err
	}
	if in.NoAttachments {
		args = append(args, "--no-attachments")
	}
	args, err = appendSave(args, in.Save, in.NoSave)
	if err != nil {
		return nil, err
	}
	return appendPositional(args, in.MessageID, "messageId")
}

func appendHeaders(args []string, from string, to, cc, bcc []string, subject string) ([]string, error) {
	var err error
	if from != "" {
		if args, err = appendLine(args, "from", from); err != nil {
			return nil, err
		}
	}
	for _, field := range []struct {
		flag string
		list []string
	}{{"to", to}, {"cc", cc}, {"bcc", bcc}} {
		if args, err = appendLines(args, field.flag, field.list); err != nil {
			return nil, err
		}
	}
	if subject != "" {
		if args, err = appendLine(args, "subject", subject); err != nil {
			return nil, err
		}
	}
	return args, nil
}

func appendSave(args []string, save string, noSave bool) ([]string, error) {
	if save != "" {
		return appendLine(args, "save", save)
	}
	if noSave {
		return append(args, "--no-save"), nil
	}
	return args, nil
}

func searchEmailsSchema() *jsonschema.Schema {
	schema := inferSchema[searchEmailsInput]()
	setEnum(schema, "sort", searchSorts)
	return schema
}

func markEmailSchema() *jsonschema.Schema {
	schema := arraySchema[markEmailInput]("messageIds")
	setItemEnum(schema, "add", mailFlags)
	setItemEnum(schema, "remove", mailFlags)
	return schema
}
