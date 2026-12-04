package tools

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/CarrySauce/mcpager/internal/accounts"
	"github.com/CarrySauce/mcpager/internal/cli"
)

// Instructions is the server prompt. It names no CLI.
const Instructions = "This server is the user's email, calendars, and contacts. " +
	"Email lives in a folder, an event lives on a calendar, and a person is a contact. " +
	"Call list_accounts first and choose the account from those descriptions. " +
	"Always pass account. Work mail means work-pinely. personal is only for private mail. work-marketmaking is the rare Russian work account. " +
	"search_emails is slow, often a minute on Gmail. For recent mail, mail from the last hour, or \"what is in the inbox\", use list_emails on that folder with a short page. Use search_emails only when the user gives text, a sender, or something a plain list cannot answer. " +
	"Do not call search_emails and list_emails for the same folder in one turn. " +
	"send_email, delete_email, move_email, create_event, update_event, delete_event, and update_contact write; every other tool only reads. " +
	"There is no tool that updates an email. " +
	"Set send_email replyTo to the id from read_email to thread the sent email; omit replyTo to send a new email."

// Names is every tool Register adds, in order.
var Names = []string{
	"list_accounts",
	"list_email_folders",
	"list_emails",
	"read_email",
	"search_emails",
	"send_email",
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
