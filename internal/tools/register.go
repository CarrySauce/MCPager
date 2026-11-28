package tools

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/CarrySauce/mcpager/internal/accounts"
	"github.com/CarrySauce/mcpager/internal/cli"
)

// Names is every tool Register adds, in order.
var Names = []string{
	"list_accounts",
	"list_mailboxes",
	"list_messages",
	"read_message",
	"send_message",
	"list_calendars",
	"list_events",
	"create_event",
	"list_addressbooks",
	"list_contacts",
	"update_contact",
}

// Register adds the mail, calendar, and contacts tools. Each tool shells
// out to one embedded CLI. Accounts are joined by the [accounts.<name>] string.
func Register(server *mcp.Server, runner *cli.Runner) {
	registerAccounts(server, runner)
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
	obj, err := runner.RunJSON(ctx, name, args...)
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

func registerAccounts(server *mcp.Server, runner *cli.Runner) {
	add(server, &mcp.Tool{
		Name: "list_accounts",
		Description: "List accounts by joining `himalaya --json account list`, " +
			"`calendula --json account list`, and `cardamum --json account list`. " +
			"The same [accounts.<name>] in more than one CLI config is one account. " +
			"A name present in only one CLI is still listed; the other domains are null. " +
			"A CLI that cannot be listed is reported in unavailable and does not drop the others.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, _ struct{}) (any, error) {
		return listAccounts(ctx, runner)
	})
}

func listAccounts(ctx context.Context, runner *cli.Runner) (accountListResult, error) {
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
	result.Accounts = accounts.Join(mail, calendar, contacts)
	if result.Accounts == nil {
		result.Accounts = []accounts.Account{}
	}
	return result, nil
}
