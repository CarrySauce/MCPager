package server

import (
	"context"
	"errors"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/CarrySauce/mcpager/internal/cli"
)

// SlowToolAfter is how long a tool call may run before a status=slow line.
// The completion line is still written when the call returns.
const SlowToolAfter = 3 * time.Second

const (
	statusOK       = "ok"
	statusError    = "error"
	statusCanceled = "canceled"
	statusTimeout  = "timeout"
	statusSlow     = "slow"
)

// RequestLog writes one line for each MCP request when it finishes:
// method, tool name for tools/call, status, and duration. A tool call also
// logs its session work: time spent waiting for a free session (wait), how
// many sessions it started (cold), the longest idle time of a session it
// reused (idle), and how many reads it sent again (retry).
// A tool call still running after SlowToolAfter logs the same fields with
// status slow. Arguments, results, error text, and headers are omitted.
// Those values can hold mail, attachment bytes, tokens, and account secrets.
func RequestLog(logger *log.Logger) mcp.Middleware {
	return requestLog(logger, SlowToolAfter)
}

func requestLog(logger *log.Logger, slowAfter time.Duration) mcp.Middleware {
	if logger == nil {
		logger = log.Default()
	}
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if strings.HasPrefix(method, "notifications/") {
				return next(ctx, method, req)
			}
			start := time.Now()
			name, isTool := callToolName(method, req)
			var stats *cli.Stats
			if isTool {
				ctx, stats = cli.WithStats(ctx)
			}
			var (
				mu    sync.Mutex
				done  bool
				timer *time.Timer
			)
			finish := func() {
				mu.Lock()
				defer mu.Unlock()
				done = true
				if timer != nil {
					timer.Stop()
					timer = nil
				}
			}
			if isTool {
				timer = time.AfterFunc(slowAfter, func() {
					mu.Lock()
					defer mu.Unlock()
					if done {
						return
					}
					logLine(logger, method, name, true, statusSlow, time.Since(start), stats)
				})
			}
			defer finish()

			result, err := next(ctx, method, req)
			finish()
			logLine(logger, method, name, isTool, requestStatus(ctx, result, err), time.Since(start), stats)
			return result, err
		}
	}
}

func callToolName(method string, req mcp.Request) (string, bool) {
	isTool := method == "tools/call"
	if req == nil {
		return "", isTool
	}
	switch params := req.GetParams().(type) {
	case *mcp.CallToolParamsRaw:
		isTool = true
		if params != nil {
			return params.Name, true
		}
	case *mcp.CallToolParams:
		isTool = true
		if params != nil {
			return params.Name, true
		}
	}
	return "", isTool
}

func requestStatus(ctx context.Context, result mcp.Result, err error) string {
	if ctx != nil {
		switch {
		case errors.Is(ctx.Err(), context.Canceled):
			return statusCanceled
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			return statusTimeout
		}
	}
	switch {
	case errors.Is(err, context.Canceled):
		return statusCanceled
	case errors.Is(err, context.DeadlineExceeded):
		return statusTimeout
	case err != nil:
		return statusError
	}
	if tool, ok := result.(*mcp.CallToolResult); ok && tool != nil && tool.IsError {
		return statusError
	}
	return statusOK
}

func logLine(logger *log.Logger, method, tool string, isTool bool, status string, d time.Duration, stats *cli.Stats) {
	method = logIdent(method)
	if !isTool {
		logger.Printf("mcp request method=%s status=%s duration=%s", method, status, formatDuration(d))
		return
	}
	snap := stats.Snapshot()
	logger.Printf("mcp request method=%s tool=%s status=%s duration=%s wait=%s cold=%d idle=%s retry=%d",
		method, logIdent(tool), status, formatDuration(d),
		formatDuration(snap.Wait), snap.Cold, snap.Idle.Truncate(time.Second), snap.Retries)
}

// logIdent keeps a method or tool name on one log line.
// Other characters are replaced and the result is capped, so a newline
// or a pasted body cannot be written through the name.
func logIdent(s string) string {
	if s == "" {
		return "-"
	}
	const max = 64
	var b strings.Builder
	n := 0
	for _, r := range s {
		if n >= max {
			break
		}
		n++
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '/' || r == '.' || r == '-' {
			b.WriteRune(r)
			continue
		}
		b.WriteByte('_')
	}
	if b.Len() == 0 {
		return "-"
	}
	return b.String()
}

func formatDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	if d < time.Millisecond {
		return d.Truncate(time.Microsecond).String()
	}
	return d.Truncate(time.Millisecond).String()
}
