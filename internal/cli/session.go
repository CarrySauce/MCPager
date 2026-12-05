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
// --json and the account already selected. Each account has a small pool of
// them: mail up to mailSessions, calendar one. A call takes a free session
// from the pool, waiting for one with the call's own deadline, so a call that
// gives up while it waits has sent nothing and kills nothing.
//
// Before a command is written the process must be running, the previous
// answer must have been read in full, the previous command must not have
// dropped the client, and the session must have run a command within
// idleRecycle. A session idle longer than that is replaced, because a NAT,
// a container network, or the server may have dropped its connection without
// telling either end. A dead process, a dropped client, or a command still in
// progress is killed and replaced. A command is never written into a session
// that failed that check, and never written once the call's context is done.
//
// Only one session of an account starts at a time (warming): its first
// command logs in, and a second login in parallel could race a token refresh.
// That holds for every start, including a restart inside a call.
//
// The call's deadline starts when it arrives, before it waits for a session.
// A call still running at the deadline kills that process and returns.
// A killed write is not sent again. A read whose process ended without an
// answer is sent once more on a new process, inside the same deadline.

const (
	mailSessions = 3
	idleRecycle  = 4 * time.Minute
	stderrTail   = 4096
)

func poolSize(name string) int {
	if name == "himalaya" {
		return mailSessions
	}
	return 1
}

type proc struct {
	mu         sync.Mutex
	cmd        *exec.Cmd
	stdin      io.WriteCloser
	stdout     *bufio.Reader
	stderr     *tailBuffer
	done       chan struct{}
	dropClient bool
	busy       bool
	// used is set once a command on this process answered without error.
	used     bool
	lastUsed time.Time
	// warming is pool bookkeeping, guarded by pool.mu.
	warming bool
}

type pool struct {
	max     int
	mu      sync.Mutex
	every   []*proc
	free    []*proc
	warming bool
	wake    chan struct{}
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
	limit := r.limitFor(name, line)
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	return r.runSession(ctx, name, account, line, limit, nil)
}

// RunHimalaya runs one mail command on one of the account's supervised
// repls and applies the in-memory mail cache. Calendar commands use RunKept.
// Contacts and account lists use RunJSON.
//
// The cache generation, read before the command starts, decides whether a
// result may be stored: a list that started before a write cannot be stored
// after that write drops the cache, whichever session each ran on. A write
// that is killed or canceled drops the cache too: the server may already
// have committed it.
func (r *Runner) RunHimalaya(ctx context.Context, args []string) (map[string]any, error) {
	account, line := splitAccount(args)
	if obj, ok := r.lookupMail(account, line); ok {
		return obj, nil
	}
	seen := r.mailGen(account)
	var (
		obj map[string]any
		err error
	)
	if lineHasBreak(line) || sendsMail(line) {
		obj, err = r.RunJSON(ctx, "himalaya", args...)
	} else {
		limit := r.limitFor("himalaya", line)
		sctx, cancel := context.WithTimeout(ctx, limit)
		defer cancel()
		obj, err = r.runSession(sctx, "himalaya", account, line, limit, func() (map[string]any, bool) {
			return r.lookupMail(account, line)
		})
	}
	if err != nil {
		// A write killed after it was sent may have been committed; one
		// that was never written changed nothing.
		if commandKilled(err) && !notSent(err) {
			r.dropIfWrite(account, line)
		}
		return nil, err
	}
	r.rememberMail(account, line, obj, seen)
	return obj, nil
}

// sendsMail reports a compose, reply, or forward with --send. A send runs
// as its own process, so it always opens fresh connections: a session kept
// for reads keeps its IMAP connection warm, but any SMTP connection it opened
// for an earlier send could have been closed by the server since, and a send
// that fails that way is a write the server may not retry.
func sendsMail(line []string) bool {
	cmd, sub := verb(line)
	if cmd != "message" || !hasFlag(line, "send") {
		return false
	}
	return sub == "compose" || sub == "reply" || sub == "forward"
}

