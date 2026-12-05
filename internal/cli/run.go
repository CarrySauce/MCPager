package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// commandTimeout is the deadline for a write, a search, and a contacts
// command. readTimeout is the deadline for every other read. Both start when
// the call arrives, before it waits for a session. A call still running then
// is killed. The caller's context can be shorter.
const (
	commandTimeout = 120 * time.Second
	readTimeout    = 60 * time.Second
)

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
	_, line := splitAccount(args)
	limit := r.limitFor(name, line)
	read := isRead(name, line)
	ctx, cancel := context.WithTimeout(ctx, limit)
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
	return commandOutput(ctx, name, limit, read, runErr, stdout.Bytes(), stderr.Bytes())
}

// commandOutput returns a one-shot result. A process that already exited 0
// keeps its stdout: a context that ends in the same moment must not turn
// a finished write into a timeout, or a retry would send it again.
//
// Exit 3 is a partial result: the CLI printed the page or the receipt and
// listed what it could not do under errors. That object is the result.
func commandOutput(ctx context.Context, name string, limit time.Duration, read bool, runErr error, stdout, stderr []byte) (map[string]any, error) {
	if runErr == nil {
		return parseObject(name, stdout)
	}
	if obj, ok := partialResult(runErr, stdout); ok {
		return obj, nil
	}
	if ctx.Err() != nil {
		return nil, killedError(ctx, name, limit, read)
	}
	return nil, cliFailure(name, read, bytes.TrimSpace(stdout), stderr, runErr)
}

// partialExit is the CLI's exit status for a result whose errors list is
// not empty.
const partialExit = 3

func partialResult(runErr error, stdout []byte) (map[string]any, bool) {
	var exitErr *exec.ExitError
	if !errors.As(runErr, &exitErr) || exitErr.ExitCode() != partialExit {
		return nil, false
	}
	var obj map[string]any
	if json.Unmarshal(bytes.TrimSpace(stdout), &obj) != nil || obj == nil {
		return nil, false
	}
	if _, failed := failureText(obj); failed {
		return nil, false
	}
	if _, ok := obj["errors"]; !ok {
		return nil, false
	}
	return obj, true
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

func cliFailure(name string, read bool, stdout, stderr []byte, runErr error) error {
	var obj map[string]any
	if json.Unmarshal(stdout, &obj) == nil && obj != nil {
		if err := failureError(name, obj, read); err != nil {
			return err
		}
	}
	msg := string(stdout)
	if msg == "" {
		msg = strings.TrimSpace(string(stderr))
	}
	if msg == "" {
		msg = runErr.Error()
	}
	return fmt.Errorf("%s: %s", domainOf(name), msg)
}

// failureError is a CLI error object as the caller sees it. An error with
// no code is a connection failure, not an answer about the request, so it
// says whether a retry is safe, as a session that ended does. It is nil
// when obj is not an error.
func failureError(name string, obj map[string]any, read bool) error {
	text, ok := failureText(obj)
	if !ok {
		return nil
	}
	if failureCode(obj) == "" {
		return fmt.Errorf("%s: %s. %s", domainOf(name), text, retryHint(read))
	}
	return fmt.Errorf("%s: %s", domainOf(name), text)
}

// limitFor is the deadline for one command. A test timeout replaces both.
func (r *Runner) limitFor(name string, line []string) time.Duration {
	if r != nil && r.timeout > 0 {
		return r.timeout
	}
	if _, sub := verb(line); isRead(name, line) && sub != "search" {
		return readTimeout
	}
	return commandTimeout
}

// isRead reports a command that changes nothing on the server, so sending
// it again is safe. Anything not listed counts as a write.
func isRead(name string, line []string) bool {
	cmd, sub := verb(line)
	pair := cmd + " " + sub
	if pair == "account list" {
		return true
	}
	switch name {
	case "himalaya":
		switch pair {
		case "mailbox list", "envelope list", "envelope search", "attachment list", "attachment download":
			return true
		case "message read":
			return !hasFlag(line, "seen")
		}
	case "calendula":
		switch pair {
		case "calendar list", "event list", "event read", "event search":
			return true
		}
	case "cardamum":
		switch pair {
		case "addressbook list", "card list", "card read":
			return true
		}
	}
	return false
}

// domainOf names a CLI the way tool text does.
func domainOf(name string) string {
	switch name {
	case "himalaya":
		return "mail"
	case "calendula":
		return "calendar"
	case "cardamum":
		return "contacts"
	}
	return name
}

// notSentError marks an error for a command that was never written.
// runSession uses it to tell a retry that sent nothing from one that did.
type notSentError struct{ error }

func (e notSentError) Unwrap() error { return e.error }

func notSent(err error) bool {
	var ns notSentError
	return errors.As(err, &ns)
}

// waitError is a call whose context ended before its command was written.
func waitError(ctx context.Context, name string, limit time.Duration, err error) error {
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if errors.Is(err, context.DeadlineExceeded) {
		err = fmt.Errorf("%s: timed out after %s before the command was sent, waiting for other commands on this account or for a session to start; nothing was sent, so it is safe to retry: %w",
			domainOf(name), limit, context.DeadlineExceeded)
	}
	return notSentError{err}
}

// killedError is a call whose command was sent and then killed.
func killedError(ctx context.Context, name string, limit time.Duration, read bool) error {
	err := ctx.Err()
	if err == nil || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%s: no answer within %s, so the command was stopped and its session restarted. %s: %w",
			domainOf(name), limit, retryHint(read), context.DeadlineExceeded)
	}
	return err
}

func sessionEnded(name string, read bool, stderr string) error {
	msg := domainOf(name) + ": the session ended without an answer"
	if stderr != "" {
		msg += " (" + stderr + ")"
	}
	return fmt.Errorf("%s. %s", msg, retryHint(read))
}

func retryHint(read bool) string {
	if read {
		return "This call only reads, so it is safe to retry"
	}
	return "The change may already have been applied, so check before retrying"
}
