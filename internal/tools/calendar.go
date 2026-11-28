package tools

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/CarrySauce/mcpager/internal/cli"
)

func registerCalendar(server *mcp.Server, runner *cli.Runner) {
	add(server, &mcp.Tool{
		Name: "list_calendars",
		Description: "List calendars by running `calendula --json calendar list`. " +
			"The id is what list_events and create_event take as calendar.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, in accountInput) (any, error) {
		args, err := withAccount(in.Account, "calendar", "list")
		if err != nil {
			return nil, err
		}
		return run(ctx, runner, "calendula", args)
	})

	add(server, &mcp.Tool{
		Name: "list_events",
		Description: "List events by running `calendula --json event list`. " +
			"from and to are inclusive dates, YYYY-MM-DD. Omit calendar to use calendar.default.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, in listEventsInput) (any, error) {
		args, err := listEventArgs(in)
		if err != nil {
			return nil, err
		}
		return run(ctx, runner, "calendula", args)
	})

	add(server, &mcp.Tool{
		Name: "create_event",
		Description: "Create an event by running `calendula --json event add`. " +
			"start is YYYY-MM-DD for a whole day, YYYY-MM-DDTHH:MM[:SS] for a local time, " +
			"the same with a trailing Z for UTC, or Zone:YYYY-MM-DDTHH:MM. " +
			"Pass end or duration, not both. Omit calendar to use calendar.default.",
	}, func(ctx context.Context, in createEventInput) (any, error) {
		args, err := createEventArgs(in)
		if err != nil {
			return nil, err
		}
		return run(ctx, runner, "calendula", args)
	})
}

type listEventsInput struct {
	Account   string `json:"account,omitempty" jsonschema:"Account name. Omit to use the calendula default account."`
	Calendar  string `json:"calendar,omitempty" jsonschema:"Calendar id from list_calendars. Omit to use calendar.default."`
	From      string `json:"from,omitempty" jsonschema:"Include events on or after this day, YYYY-MM-DD."`
	To        string `json:"to,omitempty" jsonschema:"Include events on or before this day, YYYY-MM-DD."`
	Page      *int   `json:"page,omitempty" jsonschema:"Page number starting at 1."`
	PageSize  *int   `json:"pageSize,omitempty" jsonschema:"Events per page. Zero lists every event."`
	PageToken string `json:"pageToken,omitempty" jsonschema:"The nextPage value from a previous list_events result."`
}

type createEventInput struct {
	Account     string `json:"account,omitempty" jsonschema:"Account name. Omit to use the calendula default account."`
	Calendar    string `json:"calendar,omitempty" jsonschema:"Calendar id from list_calendars. Omit to use calendar.default."`
	Summary     string `json:"summary" jsonschema:"Event title."`
	Start       string `json:"start" jsonschema:"Start time, in the form calendula --start accepts."`
	End         string `json:"end,omitempty" jsonschema:"End time, spelled like start. Exclusive for a whole-day event."`
	Duration    string `json:"duration,omitempty" jsonschema:"Length instead of end, such as PT1H30M or P1D."`
	TimeZone    string `json:"timeZone,omitempty" jsonschema:"IANA zone for a start and end that name none, such as Europe/Moscow."`
	Description string `json:"description,omitempty" jsonschema:"Free-form description."`
	Location    string `json:"location,omitempty" jsonschema:"Where the event takes place."`
}

func listEventArgs(in listEventsInput) ([]string, error) {
	args, err := withAccount(in.Account, "event", "list")
	if err != nil {
		return nil, err
	}
	if in.Calendar != "" {
		args, err = appendLine(args, "calendar", in.Calendar)
		if err != nil {
			return nil, err
		}
	}
	if in.From != "" {
		args, err = appendLine(args, "from", in.From)
		if err != nil {
			return nil, err
		}
	}
	if in.To != "" {
		args, err = appendLine(args, "to", in.To)
		if err != nil {
			return nil, err
		}
	}
	return appendPage(args, in.Page, in.PageSize, in.PageToken)
}

func createEventArgs(in createEventInput) ([]string, error) {
	if in.Summary == "" {
		return nil, fmt.Errorf("summary is required")
	}
	if in.Start == "" {
		return nil, fmt.Errorf("start is required")
	}
	if in.End != "" && in.Duration != "" {
		return nil, fmt.Errorf("set end or duration, not both")
	}
	args, err := withAccount(in.Account, "event", "add")
	if err != nil {
		return nil, err
	}
	if in.Calendar != "" {
		args, err = appendLine(args, "calendar", in.Calendar)
		if err != nil {
			return nil, err
		}
	}
	args, err = appendLine(args, "summary", in.Summary)
	if err != nil {
		return nil, err
	}
	args, err = appendLine(args, "start", in.Start)
	if err != nil {
		return nil, err
	}
	if in.End != "" {
		args, err = appendLine(args, "end", in.End)
		if err != nil {
			return nil, err
		}
	}
	if in.Duration != "" {
		args, err = appendLine(args, "duration", in.Duration)
		if err != nil {
			return nil, err
		}
	}
	if in.TimeZone != "" {
		args, err = appendLine(args, "time-zone", in.TimeZone)
		if err != nil {
			return nil, err
		}
	}
	if in.Description != "" {
		args, err = appendEq(args, "description", in.Description)
		if err != nil {
			return nil, err
		}
	}
	if in.Location != "" {
		args, err = appendLine(args, "location", in.Location)
		if err != nil {
			return nil, err
		}
	}
	return args, nil
}
