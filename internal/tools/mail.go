package tools

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/CarrySauce/mcpager/internal/cli"
)

func registerMail(server *mcp.Server, runner *cli.Runner) {
	// list_mailboxes runs `himalaya mailbox list`.
	add(server, &mcp.Tool{
		Name:        "list_mailboxes",
		Description: "List the mailboxes of one account.",
		Annotations: readOnly(),
	}, func(ctx context.Context, in accountInput) (any, error) {
		args, err := withAccount(in.Account, "mailbox", "list")
		if err != nil {
			return nil, err
		}
		return run(ctx, runner, "himalaya", args)
	})

	// list_messages runs `himalaya envelope list`.
	add(server, &mcp.Tool{
		Name:        "list_messages",
		Description: "List messages in a mailbox, most recent first.",
		Annotations: readOnly(),
	}, func(ctx context.Context, in listMessagesInput) (any, error) {
		args, err := listMessageArgs(in)
		if err != nil {
			return nil, err
		}
		return run(ctx, runner, "himalaya", args)
	})

	// read_message runs `himalaya message read`.
	add(server, &mcp.Tool{
		Name:        "read_message",
		Description: "Read one message.",
		Annotations: readOnly(),
	}, func(ctx context.Context, in readMessageInput) (any, error) {
		args, err := readMessageArgs(in)
		if err != nil {
			return nil, err
		}
		return run(ctx, runner, "himalaya", args)
	})

	// search_messages runs `himalaya envelope search`. query is one string
	// the CLI already parses, passed after -- so a leading dash stays in it.
	add(server, &mcp.Tool{
		Name:        "search_messages",
		Description: "Search the messages of one account.",
		Annotations: readOnly(),
	}, func(ctx context.Context, in searchMessagesInput) (any, error) {
		args, err := searchMessageArgs(in)
		if err != nil {
			return nil, err
		}
		return run(ctx, runner, "himalaya", args)
	})

	// send_message runs `himalaya message compose --send`.
	add(server, &mcp.Tool{
		Name:        "send_message",
		Description: "Send a plain-text message.",
		Annotations: destructive(),
	}, func(ctx context.Context, in sendMessageInput) (any, error) {
		args, err := sendMessageArgs(in)
		if err != nil {
			return nil, err
		}
		return run(ctx, runner, "himalaya", args)
	})

	// delete_message runs `himalaya message delete`.
	add(server, &mcp.Tool{
		Name:        "delete_message",
		Description: "Delete one message.",
		Annotations: destructive(),
	}, func(ctx context.Context, in readMessageInput) (any, error) {
		args, err := deleteMessageArgs(in)
		if err != nil {
			return nil, err
		}
		return run(ctx, runner, "himalaya", args)
	})

	// move_message runs `himalaya message move`. mailbox is --from; destination is --to.
	add(server, &mcp.Tool{
		Name:        "move_message",
		Description: "Move one message to another mailbox.",
		Annotations: destructive(),
	}, func(ctx context.Context, in moveMessageInput) (any, error) {
		args, err := moveMessageArgs(in)
		if err != nil {
			return nil, err
		}
		return run(ctx, runner, "himalaya", args)
	})
}

type accountInput struct {
	Account string `json:"account,omitempty" jsonschema:"Account name. Omit for the default."`
}

type listMessagesInput struct {
	Account       string `json:"account,omitempty" jsonschema:"Account name. Omit for the default."`
	Mailbox       string `json:"mailbox,omitempty" jsonschema:"Mailbox name or id. Omit for the inbox."`
	Page          *int   `json:"page,omitempty" jsonschema:"Page number starting at 1. The first page is the most recent mail."`
	PageSize      *int   `json:"pageSize,omitempty" jsonschema:"Maximum messages on the page."`
	PageToken     string `json:"pageToken,omitempty" jsonschema:"The nextPage value from a previous list_messages result."`
	Recipient     bool   `json:"recipient,omitempty" jsonschema:"Show recipients instead of senders."`
	HasAttachment *bool  `json:"hasAttachment,omitempty" jsonschema:"When true, report which messages have an attachment."`
}

type readMessageInput struct {
	Account   string `json:"account,omitempty" jsonschema:"Account name. Omit for the default."`
	Mailbox   string `json:"mailbox,omitempty" jsonschema:"Mailbox name or id. Omit for the inbox."`
	MessageID string `json:"messageId" jsonschema:"Envelope id from list_messages."`
}

