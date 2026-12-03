package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// A supervised session is one repl process for one account, started with
// --json and the account already selected. Before a command is written the
// process must be running, the previous answer must have been read in full,
// and the previous command must not have dropped the client. A dead process,
// a dropped client, or a command still in progress is killed and replaced.
// A command is never written into a session that failed that check.
//
// A call still running at the deadline kills that process and returns.
// The killed call is not sent again. Canceling the call does the same,
// so the next command cannot read a half-consumed answer.

type proc struct {
	mu         sync.Mutex
	cmd        *exec.Cmd
	stdin      io.WriteCloser
	stdout     *bufio.Reader
	done       chan struct{}
	dropClient bool
	busy       bool
}

// RunKept runs one calendula or himalaya command on the account's supervised
// repl. args are the one-shot argv, including a leading -a when the call
// names an account. A newline in an argument cannot be one repl line, so
// that call runs as its own process and is killed at the same deadline.
func (r *Runner) RunKept(ctx context.Context, name string, args []string) (map[string]any, error) {
	account, line := splitAccount(args)
	if lineHasBreak(line) {
		return r.RunJSON(ctx, name, args...)
	}
	p := r.session(name, account)
	p.mu.Lock()
	defer p.mu.Unlock()
	return r.execKept(ctx, p, name, account, line)
}

// RunHimalaya runs one mail command on the account's supervised repl and
// applies the in-memory mail cache. Calendar commands use RunKept. Contacts
// and account lists use RunJSON.
//
// The account lock covers the command and the cache update, including a
// one-shot command whose argument contains a newline. A list that started
// before a write cannot be stored after that write drops the cache. A write
// that is killed or canceled drops the cache too: the server may already
// have committed it.
func (r *Runner) RunHimalaya(ctx context.Context, args []string) (map[string]any, error) {
	account, line := splitAccount(args)
	if obj, ok := r.lookupMail(account, line); ok {
		return obj, nil
	}
	p := r.session("himalaya", account)
	p.mu.Lock()
	defer p.mu.Unlock()
	if obj, ok := r.lookupMail(account, line); ok {
		return obj, nil
	}
	seen := r.mailGen(account)
	var (
		obj map[string]any
		err error
	)
	if lineHasBreak(line) {
		obj, err = r.RunJSON(ctx, "himalaya", args...)
	} else {
		obj, err = r.execKept(ctx, p, "himalaya", account, line)
	}
	if err != nil {
		if commandKilled(err) {
			r.dropIfWrite(account, line)
		}
		return nil, err
	}
	r.rememberMail(account, line, obj, seen)
	return obj, nil
}

func (r *Runner) execKept(ctx context.Context, p *proc, name, account string, line []string) (map[string]any, error) {
	if name == "ortie" {
		return nil, fmt.Errorf("ortie is not a tool")
	}
	if p.unusable() {
		p.discard()
		if err := p.start(r, name, account); err != nil {
			return nil, err
		}
	}
	if p.unusable() {
		p.discard()
		return nil, fmt.Errorf("%s: session is not ready", name)
	}

	p.busy = true
	if _, err := io.WriteString(p.stdin, shellJoin(line)+"\n"); err != nil {
		p.discard()
		return nil, fmt.Errorf("%s: session ended", name)
	}

	reader := p.stdout
	readCh := make(chan readResult, 1)
	go func() {
		buf, err := reader.ReadBytes('\n')
		readCh <- readResult{buf: buf, err: err}
	}()

	timer := time.NewTimer(r.limit())
	defer timer.Stop()
	select {
	case <-ctx.Done():
		p.discard()
		return nil, ctx.Err()
	case <-timer.C:
		p.discard()
		return nil, timeoutError(name)
	case res := <-readCh:
		p.busy = false
		if res.err != nil {
			p.discard()
			return nil, fmt.Errorf("%s: session ended", name)
		}
		raw := bytes.TrimSpace(res.buf)
		var obj map[string]any
		if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
			p.discard()
			return nil, fmt.Errorf("%s: session ended", name)
		}
		if text, ok := failureText(obj); ok {
			p.dropClient = true
			return nil, fmt.Errorf("%s: %s", name, text)
		}
		return obj, nil
	}
}

type readResult struct {
	buf []byte
	err error
}

func (r *Runner) session(name, account string) *proc {
	r.sessMu.Lock()
	defer r.sessMu.Unlock()
	if r.sess == nil {
		r.sess = map[string]*proc{}
	}
	key := name + "\x00" + account
	p := r.sess[key]
	if p == nil {
		p = &proc{}
		r.sess[key] = p
	}
	return p
}

func (r *Runner) stopSessions() {
	r.sessMu.Lock()
	procs := r.sess
	r.sess = map[string]*proc{}
	r.sessMu.Unlock()
	for _, p := range procs {
		p.mu.Lock()
		p.discard()
		p.mu.Unlock()
	}
}

func (p *proc) unusable() bool {
	if p.cmd == nil || p.stdin == nil || p.stdout == nil || p.busy || p.dropClient {
		return true
	}
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

func (p *proc) start(r *Runner, name, account string) error {
	args := []string{"--json", "--log-level", "off"}
	if account != "" {
		args = append(args, "-a", account)
	}
	args = append(args, "repl")
	var paths []string
	if r.configPaths != nil {
		paths = r.configPaths[name]
	}
	cmd, err := r.Command(context.Background(), name, paths, args...)
	if err != nil {
		return err
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	setProcGroup(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _, _ = io.Copy(io.Discard, stderr) }()
	done := make(chan struct{})
	p.cmd = cmd
	p.stdin = stdin
	p.stdout = bufio.NewReader(stdout)
	p.done = done
	p.dropClient = false
	p.busy = false
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	return nil
}

func (p *proc) discard() {
	cmd := p.cmd
	done := p.done
	stdin := p.stdin
	p.cmd = nil
	p.stdin = nil
	p.stdout = nil
	p.done = nil
	p.dropClient = false
	p.busy = false
	if stdin != nil {
		_ = stdin.Close()
	}
	if cmd != nil {
		killCmd(cmd)
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	}
}

func splitAccount(args []string) (string, []string) {
	if len(args) >= 2 && (args[0] == "-a" || args[0] == "--account") {
		return args[1], append([]string(nil), args[2:]...)
	}
	return "", append([]string(nil), args...)
}

func lineHasBreak(args []string) bool {
	for _, arg := range args {
		if strings.ContainsAny(arg, "\r\n") {
			return true
		}
	}
	return false
}

func shellJoin(args []string) string {
	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = "'" + strings.ReplaceAll(arg, "'", `'\''`) + "'"
	}
	return strings.Join(quoted, " ")
}

func failureText(obj map[string]any) (string, bool) {
	msg, _ := obj["error"].(string)
	code, _ := obj["code"].(string)
	if msg == "" || code == "" {
		return "", false
	}
	return code + ": " + msg, true
}
