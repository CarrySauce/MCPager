package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// commandTimeout bounds one CLI invocation. The caller's context can be shorter.
const commandTimeout = 3 * time.Minute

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
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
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
	raw := bytes.TrimSpace(stdout.Bytes())
	if runErr != nil {
		return nil, fmt.Errorf("%s: %s", name, cliFailure(raw, stderr.Bytes(), runErr))
	}
	if len(raw) == 0 {
		return map[string]any{}, nil
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return obj, nil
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
