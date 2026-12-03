package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// commandTimeout is the kill deadline for one CLI command. A call still
// running then is killed and not retried. The caller's context can be shorter.
const commandTimeout = 120 * time.Second

// RunJSON runs one CLI with --json and this runner's -c paths.
// args are the command after the global flags, for example
// "-a", "work", "envelope", "list", "--mailbox=INBOX".
// A non-zero exit is an error whose text is the CLI's JSON error message.
//
// ortie is refused before it runs. `ortie token show` prints an access
// token, and `ortie mcp` is a separate server. Neither is a tool result.
func (r *Runner) RunJSON(ctx context.Context, name string, args ...string) (map[string]any, error) {
	if name == "ortie" {
		return nil, fmt.Errorf("ortie is not a tool")
	}
	ctx, cancel := context.WithTimeout(ctx, r.limit())
	defer cancel()

	argv := make([]string, 0, 2+len(args))
	argv = append(argv, "--json", "--log-level", "off")
	argv = append(argv, args...)

	var paths []string
	if r.configPaths != nil {
		paths = r.configPaths[name]
	}
	cmd, err := r.Command(ctx, name, paths, argv...)
	if err != nil {
		return nil, err
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	if r.afterWait != nil {
		r.afterWait()
	}
	return commandOutput(ctx, name, runErr, stdout.Bytes(), stderr.Bytes())
}

// commandOutput returns a one-shot result. A process that already exited 0
// keeps its stdout: a context that ends in the same moment must not turn
// a finished write into a timeout, or a retry would send it again.
func commandOutput(ctx context.Context, name string, runErr error, stdout, stderr []byte) (map[string]any, error) {
	if runErr == nil {
		return parseObject(name, stdout)
	}
	if ctx.Err() != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, timeoutError(name)
		}
		return nil, ctx.Err()
	}
	return nil, fmt.Errorf("%s: %s", name, cliFailure(bytes.TrimSpace(stdout), stderr, runErr))
}

func parseObject(name string, stdout []byte) (map[string]any, error) {
	raw := bytes.TrimSpace(stdout)
	if len(raw) == 0 {
		return map[string]any{}, nil
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if obj == nil {
		return map[string]any{}, nil
	}
	return obj, nil
}

func commandKilled(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

func cliFailure(stdout, stderr []byte, runErr error) string {
	var parsed struct {
		Code  *string `json:"code"`
		Error string  `json:"error"`
	}
	if json.Unmarshal(stdout, &parsed) == nil && parsed.Error != "" {
		if parsed.Code != nil && *parsed.Code != "" {
			return *parsed.Code + ": " + parsed.Error
		}
		return parsed.Error
	}
	if len(stdout) > 0 {
		return string(stdout)
	}
	if msg := strings.TrimSpace(string(stderr)); msg != "" {
		return msg
	}
	return runErr.Error()
}

func (r *Runner) limit() time.Duration {
	if r != nil && r.timeout > 0 {
		return r.timeout
	}
	return commandTimeout
}

func timeoutError(name string) error {
	return fmt.Errorf("%s: timed out: %w", name, context.DeadlineExceeded)
}
