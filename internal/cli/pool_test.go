package cli

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestSessionPool(t *testing.T) {
	script := writeFakeCLI(t)

	t.Run("a slow command does not block the same account", func(t *testing.T) {
		r, paths := newFakeRunner(t, script)
		r.timeout = 3 * time.Second
		ctx := context.Background()
		if _, err := r.RunHimalaya(ctx, []string{"-a", "work", "mailbox", "list"}); err != nil {
			t.Fatal(err)
		}
		errCh := make(chan error, 1)
		go func() {
			_, err := r.RunHimalaya(ctx, []string{"-a", "work", "envelope", "search", "--", "SLOW"})
			errCh <- err
		}()
		waitFor(t, paths.lines, "SLOW")
		start := time.Now()
		if _, err := r.RunHimalaya(ctx, []string{"-a", "work", "envelope", "list"}); err != nil {
			t.Fatal(err)
		}
		if waited := time.Since(start); waited > 700*time.Millisecond {
			t.Fatalf("list waited %s behind the search", waited)
		}
		if err := <-errCh; err != nil {
			t.Fatal(err)
		}
		if pids := readPIDs(t, paths.pids); len(pids) != 2 {
			t.Fatalf("pids = %v, want a second session", pids)
		}
	})

	t.Run("only one session logs in at a time", func(t *testing.T) {
		r, paths := newFakeRunner(t, script)
		r.timeout = 5 * time.Second
		ctx := context.Background()
		errCh := make(chan error, 2)
		for _, q := range []string{"SLOW a", "SLOW b"} {
			go func(q string) {
				_, err := r.RunHimalaya(ctx, []string{"-a", "work", "envelope", "search", "--", q})
				errCh <- err
			}(q)
		}
		for i := 0; i < 2; i++ {
			if err := <-errCh; err != nil {
				t.Fatal(err)
			}
		}
		if pids := readPIDs(t, paths.pids); len(pids) != 1 {
			t.Fatalf("pids = %v, want the second call to reuse the warmed session", pids)
		}
	})

	t.Run("a call that gives up while waiting sends nothing and kills nothing", func(t *testing.T) {
		r, paths := newFakeRunner(t, script)
		r.timeout = 3 * time.Second
		ctx := context.Background()
		go func() { _, _ = r.RunKept(ctx, "calendula", []string{"-a", "work", "event", "list", "--", "SLOW"}) }()
		waitFor(t, paths.lines, "SLOW")
		qctx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
		defer cancel()
		_, err := r.RunKept(qctx, "calendula", []string{"-a", "work", "event", "delete", "--", "99"})
		if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "nothing was sent") {
			t.Fatalf("err = %v", err)
		}
		time.Sleep(1200 * time.Millisecond)
		if _, err := r.RunKept(ctx, "calendula", []string{"-a", "work", "calendar", "list"}); err != nil {
			t.Fatal(err)
		}
		if got := countSub(readLines(t, paths.lines), "delete"); got != 0 {
			t.Fatalf("delete was sent %d times", got)
		}
		if pids := readPIDs(t, paths.pids); len(pids) != 1 || !pidAlive(pids[0]) {
			t.Fatalf("pids = %v, want the session kept", pids)
		}
	})

	t.Run("the deadline counts time spent waiting", func(t *testing.T) {
		r, paths := newFakeRunner(t, script)
		r.timeout = 1500 * time.Millisecond
		ctx := context.Background()
		go func() { _, _ = r.RunKept(ctx, "calendula", []string{"-a", "work", "event", "list", "--", "SLOW a"}) }()
		waitFor(t, paths.lines, "SLOW a")
		start := time.Now()
		_, err := r.RunKept(ctx, "calendula", []string{"-a", "work", "event", "list", "--", "SLOW b"})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err = %v after %s", err, time.Since(start))
		}
		if took := time.Since(start); took > 1800*time.Millisecond {
			t.Fatalf("queued call took %s", took)
		}
	})

	t.Run("an idle session is replaced before use", func(t *testing.T) {
		r, paths := newFakeRunner(t, script)
		ctx := context.Background()
		list := []string{"-a", "work", "mailbox", "list"}
		if _, err := r.RunHimalaya(ctx, list); err != nil {
			t.Fatal(err)
		}
		pl := r.pool("himalaya", "work")
		pl.mu.Lock()
		for _, p := range pl.every {
			p.lastUsed = time.Now().Add(-idleRecycle - time.Second)
		}
		pl.mu.Unlock()
		sctx, st := WithStats(ctx)
		if _, err := r.RunHimalaya(sctx, []string{"-a", "work", "envelope", "list"}); err != nil {
			t.Fatal(err)
		}
		pids := readPIDs(t, paths.pids)
		if len(pids) != 2 || pidAlive(pids[0]) || !pidAlive(pids[1]) {
			t.Fatalf("pids = %v", pids)
		}
		if snap := st.Snapshot(); snap.Cold != 1 {
			t.Fatalf("stats = %+v", snap)
		}
	})

	t.Run("a read is sent again when its session dies", func(t *testing.T) {
		r, paths := newFakeRunner(t, script)
		ctx, st := WithStats(context.Background())
		obj, err := r.RunHimalaya(ctx, []string{"-a", "work", "envelope", "list", "--", "DIEONCE"})
		if err != nil {
			t.Fatal(err)
		}
		if obj["envelopes"] == nil {
			t.Fatalf("obj = %#v", obj)
		}
		if got := countSub(readLines(t, paths.lines), "DIEONCE"); got != 2 {
			t.Fatalf("read was sent %d times", got)
		}
		if snap := st.Snapshot(); snap.Retries != 1 || snap.Cold != 2 {
			t.Fatalf("stats = %+v", snap)
		}
	})

	t.Run("a write is not sent again and explains the end", func(t *testing.T) {
		r, paths := newFakeRunner(t, script)
		_, err := r.RunHimalaya(context.Background(), []string{"-a", "work", "message", "delete", "--", "DIEONCE"})
		if err == nil || !strings.Contains(err.Error(), "connection reset by peer") || !strings.Contains(err.Error(), "check before retrying") {
			t.Fatalf("err = %v", err)
		}
		if got := countSub(readLines(t, paths.lines), "DIEONCE"); got != 1 {
			t.Fatalf("write was sent %d times", got)
		}
	})

	t.Run("stats record time waiting", func(t *testing.T) {
		r, paths := newFakeRunner(t, script)
		r.timeout = 3 * time.Second
		ctx := context.Background()
		go func() { _, _ = r.RunKept(ctx, "calendula", []string{"-a", "work", "event", "list", "--", "SLOW"}) }()
		waitFor(t, paths.lines, "SLOW")
		sctx, st := WithStats(ctx)
		if _, err := r.RunKept(sctx, "calendula", []string{"-a", "work", "calendar", "list"}); err != nil {
			t.Fatal(err)
		}
		if snap := st.Snapshot(); snap.Wait < 500*time.Millisecond || snap.Cold != 0 {
			t.Fatalf("stats = %+v", snap)
		}
	})

	t.Run("a partial one-shot result is a result", func(t *testing.T) {
		r, _ := newFakeRunner(t, script)
		obj, err := r.RunJSON(context.Background(), "cardamum", "-a", "work", "card", "list", "--", "PARTIAL")
		if err != nil {
			t.Fatal(err)
		}
		if errs, _ := obj["errors"].([]any); len(errs) != 1 {
			t.Fatalf("obj = %#v", obj)
		}
	})
}

