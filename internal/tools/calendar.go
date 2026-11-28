package tools

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/CarrySauce/mcpager/internal/cli"
)

func registerCalendar(server *mcp.Server, runner *cli.Runner) {
	// list_calendars runs `calendula calendar list`.
	add(server, &mcp.Tool{
		Name:        "list_calendars",
		Description: "List the calendars of one account.",
		Annotations: readOnly(),
	}, func(ctx context.Context, in accountInput) (any, error) {
		args, err := withAccount(in.Account, "calendar", "list")
		if err != nil {
			return nil, err
		}
		return run(ctx, runner, "calendula", args)
	})

	// list_events runs `calendula event list`.
	add(server, &mcp.Tool{
		Name:        "list_events",
		Description: "List events on a calendar.",
		Annotations: readOnly(),
	}, func(ctx context.Context, in listEventsInput) (any, error) {
		args, err := listEventArgs(in)
		if err != nil {
			return nil, err
		}
		return run(ctx, runner, "calendula", args)
	})

	// get_event runs `calendula event read`.
	add(server, &mcp.Tool{
		Name:        "get_event",
		Description: "Read one event by its id.",
		Annotations: readOnly(),
	}, func(ctx context.Context, in eventRefInput) (any, error) {
		args, err := getEventArgs(in)
		if err != nil {
			return nil, err
		}
		return run(ctx, runner, "calendula", args)
	})

	// search_events runs `calendula event search`. The pinned binary exposes
	// it; only a pimdir backend serves it. query is one string the CLI parses.
	add(server, &mcp.Tool{
		Name:        "search_events",
		Description: "Search events on a local pimdir calendar, which iCloud and Google calendars do not serve.",
		Annotations: readOnly(),
	}, func(ctx context.Context, in searchEventsInput) (any, error) {
		args, err := searchEventArgs(in)
		if err != nil {
			return nil, err
		}
		return run(ctx, runner, "calendula", args)
	})

	// create_event runs `calendula event add`.
	add(server, &mcp.Tool{
		Name:        "create_event",
		Description: "Create an event.",
		Annotations: destructive(),
	}, func(ctx context.Context, in createEventInput) (any, error) {
		args, err := createEventArgs(in)
		if err != nil {
			return nil, err
		}
		return run(ctx, runner, "calendula", args)
	})

	// update_event runs `calendula event update`. Omitted fields are left off
	// the command, so the stored event keeps them. --end and --duration cannot
	// both be set.
	add(server, &mcp.Tool{
		Name:        "update_event",
		Description: "Change an event, writing only the fields that are set, with end and duration mutually exclusive.",
		Annotations: destructive(),
	}, func(ctx context.Context, in updateEventInput) (any, error) {
		args, err := updateEventArgs(in)
		if err != nil {
			return nil, err
		}
		return run(ctx, runner, "calendula", args)
	})

	// delete_event runs `calendula event delete`.
	add(server, &mcp.Tool{
		Name:        "delete_event",
		Description: "Delete one event.",
		Annotations: destructive(),
	}, func(ctx context.Context, in eventRefInput) (any, error) {
		args, err := deleteEventArgs(in)
		if err != nil {
			return nil, err
		}
		return run(ctx, runner, "calendula", args)
	})
}

type listEventsInput struct {
	Account   string `json:"account,omitempty" jsonschema:"Account name. Omit for the default."`
	Calendar  string `json:"calendar,omitempty" jsonschema:"Calendar id from list_calendars. Omit for the default."`
	From      string `json:"from,omitempty" jsonschema:"Include events on or after this day, YYYY-MM-DD."`
	To        string `json:"to,omitempty" jsonschema:"Include events on or before this day, YYYY-MM-DD."`
	Page      *int   `json:"page,omitempty" jsonschema:"Page number starting at 1."`
	PageSize  *int   `json:"pageSize,omitempty" jsonschema:"Events per page. Zero lists every event."`
	PageToken string `json:"pageToken,omitempty" jsonschema:"The nextPage value from a previous list_events result."`
}

type eventRefInput struct {
	Account  string `json:"account,omitempty" jsonschema:"Account name. Omit for the default."`
	Calendar string `json:"calendar,omitempty" jsonschema:"Calendar id from list_calendars. Omit for the default."`
	EventID  string `json:"eventId" jsonschema:"Event id from list_events."`
}

type searchEventsInput struct {
	Account   string `json:"account,omitempty" jsonschema:"Account name. Omit for the default."`
	Calendar  string `json:"calendar,omitempty" jsonschema:"Calendar id of a local pimdir calendar. Omit to search every one. iCloud and Google calendars do not serve search."`
	Query     string `json:"query" jsonschema:"Words and phrases, plus summary, location, and date terms such as summary:standup or date:2026-12, combined with and, or, and not."`
	Page      *int   `json:"page,omitempty" jsonschema:"Page number starting at 1."`
	PageSize  *int   `json:"pageSize,omitempty" jsonschema:"Events per page. Zero lists every event."`
	PageToken string `json:"pageToken,omitempty" jsonschema:"The nextPage value from a previous search_events result."`
}