// reapIdle kills every free session idle for idleRecycle, so a burst that
// grew the pool does not hold server connections open for hours. A session
// handed out meanwhile is checked again under its own lock.
func (r *Runner) reapIdle(now time.Time) {
	r.sessMu.Lock()
	pools := make([]*pool, 0, len(r.pools))
	for _, pl := range r.pools {
		pools = append(pools, pl)
	}
	r.sessMu.Unlock()
	for _, pl := range pools {
		pl.mu.Lock()
		var idle []*proc
		for _, p := range pl.free {
			if p.cmd != nil && now.Sub(p.lastUsed) >= idleRecycle {
				idle = append(idle, p)
			}
		}
		pl.mu.Unlock()
		for _, p := range idle {
			p.mu.Lock()
			if p.cmd != nil && !p.busy && now.Sub(p.lastUsed) >= idleRecycle {
				p.discard()
			}
			p.mu.Unlock()
		}
	}
}

func (r *Runner) reapLoop(stop <-chan struct{}) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return
		case now := <-tick.C:
			r.reapIdle(now)
		}
	}
}

// runSession takes a session from the account's pool and runs line on it.
// cached, when set, is checked again once a session is held, so a call that
// waited behind the same read returns that read's stored answer.
func (r *Runner) runSession(ctx context.Context, name, account string, line []string, limit time.Duration, cached func() (map[string]any, bool)) (map[string]any, error) {
	if name == "ortie" {
		return nil, fmt.Errorf("ortie is not a tool")
	}
	st := StatsFrom(ctx)
	pl := r.pool(name, account)
	start := time.Now()
	p, err := pl.acquire(ctx)
	st.addWait(time.Since(start))
	if err != nil {
		return nil, waitError(ctx, name, limit, err)
	}
	defer pl.release(p)
	if cached != nil {
		if obj, ok := cached(); ok {
			return obj, nil
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	read := isRead(name, line)
	obj, retry, err := r.execKept(ctx, pl, p, name, account, line, limit, read)
	if retry && read && ctx.Err() == nil {
		st.addRetry()
		first := err
		obj, _, err = r.execKept(ctx, pl, p, name, account, line, limit, read)
		// A retry that ended before it was written, waiting for the login
		// token or the deadline, says nothing about this call: the first
		// attempt was sent and failed, and its error explains why.
		if err != nil && notSent(err) {
			return nil, first
		}
	}
	return obj, err
}

// execKept writes one line to p and reads one answer. retry reports that
// the process ended without an answer, which a read may send again.
//
// Every start takes the account's login token first (beginWarm), whether p
// came from acquire as a cold session or was handed out warm and has to be
// restarted: a read retry, or a process that died after acquire chose it.
func (r *Runner) execKept(ctx context.Context, pl *pool, p *proc, name, account string, line []string, limit time.Duration, read bool) (map[string]any, bool, error) {
	st := StatsFrom(ctx)
	now := time.Now()
	if p.unusable() || now.Sub(p.lastUsed) >= idleRecycle {
		p.discard()
	}
	if p.cmd == nil {
		if err := ctx.Err(); err != nil {
			return nil, false, waitError(ctx, name, limit, err)
		}
		waitStart := time.Now()
		err := pl.beginWarm(ctx, p)
		st.addWait(time.Since(waitStart))
		if err != nil {
			return nil, false, waitError(ctx, name, limit, err)
		}
		if err := p.start(r, name, account); err != nil {
			return nil, false, fmt.Errorf("%s: could not start the session: %w", domainOf(name), err)
		}
		st.addCold()
	} else if p.used {
		st.noteIdle(now.Sub(p.lastUsed))
	}
	if p.unusable() {
		p.discard()
		return nil, false, fmt.Errorf("%s: session is not ready", domainOf(name))
	}
	if err := ctx.Err(); err != nil {
		return nil, false, waitError(ctx, name, limit, err)
	}

	p.busy = true
	if _, err := io.WriteString(p.stdin, shellJoin(line)+"\n"); err != nil {
		tail := p.stderr
		p.discard()
		return nil, true, sessionEnded(name, read, tail.last())
	}

	reader := p.stdout
	readCh := make(chan readResult, 1)
	go func() {
		buf, err := reader.ReadBytes('\n')
		readCh <- readResult{buf: buf, err: err}
	}()

	select {
	case <-ctx.Done():
		p.discard()
		return nil, false, killedError(ctx, name, limit, read)
	case res := <-readCh:
		p.busy = false
		if res.err != nil {
			tail := p.stderr
			p.discard()
			return nil, true, sessionEnded(name, read, tail.last())
		}
		raw := bytes.TrimSpace(res.buf)
		var obj map[string]any
		if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
			tail := p.stderr
			p.discard()
			return nil, true, sessionEnded(name, read, tail.last())
		}
		reused := p.used
		p.lastUsed = time.Now()
		if text, ok := failureText(obj); ok {
			err := fmt.Errorf("%s: %s", domainOf(name), text)
			if argumentCodes[failureCode(obj)] {
				p.used = true
				return nil, false, err
			}
			// A connection error on a session that worked before is most
			// likely a connection that went stale: a read may try once more
			// on a new process. On a new session it is the server's answer.
			p.dropClient = true
			return nil, reused && failureCode(obj) == "", err
		}
		p.used = true
		return obj, false, nil
	}
}

type readResult struct {
	buf []byte
	err error
}

func (r *Runner) pool(name, account string) *pool {
	r.sessMu.Lock()
	defer r.sessMu.Unlock()
	if r.pools == nil {
		r.pools = map[string]*pool{}
	}
	key := name + "\x00" + account
	pl := r.pools[key]
	if pl == nil {
		pl = &pool{max: poolSize(name)}
		r.pools[key] = pl
	}
	return pl
}

func (r *Runner) stopSessions() {
	r.sessMu.Lock()
	pools := r.pools
	r.pools = map[string]*pool{}
	r.sessMu.Unlock()
	for _, pl := range pools {
		pl.mu.Lock()
		procs := append([]*proc(nil), pl.every...)
		pl.mu.Unlock()
		for _, p := range procs {
			p.mu.Lock()
			p.discard()
			p.mu.Unlock()
		}
	}
}

// acquire returns a free session, preferring the most recently used warm
// one. With none, it takes a cold one (free, dead, idle too long, or new up
// to max) when no other session of this account is warming. Otherwise it
// waits until a session is released or ctx ends.
func (pl *pool) acquire(ctx context.Context) (*proc, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		pl.mu.Lock()
		now := time.Now()
		for i := len(pl.free) - 1; i >= 0; i-- {
			p := pl.free[i]
			if p.warm(now) {
				pl.free = append(pl.free[:i], pl.free[i+1:]...)
				pl.mu.Unlock()
				return p, nil
			}
		}
		if !pl.warming {
			var p *proc
			if n := len(pl.free); n > 0 {
				p = pl.free[n-1]
				pl.free = pl.free[:n-1]
			} else if len(pl.every) < pl.max {
				p = &proc{}
				pl.every = append(pl.every, p)
			}
			if p != nil {
				pl.warming = true
				p.warming = true
				pl.mu.Unlock()
				return p, nil
			}
		}
		if pl.wake == nil {
			pl.wake = make(chan struct{})
		}
		wake := pl.wake
		pl.mu.Unlock()
		select {
		case <-wake:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// beginWarm gives p the account's login token, waiting while another
// session holds it. A p that already holds it (taken cold by acquire) passes
// straight through. release returns the token.
func (pl *pool) beginWarm(ctx context.Context, p *proc) error {
	for {
		pl.mu.Lock()
		if p.warming {
			pl.mu.Unlock()
			return nil
		}
		if !pl.warming {
			pl.warming = true
			p.warming = true
			pl.mu.Unlock()
			return nil
		}
		if pl.wake == nil {
			pl.wake = make(chan struct{})
		}
		wake := pl.wake
		pl.mu.Unlock()
		select {
		case <-wake:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (pl *pool) release(p *proc) {
	pl.mu.Lock()
	defer pl.mu.Unlock()
	if p.warming {
		p.warming = false
		pl.warming = false
	}
	pl.free = append(pl.free, p)
	if pl.wake != nil {
		close(pl.wake)
		pl.wake = nil
	}
}

// warm reports a session that answered a command recently and can take
// another without starting or logging in.
func (p *proc) warm(now time.Time) bool {
	return p.used && !p.unusable() && now.Sub(p.lastUsed) < idleRecycle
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
	// Wait copies stderr into tail and returns once that copy ends.
	// WaitDelay bounds it when a killed child still holds the pipe.
	tail := &tailBuffer{}
	cmd.Stderr = tail
	cmd.WaitDelay = 2 * time.Second
	setProcGroup(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan struct{})
	p.cmd = cmd
	p.stdin = stdin
	p.stdout = bufio.NewReader(stdout)
	p.stderr = tail
	p.done = done
	p.dropClient = false
	p.busy = false
	p.used = false
	p.lastUsed = time.Now()
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	return nil
}

// discard kills the process and waits briefly for it, so stderr is copied
// before a caller reads the tail it kept.
func (p *proc) discard() {
	cmd := p.cmd
	done := p.done
	stdin := p.stdin
	p.cmd = nil
	p.stdin = nil
	p.stdout = nil
	p.stderr = nil
	p.done = nil
	p.dropClient = false
	p.busy = false
	p.used = false
	if stdin != nil {
		_ = stdin.Close()
	}
	if cmd != nil {
		killCmd(cmd)
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
	}
}

// tailBuffer keeps the last stderrTail bytes a session wrote to stderr.
// Its last line explains a session that ended. It is returned to the
// caller in that error and never logged.
type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tailBuffer) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, b...)
	if len(t.buf) > stderrTail {
		t.buf = append([]byte(nil), t.buf[len(t.buf)-stderrTail:]...)
	}
	return len(b), nil
}

func (t *tailBuffer) last() string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	text := strings.TrimSpace(string(t.buf))
	t.mu.Unlock()
	if i := strings.LastIndexByte(text, '\n'); i >= 0 {
		text = strings.TrimSpace(text[i+1:])
	}
	text = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, text)
	const max = 300
	if len(text) > max {
		text = text[:max] + "..."
	}
	return text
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

// failureText reads a CLI error object: any object with a non-empty error
// string, whether or not it has a code. A connection failure prints
// {"code":null,"error":"connect ...","sources":[...],"backtrace":"..."}, so a
// check that needs a code would return it as a result and cache it. The text
// is the code when set, the error, and its sources. The backtrace is dropped.
func failureText(obj map[string]any) (string, bool) {
	msg, _ := obj["error"].(string)
	if strings.TrimSpace(msg) == "" {
		return "", false
	}
	text := msg
	if sources, ok := obj["sources"].([]any); ok {
		for _, src := range sources {
			if s, ok := src.(string); ok && s != "" && !strings.Contains(text, s) {
				text += ": " + s
			}
		}
	}
	if code := failureCode(obj); code != "" {
		text = code + ": " + text
	}
	return text, true
}

func failureCode(obj map[string]any) string {
	code, _ := obj["code"].(string)
	return code
}

// argumentCodes are CLI error codes about the request, not the connection:
// the session that answered them is still good and is kept. Any other error,
// above all one with no code (a connection or protocol failure), drops the
// session's client so the next command starts a new process.
var argumentCodes = map[string]bool{
	"message-not-found":     true,
	"mailbox-not-found":     true,
	"mailbox-duplicate":     true,
	"message-too-complex":   true,
	"attachment-too-large":  true,
	"attachment-invalid":    true,
	"search-invalid":        true,
	"search-unsupported":    true,
	"query-refused":         true,
	"capability-missing":    true,
	"page-token-invalid":    true,
	"recipient-refused":     true,
	"confirmation-required": true,
	"stdin-taken":           true,
	"flag-invalid":          true,
	"tag-refused":           true,
	"item-duplicate":        true,
	"row-not-found":         true,
	"thread-not-found":      true,
	"identity-not-found":    true,
	"submission-not-found":  true,
}
