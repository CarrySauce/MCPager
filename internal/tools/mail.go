package tools

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/CarrySauce/mcpager/internal/cli"
)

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

	// list_emails runs `himalaya envelope list`.
	add(server, &mcp.Tool{
		Name:        "list_emails",
		Description: "List emails in a folder, returning from, subject, date, and id, without the body.",
		Annotations: readOnly(),
	}, func(ctx context.Context, in listEmailsInput) (any, error) {
		args, err := listEmailArgs(in)
		if err != nil {
			return nil, err
		}
		return run(ctx, runner, "himalaya", args)
	})

	// read_email runs `himalaya message read`.
	// When attachments is set, it also runs `himalaya attachment list` and
	// `himalaya attachment download --stdout` for each part. Those parts,
	// including base64 data, are added to the read result. No file is written.
	// The bytes stay in the result. A current MCP client does not fetch an
	// HTTP URL from a tool result: resource_link is metadata, and Claude,
	// Cursor, and the reference client do not GET it.
	add(server, &mcp.Tool{
		Name:        "read_email",
		Description: "Read one email and return its body, plus attachment filename and base64 data when attachments is set.",
		Annotations: readOnly(),
	}, func(ctx context.Context, in readEmailInput) (any, error) {
		return readEmail(ctx, runner, in)
	})

	// search_emails runs `himalaya envelope search`. query is one string
	// the CLI already parses, passed after -- so a leading dash stays in it.
	add(server, &mcp.Tool{
		Name:        "search_emails",
		Description: "Search emails with one query string the mail command already accepts.",
		Annotations: readOnly(),
	}, func(ctx context.Context, in searchEmailsInput) (any, error) {
		args, err := searchEmailArgs(in)
		if err != nil {
			return nil, err
		}
		return run(ctx, runner, "himalaya", args)
	})

	// send_email runs `himalaya message compose --send`.
	// A chat attachment is filename, mime, and base64 data, or an http(s)
	// url the server downloads. Those bytes are written to a temp file and
	// passed as `--attach`, then the file is removed. A server path is refused.
	// replyTo switches that same send to `himalaya message reply --send`,
	// which is how the pinned CLI sets In-Reply-To and References from the
	// source email. The subject flag stays the caller's.
	add(server, &mcp.Tool{
		Name:        "send_email",
		Description: "Send a plain-text email, threading it under replyTo when that id is set, and attaching any given files.",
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

	// delete_email runs `himalaya message delete`.
	add(server, &mcp.Tool{
		Name:        "delete_email",
		Description: "Delete one email by the id from list_emails.",
		Annotations: destructive(),
	}, func(ctx context.Context, in emailIDInput) (any, error) {
		args, err := deleteEmailArgs(in)
		if err != nil {
			return nil, err
		}
		return run(ctx, runner, "himalaya", args)
	})

	// move_email runs `himalaya message move`. folder is --from; destination is --to.
	add(server, &mcp.Tool{
		Name:        "move_email",
		Description: "Move one email into another folder.",
		Annotations: destructive(),
	}, func(ctx context.Context, in moveEmailInput) (any, error) {
		args, err := moveEmailArgs(in)
		if err != nil {
			return nil, err
		}
		return run(ctx, runner, "himalaya", args)
	})
}

type accountInput struct {
	Account string `json:"account,omitempty" jsonschema:"Account name. Omit for the default."`
}

type listEmailsInput struct {
	Account       string `json:"account,omitempty" jsonschema:"Account name. Omit for the default."`
	Folder        string `json:"folder,omitempty" jsonschema:"Folder name. Omit for Inbox."`
	Page          *int   `json:"page,omitempty" jsonschema:"Page number starting at 1. The first page is the most recent email."`
	PageSize      *int   `json:"pageSize,omitempty" jsonschema:"Maximum emails on the page."`
	PageToken     string `json:"pageToken,omitempty" jsonschema:"The nextPage value from a previous list_emails result."`
	Recipient     bool   `json:"recipient,omitempty" jsonschema:"Show recipients instead of senders."`
	HasAttachment *bool  `json:"hasAttachment,omitempty" jsonschema:"When true, report which emails have an attachment."`
}

// emailIDInput identifies one email. delete_email uses this, not readEmailInput,
// so its schema does not advertise attachments.
type emailIDInput struct {
	Account   string `json:"account,omitempty" jsonschema:"Account name. Omit for the default."`
	Folder    string `json:"folder,omitempty" jsonschema:"Folder name. Omit for Inbox."`
	MessageID string `json:"messageId" jsonschema:"Email id returned by list_emails."`
}

type readEmailInput struct {
	Account     string `json:"account,omitempty" jsonschema:"Account name. Omit for the default."`
	Folder      string `json:"folder,omitempty" jsonschema:"Folder name. Omit for Inbox."`
	MessageID   string `json:"messageId" jsonschema:"Email id returned by list_emails."`
	Attachments bool   `json:"attachments,omitempty" jsonschema:"When true, also return attachments with filename and base64 data."`
}

func (in readEmailInput) idInput() emailIDInput {
	return emailIDInput{Account: in.Account, Folder: in.Folder, MessageID: in.MessageID}
}

type searchEmailsInput struct {
	Account   string `json:"account,omitempty" jsonschema:"Account name. Omit for the default."`
	Folder    string `json:"folder,omitempty" jsonschema:"Folder name. Omit for Inbox."`
	Query     string `json:"query" jsonschema:"One query string the mail command already accepts: words and phrases, plus from, to, subject, body, and date terms such as from:ada or date:2026-11, combined with and, or, and not."`
	Page      *int   `json:"page,omitempty" jsonschema:"Page number starting at 1."`
	PageSize  *int   `json:"pageSize,omitempty" jsonschema:"Maximum emails on the page."`
	PageToken string `json:"pageToken,omitempty" jsonschema:"The nextPage value from a previous search_emails result."`
}

type moveEmailInput struct {
	Account     string `json:"account,omitempty" jsonschema:"Account name. Omit for the default."`
	Folder      string `json:"folder,omitempty" jsonschema:"Folder the email is in. Omit for Inbox."`
	Destination string `json:"destination" jsonschema:"Folder to move the email into."`
	MessageID   string `json:"messageId" jsonschema:"Email id returned by list_emails."`
}

type sendEmailInput struct {
	Account     string           `json:"account,omitempty" jsonschema:"Account name. Omit for the default."`
	From        string           `json:"from,omitempty" jsonschema:"Sender address. Omit for the account address."`
	To          []string         `json:"to" jsonschema:"Recipient addresses."`
	Cc          []string         `json:"cc,omitempty" jsonschema:"Carbon-copy addresses."`
	Bcc         []string         `json:"bcc,omitempty" jsonschema:"Blind carbon-copy addresses."`
	Subject     string           `json:"subject,omitempty" jsonschema:"Subject line, sent as given."`
	Body        string           `json:"body" jsonschema:"Plain-text body."`
	ReplyTo     string           `json:"replyTo,omitempty" jsonschema:"The id field returned by read_email for an Inbox email. When set, the sent email includes In-Reply-To and References for that email. Omit to send a new email."`
	Attachments []sendAttachment `json:"attachments,omitempty" jsonschema:"Each file is an object with filename, mime, and base64 data, the same fields read_email returns, or an http or https url to download."`
	Save        string           `json:"save,omitempty" jsonschema:"Folder that receives the sent copy."`
	NoSave      bool             `json:"noSave,omitempty" jsonschema:"Keep no copy of the sent email."`
}

func listEmailArgs(in listEmailsInput) ([]string, error) {
	args, err := withAccount(in.Account, "envelope", "list")
	if err != nil {
		return nil, err
	}
	if in.Folder != "" {
		args, err = appendLine(args, "mailbox", in.Folder)
		if err != nil {
			return nil, err
		}
	}
	args, err = appendPage(args, in.Page, in.PageSize, in.PageToken)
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

func readEmail(ctx context.Context, runner *cli.Runner, in readEmailInput) (any, error) {
	args, err := readEmailArgs(in)
	if err != nil {
		return nil, err
	}
	obj, err := run(ctx, runner, "himalaya", args)
	if err != nil || !in.Attachments {
		return obj, err
	}
	message, ok := obj.(map[string]any)
	if !ok || message == nil {
		return nil, fmt.Errorf("read_email returned no message")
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
	return emailIDArgs(in.idInput(), "read")
}

func attachmentListArgs(in readEmailInput) ([]string, error) {
	args, err := withAccount(in.Account, "attachment", "list")
	if err != nil {
		return nil, err
	}
	if in.Folder != "" {
		args, err = appendLine(args, "mailbox", in.Folder)
		if err != nil {
			return nil, err
		}
	}
	return appendPositional(args, in.MessageID, "messageId")
}

func attachmentDownloadArgs(in readEmailInput, partID string) ([]string, error) {
	if err := oneLine("attachment", partID); err != nil {
		return nil, err
	}
	if partID == "" {
		return nil, fmt.Errorf("attachment id is required")
	}
	args, err := withAccount(in.Account, "attachment", "download", "--stdout")
	if err != nil {
		return nil, err
	}
	if in.Folder != "" {
		args, err = appendLine(args, "mailbox", in.Folder)
		if err != nil {
			return nil, err
		}
	}
	args, err = appendPositional(args, in.MessageID, "messageId")
	if err != nil {
		return nil, err
	}
	return append(args, partID), nil
}

func deleteEmailArgs(in emailIDInput) ([]string, error) {
	return emailIDArgs(in, "delete")
}

func emailIDArgs(in emailIDInput, command string) ([]string, error) {
	args, err := withAccount(in.Account, "message", command)
	if err != nil {
		return nil, err
	}
	if in.Folder != "" {
		args, err = appendLine(args, "mailbox", in.Folder)
		if err != nil {
			return nil, err
		}
	}
	return appendPositional(args, in.MessageID, "messageId")
}

func searchEmailArgs(in searchEmailsInput) ([]string, error) {
	args, err := withAccount(in.Account, "envelope", "search")
	if err != nil {
		return nil, err
	}
	if in.Folder != "" {
		args, err = appendLine(args, "mailbox", in.Folder)
		if err != nil {
			return nil, err
		}
	}
	args, err = appendPage(args, in.Page, in.PageSize, in.PageToken)
	if err != nil {
		return nil, err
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
	if in.Folder != "" {
		args, err = appendLine(args, "from", in.Folder)
		if err != nil {
			return nil, err
		}
	}
	args, err = appendLine(args, "to", in.Destination)
	if err != nil {
		return nil, err
	}
	return appendPositional(args, in.MessageID, "messageId")
}

func sendEmailArgs(ctx context.Context, in sendEmailInput) ([]string, func(), error) {
	noop := func() {}
	if len(in.To) == 0 {
		return nil, noop, fmt.Errorf("to requires at least one address")
	}
	if in.Save != "" && in.NoSave {
		return nil, noop, fmt.Errorf("set save or noSave, not both")
	}
	command := []string{"message", "compose", "--send"}
	if in.ReplyTo != "" {
		command = []string{"message", "reply", "--send"}
	}
	args, err := withAccount(in.Account, command...)
	if err != nil {
		return nil, noop, err
	}
	if in.From != "" {
		args, err = appendLine(args, "from", in.From)
		if err != nil {
			return nil, noop, err
		}
	}
	args, err = appendLines(args, "to", in.To)
	if err != nil {
		return nil, noop, err
	}
	args, err = appendLines(args, "cc", in.Cc)
	if err != nil {
		return nil, noop, err
	}
	args, err = appendLines(args, "bcc", in.Bcc)
	if err != nil {
		return nil, noop, err
	}
	if in.Subject != "" {
		args, err = appendLine(args, "subject", in.Subject)
		if err != nil {
			return nil, noop, err
		}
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
	if in.Save != "" {
		args, err = appendLine(args, "save", in.Save)
		if err != nil {
			return fail(err)
		}
	}
	if in.NoSave {
		args = append(args, "--no-save")
	}
	if in.ReplyTo != "" {
		args, err = appendPositional(args, in.ReplyTo, "replyTo")
		if err != nil {
			return fail(err)
		}
	}
	return args, cleanup, nil
}