type createEventInput struct {
	Account     string `json:"account,omitempty" jsonschema:"Account name. Omit for the default."`
	Calendar    string `json:"calendar,omitempty" jsonschema:"Calendar id from list_calendars. Omit for the default."`
	Summary     string `json:"summary" jsonschema:"Event title."`
	Start       string `json:"start" jsonschema:"Start. YYYY-MM-DD for a whole day, YYYY-MM-DDTHH:MM for a local time, with optional seconds, a trailing Z for UTC, or Zone:YYYY-MM-DDTHH:MM."`
	End         string `json:"end,omitempty" jsonschema:"End, in the same form as start. A whole day ends on the next day. Do not set this and duration."`
	Duration    string `json:"duration,omitempty" jsonschema:"Length instead of end, such as PT1H30M or P1D."`
	TimeZone    string `json:"timeZone,omitempty" jsonschema:"IANA zone, such as Europe/Moscow, when start and end name none."`
	Description string `json:"description,omitempty" jsonschema:"Free-form description."`
	Location    string `json:"location,omitempty" jsonschema:"Where the event takes place."`
}

type updateEventInput struct {
	Account     string  `json:"account,omitempty" jsonschema:"Account name. Omit for the default."`
	Calendar    string  `json:"calendar,omitempty" jsonschema:"Calendar id from list_calendars. Omit for the default."`
	EventID     string  `json:"eventId" jsonschema:"Event id from list_events."`
	Summary     *string `json:"summary,omitempty" jsonschema:"New title. An empty string clears it."`
	Start       *string `json:"start,omitempty" jsonschema:"New start, in the same form as create_event start. The length stays when end and duration are omitted."`
	End         *string `json:"end,omitempty" jsonschema:"New end, in the same form as start. Do not set this and duration."`
	Duration    *string `json:"duration,omitempty" jsonschema:"New length instead of end, such as PT1H30M or P1D."`
	TimeZone    *string `json:"timeZone,omitempty" jsonschema:"IANA zone, such as Europe/Moscow, when start and end name none."`
	Description *string `json:"description,omitempty" jsonschema:"New description. An empty string clears it."`
	Location    *string `json:"location,omitempty" jsonschema:"New place. An empty string clears it."`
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

func getEventArgs(in eventRefInput) ([]string, error) {
	return eventRefArgs(in, "read")
}

func deleteEventArgs(in eventRefInput) ([]string, error) {
	return eventRefArgs(in, "delete")
}

func eventRefArgs(in eventRefInput, command string) ([]string, error) {
	args, err := withAccount(in.Account, "event", command)
	if err != nil {
		return nil, err
	}
	if in.Calendar != "" {
		args, err = appendLine(args, "calendar", in.Calendar)
		if err != nil {
			return nil, err
		}
	}
	return appendPositional(args, in.EventID, "eventId")
}

func searchEventArgs(in searchEventsInput) ([]string, error) {
	args, err := withAccount(in.Account, "event", "search")
	if err != nil {
		return nil, err
	}
	if in.Calendar != "" {
		args, err = appendLine(args, "calendar", in.Calendar)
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

func updateEventArgs(in updateEventInput) ([]string, error) {
	if in.End != nil && in.Duration != nil {
		return nil, fmt.Errorf("set end or duration, not both")
	}
	changed := in.Summary != nil || in.Start != nil || in.End != nil || in.Duration != nil ||
		in.TimeZone != nil || in.Description != nil || in.Location != nil
	if !changed {
		return nil, fmt.Errorf("set at least one field to change")
	}
	args, err := withAccount(in.Account, "event", "update")
	if err != nil {
		return nil, err
	}
	if in.Calendar != "" {
		args, err = appendLine(args, "calendar", in.Calendar)
		if err != nil {
			return nil, err
		}
	}
	args, err = appendOptional(args, "summary", in.Summary)
	if err != nil {
		return nil, err
	}
	args, err = appendOptional(args, "start", in.Start)
	if err != nil {
		return nil, err
	}
	args, err = appendOptional(args, "end", in.End)
	if err != nil {
		return nil, err
	}
	args, err = appendOptional(args, "duration", in.Duration)
	if err != nil {
		return nil, err
	}
	args, err = appendOptional(args, "time-zone", in.TimeZone)
	if err != nil {
		return nil, err
	}
	args, err = appendOptionalText(args, "description", in.Description)
	if err != nil {
		return nil, err
	}
	args, err = appendOptional(args, "location", in.Location)
	if err != nil {
		return nil, err
	}
	return appendPositional(args, in.EventID, "eventId")
}
