package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestSupervisedSessions(t *testing.T) {
	script := writeFakeCLI(t)

	t.Run("cache hit", func(t *testing.T) {
		r, paths := newFakeRunner(t, script)
		ctx := context.Background()
		list := []string{"-a", "work", "envelope", "list", "--mailbox=INBOX", "--page=1"}
		if _, err := r.RunHimalaya(ctx, list); err != nil {
			t.Fatal(err)
		}
		if _, err := r.RunHimalaya(ctx, list); err != nil {
			t.Fatal(err)
		}
		if got := readLines(t, paths.lines); len(got) != 1 {
			t.Fatalf("commands = %v", got)
		}
		if pids := readPIDs(t, paths.pids); len(pids) != 1 {
			t.Fatalf("pids = %v", pids)
		}
	})

	t.Run("search key includes query and sort", func(t *testing.T) {
		r, paths := newFakeRunner(t, script)
		ctx := context.Background()
		newest := []string{"-a", "work", "envelope", "search", "--sort=newest-first", "--page=1", "--", "from:ada subject:hi"}
		oldest := []string{"-a", "work", "envelope", "search", "--sort=oldest-first", "--page=1", "--", "from:ada subject:hi"}
		for _, args := range [][]string{newest, newest, oldest} {
			if _, err := r.RunHimalaya(ctx, args); err != nil {
				t.Fatal(err)
			}
		}
		lines := readLines(t, paths.lines)
		if len(lines) != 2 {
			t.Fatalf("commands = %v", lines)
		}
		if !strings.Contains(lines[0], "from:ada subject:hi") || !strings.Contains(lines[0], "--sort=newest-first") {
			t.Fatalf("line = %s", lines[0])
		}
	})

	t.Run("seen flag bypasses the cache", func(t *testing.T) {
		r, paths := newFakeRunner(t, script)
		ctx := context.Background()
		read := []string{"-a", "work", "message", "read", "--mailbox=INBOX", "--", "42"}
		seen := []string{"-a", "work", "message", "read", "--mailbox=INBOX", "--seen", "--", "42"}
		first, err := r.RunHimalaya(ctx, read)
		if err != nil {
			t.Fatal(err)
		}
		first["attachments"] = []any{map[string]any{"data": "QQ=="}}
		second, err := r.RunHimalaya(ctx, read)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := second["attachments"]; ok {
			t.Fatalf("cached attachment bytes: %#v", second)
		}
		if _, err := r.RunHimalaya(ctx, seen); err != nil {
			t.Fatal(err)
		}
		if _, err := r.RunHimalaya(ctx, read); err != nil {
			t.Fatal(err)
		}
		if got := readLines(t, paths.lines); len(got) != 3 {
			t.Fatalf("commands = %v, want read, seen, read", got)
		}
	})

	t.Run("write drops the list and the read", func(t *testing.T) {
		r, paths := newFakeRunner(t, script)
		ctx := context.Background()
		list := []string{"-a", "work", "envelope", "list", "--mailbox=INBOX"}
		read := []string{"-a", "work", "message", "read", "--mailbox=INBOX", "--", "42"}
		del := []string{"-a", "work", "message", "delete", "--mailbox=INBOX", "--", "42"}
		for _, args := range [][]string{list, list, read, read, del, list, read} {
			if _, err := r.RunHimalaya(ctx, args); err != nil {
				t.Fatal(err)
			}
		}
		if got := readLines(t, paths.lines); len(got) != 5 {
			t.Fatalf("commands = %v, want list, read, delete, list, read", got)
		}
	})

	t.Run("folder create drops the folder cache", func(t *testing.T) {
		r, paths := newFakeRunner(t, script)
		ctx := context.Background()
		folders := []string{"-a", "work", "mailbox", "list"}
		list := []string{"-a", "work", "envelope", "list"}
		create := []string{"-a", "work", "mailbox", "create", "--", "Foo"}
		for _, args := range [][]string{folders, folders, list, list, create, folders, list} {
			if _, err := r.RunHimalaya(ctx, args); err != nil {
				t.Fatal(err)
			}
		}
		var folderN, listN int
		for _, line := range readLines(t, paths.lines) {
			switch {
			case strings.Contains(line, "mailbox"):
				folderN++
			case strings.Contains(line, "envelope"):
				listN++
			}
		}
		if folderN != 3 || listN != 1 {
			t.Fatalf("folder commands = %d, list commands = %d", folderN, listN)
		}
	})

	t.Run("errors are not cached", func(t *testing.T) {
		r, paths := newFakeRunner(t, script)
		ctx := context.Background()
		args := []string{"-a", "work", "envelope", "list", "--", "ITEMERR"}
		for range 2 {
			obj, err := r.RunHimalaya(ctx, args)
			if err != nil {
				t.Fatal(err)
			}
			if errs, _ := obj["errors"].([]any); len(errs) == 0 {
				t.Fatalf("errors: %#v", obj)
			}
		}
		if got := readLines(t, paths.lines); len(got) != 2 {
			t.Fatalf("commands = %v", got)
		}
		if pids := readPIDs(t, paths.pids); len(pids) != 1 || !pidAlive(pids[0]) {
			t.Fatalf("pids = %v", pids)
		}
	})

	t.Run("dropped client starts a new process", func(t *testing.T) {
		r, paths := newFakeRunner(t, script)
		ctx := context.Background()
		check := []string{"-a", "work", "account", "check"}
		fail := []string{"-a", "work", "envelope", "list", "--", "FAIL"}
		if _, err := r.RunHimalaya(ctx, check); err != nil {
			t.Fatal(err)
		}
		_, err := r.RunHimalaya(ctx, fail)
		if err == nil || !strings.Contains(err.Error(), "auth") {
			t.Fatalf("fail = %v", err)
		}
		if _, err := r.RunHimalaya(ctx, check); err != nil {
			t.Fatal(err)
		}
		pids := readPIDs(t, paths.pids)
		if len(pids) != 2 || pids[0] == pids[1] {
			t.Fatalf("pids = %v", pids)
		}
		if pidAlive(pids[0]) || !pidAlive(pids[1]) {
			t.Fatalf("old alive=%v new alive=%v", pidAlive(pids[0]), pidAlive(pids[1]))
		}
		var fails int
		for _, line := range readLines(t, paths.lines) {
			if strings.Contains(line, "FAIL") {
				fails++
			}
		}
		if fails != 1 {
			t.Fatalf("FAIL was sent %d times", fails)
		}
	})

	t.Run("deadline kills the process", func(t *testing.T) {
		r, paths := newFakeRunner(t, script)
		r.timeout = 200 * time.Millisecond
		ctx := context.Background()
		_, err := r.RunHimalaya(ctx, []string{"-a", "work", "envelope", "search", "--", "HANG"})
		if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "no answer within") || !strings.Contains(err.Error(), "safe to retry") {
			t.Fatalf("err = %v", err)
		}
		pids := readPIDs(t, paths.pids)
		if len(pids) != 1 || pidAlive(pids[0]) {
			t.Fatalf("pids = %v alive=%v", pids, len(pids) == 1 && pidAlive(pids[0]))
		}
		if _, err := r.RunHimalaya(ctx, []string{"-a", "work", "envelope", "list"}); err != nil {
			t.Fatal(err)
		}
		pids = readPIDs(t, paths.pids)
		if len(pids) != 2 || pids[0] == pids[1] || !pidAlive(pids[1]) {
			t.Fatalf("pids = %v", pids)
		}
		var hangs int
		for _, line := range readLines(t, paths.lines) {
			if strings.Contains(line, "HANG") {
				hangs++
			}
		}
		if hangs != 1 {
			t.Fatalf("HANG was sent %d times", hangs)
		}
	})

	t.Run("cancel kills the process", func(t *testing.T) {
		r, paths := newFakeRunner(t, script)
		r.timeout = 3 * time.Second
		ctx, cancel := context.WithCancel(context.Background())
		errCh := make(chan error, 1)
		go func() {
			_, err := r.RunHimalaya(ctx, []string{"-a", "work", "envelope", "search", "--", "HANG"})
			errCh <- err
		}()
		waitFor(t, paths.lines, "HANG")
		cancel()
		select {
		case err := <-errCh:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("err = %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("cancel did not return")
		}
		pids := readPIDs(t, paths.pids)
		if len(pids) != 1 || pidAlive(pids[0]) {
			t.Fatalf("pids = %v", pids)
		}
		if _, err := r.RunHimalaya(context.Background(), []string{"-a", "work", "envelope", "list"}); err != nil {
			t.Fatal(err)
		}
		pids = readPIDs(t, paths.pids)
		if len(pids) != 2 || pids[0] == pids[1] || pidAlive(pids[0]) || !pidAlive(pids[1]) {
			t.Fatalf("pids = %v", pids)
		}
	})

	t.Run("accounts run in parallel", func(t *testing.T) {
		r, paths := newFakeRunner(t, script)
		r.timeout = 3 * time.Second
		ctx := context.Background()
		errCh := make(chan error, 1)
		go func() {
			_, err := r.RunHimalaya(ctx, []string{"-a", "slow", "envelope", "list", "--", "SLOW"})
			errCh <- err
		}()
		waitFor(t, paths.lines, "SLOW")
		start := time.Now()
		if _, err := r.RunHimalaya(ctx, []string{"-a", "fast", "envelope", "list"}); err != nil {
			t.Fatal(err)
		}
		if waited := time.Since(start); waited > 600*time.Millisecond {
			t.Fatalf("fast account waited %s", waited)
		}
		select {
		case err := <-errCh:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("slow account did not finish")
		}
	})

	t.Run("newline argument stays one-shot", func(t *testing.T) {
		r, paths := newFakeRunner(t, script)
		ctx := context.Background()
		list := []string{"-a", "work", "envelope", "list"}
		if _, err := r.RunHimalaya(ctx, list); err != nil {
			t.Fatal(err)
		}
		_, err := r.RunHimalaya(ctx, []string{"-a", "work", "message", "compose", "--send", "--body=hello\nthere"})
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range readLines(t, paths.argv) {
			if strings.Contains(line, "hello") && strings.Contains(line, "repl") {
				t.Fatalf("multiline body started a repl: %s", line)
			}
		}
		if _, err := r.RunHimalaya(ctx, list); err != nil {
			t.Fatal(err)
		}
		var lists int
		for _, line := range readLines(t, paths.lines) {
			if strings.Contains(line, "envelope") {
				lists++
			}
		}
		if lists != 2 {
			t.Fatalf("list commands = %d, want the send to drop the cache", lists)
		}
	})

	t.Run("session argv selects the account", func(t *testing.T) {
		r, paths := newFakeRunner(t, script)
		cfg := filepath.Join(t.TempDir(), "himalaya.toml")
		if err := os.WriteFile(cfg, []byte("# test\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		r.configPaths = map[string][]string{"himalaya": {cfg}}
		if _, err := r.RunHimalaya(context.Background(), []string{"-a", "work", "mailbox", "list"}); err != nil {
			t.Fatal(err)
		}
		argv := strings.Join(readLines(t, paths.argv), "\n")
		for _, want := range []string{"-c " + cfg, "-a work", "--json", "repl"} {
			if !strings.Contains(argv, want) {
				t.Fatalf("argv %q missing %q", argv, want)
			}
		}
	})

	t.Run("calendula reuses a supervised session", func(t *testing.T) {
		r, paths := newFakeRunner(t, script)
		ctx := context.Background()
		list := []string{"-a", "work", "calendar", "list"}
		if _, err := r.RunKept(ctx, "calendula", list); err != nil {
			t.Fatal(err)
		}
		if _, err := r.RunKept(ctx, "calendula", list); err != nil {
			t.Fatal(err)
		}
		if _, err := r.RunKept(ctx, "calendula", []string{"-a", "work", "event", "list", "--", "FAIL"}); err == nil {
			t.Fatal("expected a failure")
		}
		if _, err := r.RunKept(ctx, "calendula", list); err != nil {
			t.Fatal(err)
		}
		pids := readPIDs(t, paths.pids)
		if len(pids) != 2 || pidAlive(pids[0]) || !pidAlive(pids[1]) {
			t.Fatalf("pids = %v", pids)
		}
		if got := readLines(t, paths.lines); len(got) != 4 {
			t.Fatalf("commands = %v", got)
		}
	})

	t.Run("cardamum stays one-shot", func(t *testing.T) {
		r, paths := newFakeRunner(t, script)
		r.timeout = 200 * time.Millisecond
		_, err := r.RunJSON(context.Background(), "cardamum", "card", "list", "HANG")
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err = %v", err)
		}
		pids := readPIDs(t, paths.pids)
		if len(pids) != 1 || pidAlive(pids[0]) {
			t.Fatalf("pids = %v", pids)
		}
		for _, line := range readLines(t, paths.argv) {
			if strings.Contains(line, "repl") {
				t.Fatalf("cardamum started a repl: %s", line)
			}
		}
	})

	t.Run("killed write drops cached mail", func(t *testing.T) {
		r, paths := newFakeRunner(t, script)
		r.timeout = 200 * time.Millisecond
		ctx := context.Background()
		list := []string{"-a", "work", "envelope", "list", "--mailbox=INBOX"}
		if _, err := r.RunHimalaya(ctx, list); err != nil {
			t.Fatal(err)
		}
		_, err := r.RunHimalaya(ctx, []string{"-a", "work", "message", "delete", "--mailbox=INBOX", "--", "HANG"})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err = %v", err)
		}
		if _, err := r.RunHimalaya(ctx, list); err != nil {
			t.Fatal(err)
		}
		if got := countSub(readLines(t, paths.lines), "envelope"); got != 2 {
			t.Fatalf("list commands = %d, want the killed delete to drop the cache", got)
		}
	})

	t.Run("canceled write drops cached mail", func(t *testing.T) {
		r, paths := newFakeRunner(t, script)
		r.timeout = 3 * time.Second
		ctx := context.Background()
		list := []string{"-a", "work", "envelope", "list", "--mailbox=INBOX"}
		if _, err := r.RunHimalaya(ctx, list); err != nil {
			t.Fatal(err)
		}
		delCtx, cancel := context.WithCancel(ctx)
		errCh := make(chan error, 1)
		go func() {
			_, err := r.RunHimalaya(delCtx, []string{"-a", "work", "message", "delete", "--mailbox=INBOX", "--", "id\nHANG"})
			errCh <- err
		}()
		waitForPIDs(t, paths.pids, 2)
		cancel()
		select {
		case err := <-errCh:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("err = %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("canceled write did not return")
		}
		if _, err := r.RunHimalaya(ctx, list); err != nil {
			t.Fatal(err)
		}
		if got := countSub(readLines(t, paths.lines), "envelope"); got != 2 {
			t.Fatalf("list commands = %d, want the canceled delete to drop the cache", got)
		}
	})

	t.Run("finished one-shot is not a timeout", func(t *testing.T) {
		r, _ := newFakeRunner(t, script)
		ctx, cancel := context.WithCancel(context.Background())
		r.afterWait = cancel
		obj, err := r.RunHimalaya(ctx, []string{"-a", "work", "message", "compose", "--send", "--body=hello\nthere"})
		if err != nil {
			t.Fatalf("finished send returned %v", err)
		}
		if obj["ok"] != true {
			t.Fatalf("result = %#v", obj)
		}
	})

	t.Run("list started before a send is not cached after it", func(t *testing.T) {
		r, paths := newFakeRunner(t, script)
		ctx := context.Background()
		list := []string{"-a", "work", "envelope", "list", "--", "SLOW"}
		errCh := make(chan error, 1)
		go func() {
			_, err := r.RunHimalaya(ctx, list)
			errCh <- err
		}()
		waitFor(t, paths.lines, "SLOW")
		if _, err := r.RunHimalaya(ctx, []string{"-a", "work", "message", "compose", "--send", "--body=hello\nthere"}); err != nil {
			t.Fatal(err)
		}
		if err := <-errCh; err != nil {
			t.Fatal(err)
		}
		if _, err := r.RunHimalaya(ctx, list); err != nil {
			t.Fatal(err)
		}
		if got := countSub(readLines(t, paths.lines), "SLOW"); got != 2 {
			t.Fatalf("slow lists = %d, want the pre-send page dropped", got)
		}
	})
}

func TestCommandOutputKeepsExitZero(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	obj, err := commandOutput(ctx, "himalaya", time.Second, false, nil, []byte(`{"sent":true}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if obj["sent"] != true {
		t.Fatalf("result = %#v", obj)
	}

	dead, stop := context.WithTimeout(context.Background(), time.Nanosecond)
	defer stop()
	time.Sleep(time.Millisecond)
	_, err = commandOutput(dead, "himalaya", time.Second, false, errors.New("signal: killed"), []byte(`{"sent":true}`), nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("killed process = %v", err)
	}
}

type fakePaths struct {
	argv  string
	pids  string
	lines string
}

func newFakeRunner(t *testing.T, script string) (*Runner, fakePaths) {
	t.Helper()
	dir := t.TempDir()
	paths := fakePaths{
		argv:  filepath.Join(dir, "argv"),
		pids:  filepath.Join(dir, "pids"),
		lines: filepath.Join(dir, "lines"),
	}
	t.Setenv("MCPAGER_FAKE_ARGV", paths.argv)
	t.Setenv("MCPAGER_FAKE_PIDS", paths.pids)
	t.Setenv("MCPAGER_FAKE_LINES", paths.lines)
	r := &Runner{
		bins: map[string]string{
			"himalaya":  script,
			"calendula": script,
			"cardamum":  script,
		},
	}
	t.Cleanup(r.Cleanup)
	return r, paths
}

func writeFakeCLI(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fake-cli")
	body := `#!/usr/bin/env python3
import os, sys, time

def append(path, text):
    with open(path, "a", encoding="utf-8") as fh:
        fh.write(text + "\n")
        fh.flush()

append(os.environ["MCPAGER_FAKE_PIDS"], str(os.getpid()))
append(os.environ["MCPAGER_FAKE_ARGV"], " ".join(sys.argv[1:]))
repl = "repl" in sys.argv[1:]

def emit(obj):
    sys.stdout.write(obj + "\n")
    sys.stdout.flush()

if not repl:
    blob = " ".join(sys.argv[1:])
    if "HANG" in blob:
        time.sleep(30)
    if "PARTIAL" in blob:
        emit('{"envelopes":[{"id":"1"}],"errors":[{"code":"message-not-found","error":"gone"}]}')
        raise SystemExit(3)
    if "NETFAIL" in blob:
        emit('{"code":null,"error":"connect 1.2.3.4:443","sources":["Connection refused (os error 111)"]}')
        raise SystemExit(1)
    emit('{"ok":true,"errors":[]}')
    raise SystemExit(0)

died = os.environ["MCPAGER_FAKE_LINES"] + ".died"

for raw in sys.stdin:
    line = raw.rstrip("\n")
    append(os.environ["MCPAGER_FAKE_LINES"], line)
    if "HANG" in line:
        time.sleep(30)
        emit('{"ok":true,"errors":[]}')
    elif "SLOW" in line:
        time.sleep(1.0)
        emit('{"ok":true,"errors":[]}')
    elif "DIEONCE" in line and not os.path.exists(died):
        open(died, "w").close()
        sys.stderr.write("noise\nconnection reset by peer\n")
        sys.stderr.flush()
        raise SystemExit(1)
    elif "NETONCE" in line and not os.path.exists(died + ".net"):
        open(died + ".net", "w").close()
        emit('{"code":null,"error":"read 1.2.3.4:993","sources":["Connection reset by peer (os error 104)"],"backtrace":"0: secret frames"}')
    elif "NETFAIL" in line:
        emit('{"code":null,"error":"connect 1.2.3.4:993","sources":["Connection refused (os error 111)"],"backtrace":"0: secret frames"}')
    elif "NOTFOUND" in line:
        emit('{"code":"message-not-found","error":"no message 9 in INBOX"}')
    elif "FAIL" in line:
        emit('{"code":"auth","error":"denied"}')
    elif "ITEMERR" in line:
        emit('{"envelopes":[],"errors":[{"code":"x","error":"bad"}]}')
    else:
        emit('{"envelopes":[{"id":"1"}],"errors":[],"id":"1","text":"body"}')
`
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func readLines(t *testing.T, path string) []string {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatal(err)
	}
	text := strings.TrimSpace(string(body))
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

func readPIDs(t *testing.T, path string) []int {
	t.Helper()
	var out []int
	for _, line := range readLines(t, path) {
		n, err := strconv.Atoi(strings.TrimSpace(line))
		if err != nil {
			t.Fatalf("pid %q: %v", line, err)
		}
		out = append(out, n)
	}
	return out
}

func pidAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil
}

func countSub(lines []string, sub string) int {
	n := 0
	for _, line := range lines {
		if strings.Contains(line, sub) {
			n++
		}
	}
	return n
}

func waitForPIDs(t *testing.T, path string, n int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(readPIDs(t, path)) >= n {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %d processes, have %v", n, readPIDs(t, path))
}

func waitFor(t *testing.T, path, sub string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(strings.Join(readLines(t, path), "\n"), sub) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %q", sub)
}
