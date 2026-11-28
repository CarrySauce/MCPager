package tools

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/CarrySauce/mcpager/internal/cli"
)

func registerMail(server *mcp.Server, runner *cli.Runner) {
	add(server, &mcp.Tool{
		Name: "list_mailboxes",
		Description: "List mailboxes by running `himalaya --json mailbox list`. " +
			"The id and name are what list_messages and read_message take as mailbox.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, in accountInput) (any, error) {
		args, err := withAccount(in.Account, "mailbox", "list")
		if err != nil {
			return nil, err
		}
		return run(ctx, runner, "himalaya", args)
	})

	add(server, &mcp.Tool{
		Name: "list_messages",
		Description: "List messages in a mailbox by running `himalaya --json envelope list`, most recent first. " +
			"Omit mailbox to use the inbox. The envelope id is what read_message takes.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, in listMessagesInput) (any, error) {
		args, err := listMessageArgs(in)
		if err != nil {
			return nil, err
		}
		return run(ctx, runner, "himalaya", args)
	})

	add(server, &mcp.Tool{
		Name: "read_message",
		Description: "Read one message by running `himalaya --json message read`. " +
			"messageId is the envelope id from list_messages. The read does not change flags.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, in readMessageInput) (any, error) {
		args, err := readMessageArgs(in)
		if err != nil {
			return nil, err
		}
		return run(ctx, runner, "himalaya", args)
	})

	add(server, &mcp.Tool{
		Name: "send_message",
		Description: "Send a plain-text message by running `himalaya --json message compose --send`. " +
			"A copy is kept where the account's message.send.save-copy says, unless save or noSave is set.",
	}, func(ctx context.Context, in sendMessageInput) (any, error) {
		args, err := sendMessageArgs(in)
		if err != nil {
			return nil, err
		}
		return run(ctx, runner, "himalaya", args)
	})
}

type accountInput struct {
	Account string `json:"account,omitempty" jsonschema:"Account name, the [accounts.<name>] key. Omit to use that CLI's default account."`
}

type listMessagesInput struct {
	Account       string `json:"account,omitempty" jsonschema:"Account name. Omit to use the himalaya default account."`
	Mailbox       string `json:"mailbox,omitempty" jsonschema:"Mailbox name, alias, role, or id. Omit for the inbox."`
	Page          *int   `json:"page,omitempty" jsonschema:"Page number starting at 1. The first page is the most recent mail."`
	PageSize      *int   `json:"pageSize,omitempty" jsonschema:"Maximum envelopes on the page."`
	PageToken     string `json:"pageToken,omitempty" jsonschema:"The nextPage value from a previous list_messages result."`
	Recipient     bool   `json:"recipient,omitempty" jsonschema:"Show recipients instead of senders."`
	HasAttachment *bool  `json:"hasAttachment,omitempty" jsonschema:"When true, report which envelopes have an attachment."`
}

type readMessageInput struct {
	Account   string `json:"account,omitempty" jsonschema:"Account name. Omit to use the himalaya default account."`
	Mailbox   string `json:"mailbox,omitempty" jsonschema:"Mailbox name, alias, role, or id. Omit for the inbox."`
	MessageID string `json:"messageId" jsonschema:"Envelope id from list_messages."`
}

type sendMessageInput struct {
	Account string   `json:"account,omitempty" jsonschema:"Account name. Omit to use the himalaya default account."`
	From    string   `json:"from,omitempty" jsonschema:"Sender address. Omit to use the account email."`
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
	args, err := withAccount(in.Account, "message", "read")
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