func TestIsRead(t *testing.T) {
	for _, tc := range []struct {
		name string
		line []string
		want bool
	}{
		{"himalaya", []string{"envelope", "list"}, true},
		{"himalaya", []string{"message", "read", "--", "1"}, true},
		{"himalaya", []string{"message", "read", "--seen", "--", "1"}, false},
		{"himalaya", []string{"message", "delete", "--", "1"}, false},
		{"himalaya", []string{"flag", "add", "--flag=seen", "--", "1"}, false},
		{"calendula", []string{"event", "read", "--", "1"}, true},
		{"calendula", []string{"event", "update", "--", "1"}, false},
		{"cardamum", []string{"card", "update", "--", "1"}, false},
	} {
		if got := isRead(tc.name, tc.line); got != tc.want {
			t.Errorf("isRead(%s %v) = %v", tc.name, tc.line, got)
		}
	}
	r := &Runner{}
	if got := r.limitFor("himalaya", []string{"envelope", "search", "--", "x"}); got != commandTimeout {
		t.Errorf("search limit = %s", got)
	}
	if got := r.limitFor("himalaya", []string{"envelope", "list"}); got != readTimeout {
		t.Errorf("list limit = %s", got)
	}
}

func TestSessionErrors(t *testing.T) {
	script := writeFakeCLI(t)

	t.Run("an error with no code is an error and is not cached", func(t *testing.T) {
		r, paths := newFakeRunner(t, script)
		ctx := context.Background()
		list := []string{"-a", "work", "mailbox", "list", "--", "NETFAIL"}
		for i := 0; i < 2; i++ {
			obj, err := r.RunHimalaya(ctx, list)
			if err == nil {
				t.Fatalf("connection error returned as a result: %#v", obj)
			}
			if !strings.Contains(err.Error(), "connect 1.2.3.4:993: Connection refused") || strings.Contains(err.Error(), "frames") {
				t.Fatalf("err = %v", err)
			}
		}
		if got := countSub(readLines(t, paths.lines), "NETFAIL"); got != 2 {
			t.Fatalf("NETFAIL sent %d times, want no cache", got)
		}
		if pids := readPIDs(t, paths.pids); len(pids) != 2 {
			t.Fatalf("pids = %v, want the failed session replaced", pids)
		}
	})

	t.Run("an argument error keeps the session", func(t *testing.T) {
		r, paths := newFakeRunner(t, script)
		ctx := context.Background()
		_, err := r.RunHimalaya(ctx, []string{"-a", "work", "message", "read", "--", "NOTFOUND"})
		if err == nil || !strings.Contains(err.Error(), "message-not-found") || strings.Contains(err.Error(), "retry") {
			t.Fatalf("err = %v", err)
		}
		if _, err := r.RunHimalaya(ctx, []string{"-a", "work", "envelope", "list"}); err != nil {
			t.Fatal(err)
		}
		if pids := readPIDs(t, paths.pids); len(pids) != 1 {
			t.Fatalf("pids = %v, want one session", pids)
		}
	})

	t.Run("a connection error on a reused session retries a read", func(t *testing.T) {
		r, paths := newFakeRunner(t, script)
		ctx := context.Background()
		if _, err := r.RunHimalaya(ctx, []string{"-a", "work", "mailbox", "list"}); err != nil {
			t.Fatal(err)
		}
		sctx, st := WithStats(ctx)
		if _, err := r.RunHimalaya(sctx, []string{"-a", "work", "envelope", "list", "--", "NETONCE"}); err != nil {
			t.Fatal(err)
		}
		if got := countSub(readLines(t, paths.lines), "NETONCE"); got != 2 {
			t.Fatalf("NETONCE sent %d times", got)
		}
		if snap := st.Snapshot(); snap.Retries != 1 {
			t.Fatalf("stats = %+v", snap)
		}
	})

	t.Run("a connection error whose retry is held back says a retry is safe", func(t *testing.T) {
		r, paths := newFakeRunner(t, script)
		ctx := context.Background()
		if _, err := r.RunHimalaya(ctx, []string{"-a", "work", "mailbox", "list"}); err != nil {
			t.Fatal(err)
		}
		pl := r.pool("himalaya", "work")
		pl.mu.Lock()
		pl.warming = true // another session of this account is logging in
		pl.mu.Unlock()
		short, cancel := context.WithTimeout(ctx, 400*time.Millisecond)
		defer cancel()
		_, err := r.RunHimalaya(short, []string{"-a", "work", "envelope", "list", "--", "NETONCE"})
		if err == nil || !strings.Contains(err.Error(), "Connection reset by peer") ||
			!strings.Contains(err.Error(), "safe to retry") || strings.Contains(err.Error(), "nothing was sent") {
			t.Fatalf("err = %v, want the first attempt's error with a retry hint", err)
		}
		if got := countSub(readLines(t, paths.lines), "NETONCE"); got != 1 {
			t.Fatalf("NETONCE sent %d times, want the retry held back", got)
		}
	})

	t.Run("a connection error on a new session is not retried", func(t *testing.T) {
		r, paths := newFakeRunner(t, script)
		_, err := r.RunHimalaya(context.Background(), []string{"-a", "work", "envelope", "list", "--", "NETFAIL"})
		if err == nil || !strings.Contains(err.Error(), "safe to retry") {
			t.Fatalf("err = %v, want a read's retry hint", err)
		}
		if got := countSub(readLines(t, paths.lines), "NETFAIL"); got != 1 {
			t.Fatalf("NETFAIL sent %d times", got)
		}
	})

	t.Run("a connection error on a write is not retried", func(t *testing.T) {
		r, paths := newFakeRunner(t, script)
		ctx := context.Background()
		if _, err := r.RunHimalaya(ctx, []string{"-a", "work", "mailbox", "list"}); err != nil {
			t.Fatal(err)
		}
		_, err := r.RunHimalaya(ctx, []string{"-a", "work", "message", "delete", "--", "NETONCE"})
		if err == nil || !strings.Contains(err.Error(), "check before retrying") {
			t.Fatalf("err = %v, want a write's retry hint", err)
		}
		if got := countSub(readLines(t, paths.lines), "NETONCE"); got != 1 {
			t.Fatalf("delete sent %d times", got)
		}
	})

	t.Run("a one-shot connection error says whether a retry is safe", func(t *testing.T) {
		r, _ := newFakeRunner(t, script)
		_, err := r.RunJSON(context.Background(), "cardamum", "-a", "work", "card", "list", "--", "NETFAIL")
		if err == nil || !strings.Contains(err.Error(), "contacts: connect 1.2.3.4:443") || !strings.Contains(err.Error(), "safe to retry") {
			t.Fatalf("err = %v", err)
		}
		_, err = r.RunJSON(context.Background(), "cardamum", "-a", "work", "card", "update", "--", "NETFAIL")
		if err == nil || !strings.Contains(err.Error(), "check before retrying") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("a send runs as its own process", func(t *testing.T) {
		r, paths := newFakeRunner(t, script)
		ctx := context.Background()
		if _, err := r.RunHimalaya(ctx, []string{"-a", "work", "message", "reply", "--send", "--body=hi", "--", "1"}); err != nil {
			t.Fatal(err)
		}
		if got := countSub(readLines(t, paths.lines), "reply"); got != 0 {
			t.Fatalf("send went through a session")
		}
		if got := countSub(readLines(t, paths.argv), "reply"); got != 1 {
			t.Fatalf("argv = %v", readLines(t, paths.argv))
		}
	})

	t.Run("idle sessions are reaped", func(t *testing.T) {
		r, paths := newFakeRunner(t, script)
		ctx := context.Background()
		if _, err := r.RunHimalaya(ctx, []string{"-a", "work", "mailbox", "list"}); err != nil {
			t.Fatal(err)
		}
		r.reapIdle(time.Now())
		pids := readPIDs(t, paths.pids)
		if len(pids) != 1 || !pidAlive(pids[0]) {
			t.Fatalf("fresh session reaped: %v", pids)
		}
		r.reapIdle(time.Now().Add(idleRecycle + time.Second))
		if pidAlive(pids[0]) {
			t.Fatal("idle session still running")
		}
		if _, err := r.RunHimalaya(ctx, []string{"-a", "work", "envelope", "list"}); err != nil {
			t.Fatal(err)
		}
	})
}

// A restart inside a call, such as a read retry, logs in like any new
// session, so it waits while another session of the account is logging in.
func TestRestartWaitsForLogin(t *testing.T) {
	script := writeFakeCLI(t)
	r, paths := newFakeRunner(t, script)
	ctx := context.Background()
	if _, err := r.RunHimalaya(ctx, []string{"-a", "work", "mailbox", "list"}); err != nil {
		t.Fatal(err)
	}
	pl := r.pool("himalaya", "work")
	pl.mu.Lock()
	pl.warming = true // another session of this account is logging in
	pl.mu.Unlock()

	short, cancel := context.WithTimeout(ctx, 400*time.Millisecond)
	defer cancel()
	_, err := r.RunHimalaya(short, []string{"-a", "work", "envelope", "list", "--", "DIEONCE"})
	// The first attempt was sent and its session died, so the call reports
	// that, with its stderr, and not that nothing was sent.
	if err == nil || strings.Contains(err.Error(), "nothing was sent") ||
		!strings.Contains(err.Error(), "session ended") || !strings.Contains(err.Error(), "connection reset by peer") ||
		!strings.Contains(err.Error(), "safe to retry") {
		t.Fatalf("err = %v, want the first attempt's error", err)
	}
	if got := countSub(readLines(t, paths.lines), "DIEONCE"); got != 1 {
		t.Fatalf("DIEONCE sent %d times, want the retry held back", got)
	}
	if pids := readPIDs(t, paths.pids); len(pids) != 1 {
		t.Fatalf("pids = %v, want no second login", pids)
	}

	pl.mu.Lock()
	pl.warming = false
	if pl.wake != nil {
		close(pl.wake)
		pl.wake = nil
	}
	pl.mu.Unlock()
	if _, err := r.RunHimalaya(ctx, []string{"-a", "work", "envelope", "list", "--", "DIEONCE"}); err != nil {
		t.Fatal(err)
	}
	pl.mu.Lock()
	defer pl.mu.Unlock()
	if pl.warming {
		t.Fatal("login token not released")
	}
}

func TestUnsentWriteKeepsCache(t *testing.T) {
	script := writeFakeCLI(t)
	r, paths := newFakeRunner(t, script)
	ctx := context.Background()
	list := []string{"-a", "work", "envelope", "list", "--mailbox=INBOX"}
	if _, err := r.RunHimalaya(ctx, list); err != nil {
		t.Fatal(err)
	}
	pl := r.pool("himalaya", "work")
	pl.mu.Lock()
	pl.warming = true // another session is logging in
	for _, p := range pl.every {
		p.lastUsed = time.Now().Add(-idleRecycle - time.Second) // and none is warm
	}
	pl.mu.Unlock()
	short, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	_, err := r.RunHimalaya(short, []string{"-a", "work", "message", "delete", "--mailbox=INBOX", "--", "42"})
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "nothing was sent") {
		t.Fatalf("err = %v", err)
	}
	if _, err := r.RunHimalaya(ctx, list); err != nil {
		t.Fatal(err)
	}
	lines := readLines(t, paths.lines)
	if countSub(lines, "delete") != 0 || countSub(lines, "envelope") != 1 {
		t.Fatalf("lines = %v, want the unsent delete to keep the cached list", lines)
	}
}