type searchMessagesInput struct {
	Account   string `json:"account,omitempty" jsonschema:"Account name. Omit for the default."`
	Mailbox   string `json:"mailbox,omitempty" jsonschema:"Mailbox name or id. Omit for the inbox."`
	Query     string `json:"query" jsonschema:"Words and phrases, plus from, to, subject, body, and date terms such as from:ada or date:2026-11, combined with and, or, and not."`
	Page      *int   `json:"page,omitempty" jsonschema:"Page number starting at 1."`
	PageSize  *int   `json:"pageSize,omitempty" jsonschema:"Maximum messages on the page."`
	PageToken string `json:"pageToken,omitempty" jsonschema:"The nextPage value from a previous search_messages result."`
}

type moveMessageInput struct {
	Account     string `json:"account,omitempty" jsonschema:"Account name. Omit for the default."`
	Mailbox     string `json:"mailbox,omitempty" jsonschema:"Mailbox the message is in. Omit for the inbox."`
	Destination string `json:"destination" jsonschema:"Mailbox to move the message into."`
	MessageID   string `json:"messageId" jsonschema:"Envelope id from list_messages."`
}

type sendMessageInput struct {
	Account string   `json:"account,omitempty" jsonschema:"Account name. Omit for the default."`
	From    string   `json:"from,omitempty" jsonschema:"Sender address. Omit for the account address."`
	To      []string `json:"to" jsonschema:"Recipient addresses."`
	Cc      []string `json:"cc,omitempty" jsonschema:"Carbon-copy addresses."`
	Bcc     []string `json:"bcc,omitempty" jsonschema:"Blind carbon-copy addresses."`
	Subject string   `json:"subject,omitempty" jsonschema:"Subject line."`
	Body    string   `json:"body" jsonschema:"Plain-text body."`
	Save    string   `json:"save,omitempty" jsonschema:"Mailbox that receives the sent copy."`
	NoSave  bool     `json:"noSave,omitempty" jsonschema:"Keep no copy of the sent message."`
}

func listMessageArgs(in listMessagesInput) ([]string, error) {
	args, err := withAccount(in.Account, "envelope", "list")
	if err != nil {
		return nil, err
	}
	if in.Mailbox != "" {
		args, err = appendLine(args, "mailbox", in.Mailbox)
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

func readMessageArgs(in readMessageInput) ([]string, error) {
	return messageIDArgs(in, "read")
}

func deleteMessageArgs(in readMessageInput) ([]string, error) {
	return messageIDArgs(in, "delete")
}

func messageIDArgs(in readMessageInput, command string) ([]string, error) {
	args, err := withAccount(in.Account, "message", command)
	if err != nil {
		return nil, err
	}
	if in.Mailbox != "" {
		args, err = appendLine(args, "mailbox", in.Mailbox)
		if err != nil {
			return nil, err
		}
	}
	return appendPositional(args, in.MessageID, "messageId")
}

func searchMessageArgs(in searchMessagesInput) ([]string, error) {
	args, err := withAccount(in.Account, "envelope", "search")
	if err != nil {
		return nil, err
	}
	if in.Mailbox != "" {
		args, err = appendLine(args, "mailbox", in.Mailbox)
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

func moveMessageArgs(in moveMessageInput) ([]string, error) {
	if in.Destination == "" {
		return nil, fmt.Errorf("destination is required")
	}
	args, err := withAccount(in.Account, "message", "move")
	if err != nil {
		return nil, err
	}
	if in.Mailbox != "" {
		args, err = appendLine(args, "from", in.Mailbox)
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

func sendMessageArgs(in sendMessageInput) ([]string, error) {
	if len(in.To) == 0 {
		return nil, fmt.Errorf("to requires at least one address")
	}
	if in.Save != "" && in.NoSave {
		return nil, fmt.Errorf("set save or noSave, not both")
	}
	args, err := withAccount(in.Account, "message", "compose", "--send")
	if err != nil {
		return nil, err
	}
	if in.From != "" {
		args, err = appendLine(args, "from", in.From)
		if err != nil {
			return nil, err
		}
	}
	args, err = appendLines(args, "to", in.To)
	if err != nil {
		return nil, err
	}
	args, err = appendLines(args, "cc", in.Cc)
	if err != nil {
		return nil, err
	}
	args, err = appendLines(args, "bcc", in.Bcc)
	if err != nil {
		return nil, err
	}
	if in.Subject != "" {
		args, err = appendLine(args, "subject", in.Subject)
		if err != nil {
			return nil, err
		}
	}
	args, err = appendEq(args, "body", in.Body)
	if err != nil {
		return nil, err
	}
	if in.Save != "" {
		args, err = appendLine(args, "save", in.Save)
		if err != nil {
			return nil, err
		}
	}
	if in.NoSave {
		args = append(args, "--no-save")
	}
	return args, nil
}
