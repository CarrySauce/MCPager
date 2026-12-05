package tools

import (
	"context"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/CarrySauce/mcpager/internal/accounts"
	"github.com/CarrySauce/mcpager/internal/cli"
)

// baseInstructions is the built-in server prompt. It names no CLI and no
// account. Instructions adds the operator's notes and the account list.
const baseInstructions = "This server is the user's email, calendars, and contacts, across one or more accounts. " +
	"Email lives in a folder, an event lives on a calendar, and a person is a contact. " +
	"Always pass account: every tool except list_accounts needs it. Choose it from the accounts below, or call list_accounts and choose from those descriptions. " +
	"For recent or unread mail, or what is in a folder, use list_emails with a short page; an email without the seen flag is unread. " +
	"search_emails is slow, often a minute on Gmail. Use it only when the user gives words, a sender, or dates a plain list cannot answer, and do not call search_emails and list_emails for the same folder in one turn. " +
	"An email id belongs to its folder: pass that folder to read_email, mark_email, move_email, delete_email, and forward_email, and as replyToFolder to send_email. " +
	"mark_email, move_email, and delete_email take several ids in one call. " +
	"read_email returns the text body cut at maxChars, with truncated set when it was cut. " +
	"To reply, set send_email replyTo to the email's id; omit to and subject to answer the sender under Re:. Omit replyTo to send a new email. " +
	"send_email, forward_email, mark_email, delete_email, move_email, create_event, update_event, delete_event, and update_contact write; every other tool only reads. " +
	"An error that says it is safe to retry may be retried once. After a write fails, check whether it was applied before sending it again."

// Instructions is the server prompt: the built-in guidance, then notes from
// the MCPager config, then one line per account with its domains and its
// description. With no list it says to call list_accounts, since the base
// text points the client at the account lines.
func Instructions(notes string, list []accounts.Account) string {
	var b strings.Builder
	b.WriteString(baseInstructions)
	if notes = strings.TrimSpace(notes); notes != "" {
		b.WriteString("\n\n")
		b.WriteString(notes)
	}
	if len(list) == 0 {
		b.WriteString("\n\nNo account list was read at startup, so call list_accounts first.")
	} else {
		b.WriteString("\n\nAccounts:")
		for _, account := range list {
			var domains []string
			if account.Mail != nil {
				domains = append(domains, "email")
			}
			if account.Calendar != nil {
				domains = append(domains, "calendars")
			}
			if account.Contacts != nil {
				domains = append(domains, "contacts")
			}
			b.WriteString("\n- " + account.Name + " (" + strings.Join(domains, ", ") + ")")
			if account.Description != "" {
				b.WriteString(": " + account.Description)
			}
		}
	}
	return b.String()
}

// StartupAccounts lists the accounts once for Instructions. A CLI that
// fails is left out; list_accounts reports it when called.
func StartupAccounts(ctx context.Context, runner *cli.Runner, descriptions map[string]string) []accounts.Account {
	result, _ := listAccounts(ctx, runner, descriptions)
	return result.Accounts
}

// Names is every tool Register adds, in order.
var Names = []string{
	"list_accounts",
	"list_email_folders",
	"list_emails",
	"read_email",
	"search_emails",
	"send_email",
	"forward_email",
	"mark_email",
	"delete_email",
	"move_email",
	"list_calendars",
	"list_events",
	"get_event",
	"search_events",
	"create_event",
	"update_event",
	"delete_event",
	"list_address_books",
	"list_contacts",
	"update_contact",
}

// Register adds the mail, calendar, and contacts tools. Mail and calendar
// commands go through a supervised session. Contacts commands and account
// lists start one process per call. The command is named in a comment on
// the tool and in AGENTS.md. Descriptions and Instructions do not name the
// CLIs. Accounts are joined by the [accounts.<name>] string.
func Register(server *mcp.Server, runner *cli.Runner, descriptions map[string]string) {
	registerAccounts(server, runner, descriptions)
	registerMail(server, runner)
	registerCalendar(server, runner)
	registerContacts(server, runner)
}

type toolFunc[In any] func(context.Context, In) (any, error)

func add[In any](server *mcp.Server, tool *mcp.Tool, fn toolFunc[In]) {
	mcp.AddTool(server, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		out, err := fn(ctx, in)
		if err != nil {
			return nil, nil, err
		}
		return nil, out, nil
	})
}

func run(ctx context.Context, runner *cli.Runner, name string, args []string) (any, error) {
	var (
		obj map[string]any
		err error
	)
	switch name {
	case "himalaya":
		obj, err = runner.RunHimalaya(ctx, args)
	case "calendula":
		obj, err = runner.RunKept(ctx, name, args)
	default:
		obj, err = runner.RunJSON(ctx, name, args...)
	}
	if err != nil {
		return nil, err
	}
	return obj, nil
}

type failure struct {
	CLI   string `json:"cli"`
	Error string `json:"error"`
}

type accountListResult struct {
	Accounts    []accounts.Account `json:"accounts"`
	Unavailable []failure          `json:"unavailable"`
}

func readOnly() *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{ReadOnlyHint: true}
}

func destructive() *mcp.ToolAnnotations {
	hint := true
	return &mcp.ToolAnnotations{DestructiveHint: &hint}
}

func registerAccounts(server *mcp.Server, runner *cli.Runner, descriptions map[string]string) {
	// list_accounts runs `account list` on himalaya, calendula, and cardamum.
	// description is applied afterwards from the MCPager config. It is not
	// a field the CLIs return.
	add(server, &mcp.Tool{
		Name:        "list_accounts",
		Description: "List every account, its description when one is set, and which of email, calendars, and contacts it includes.",
		Annotations: readOnly(),
	}, func(ctx context.Context, _ struct{}) (any, error) {
		return listAccounts(ctx, runner, descriptions)
	})
}

func listAccounts(ctx context.Context, runner *cli.Runner, descriptions map[string]string) (accountListResult, error) {
	result := accountListResult{Unavailable: []failure{}}
	var mail, calendar, contacts []accounts.Row
	for _, spec := range []struct {
		cli  string
		dest *[]accounts.Row
	}{
		{"himalaya", &mail},
		{"calendula", &calendar},
		{"cardamum", &contacts},
	} {
		obj, err := runner.RunJSON(ctx, spec.cli, "account", "list")
		if err != nil {
			result.Unavailable = append(result.Unavailable, failure{CLI: spec.cli, Error: err.Error()})
			continue
		}
		rows, err := accounts.ParseList(obj)
		if err != nil {
			result.Unavailable = append(result.Unavailable, failure{CLI: spec.cli, Error: fmt.Sprintf("%s: %s", spec.cli, err)})
			continue
		}
		*spec.dest = rows
	}
	result.Accounts = accounts.ApplyDescriptions(accounts.Join(mail, calendar, contacts), descriptions)
	if result.Accounts == nil {
		result.Accounts = []accounts.Account{}
	}
	return result, nil
}
