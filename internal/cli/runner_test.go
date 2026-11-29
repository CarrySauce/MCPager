package cli

import (
	"bytes"
	"context"
	"debug/elf"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestEmbeddedCLIsMatchLock(t *testing.T) {
	runner, err := Materialize(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(runner.Cleanup)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := runner.CheckVersions(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestRunJSONReadsAccountList(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "himalaya.toml")
	body := "[accounts.work]\ndefault = true\nmaildir.root = " + strconv.Quote(dir) + "\nmaildir.layout = \"fs\"\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	runner, err := Materialize(map[string][]string{"himalaya": {path}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(runner.Cleanup)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	obj, err := runner.RunJSON(ctx, "himalaya", "account", "list")
	if err != nil {
		t.Fatal(err)
	}
	rows, _ := obj["accounts"].([]any)
	if len(rows) != 1 {
		t.Fatalf("accounts: %#v", obj)
	}
	row := rows[0].(map[string]any)
	if row["name"] != "work" || row["default"] != true {
		t.Fatalf("row: %#v", row)
	}

	_, err = runner.RunJSON(ctx, "himalaya", "-a", "missing", "envelope", "list")
	if err == nil || !strings.Contains(err.Error(), "account-missing") {
		t.Fatalf("missing account: %v", err)
	}
}

func TestCalendulaBinaryIncludesGCal(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "calendula.toml")
	body := "[accounts.test]\ndefault = true\ngcal.auth.token.command = [\"true\"]\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	runner, err := Materialize(map[string][]string{"calendula": {path}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(runner.Cleanup)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd, err := runner.Command(ctx, "calendula", nil, "--version")
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(string(out), "calendula v1.0.0") || !strings.Contains(string(out), "+gcal") {
		t.Fatalf("version = %q, want calendula v1.0.0 built with gcal", out)
	}

	obj, err := runner.RunJSON(ctx, "calendula", "account", "list")
	if err != nil {
		t.Fatal(err)
	}
	rows, _ := obj["accounts"].([]any)
	if len(rows) != 1 {
		t.Fatalf("accounts: %#v", obj)
	}
	row := rows[0].(map[string]any)
	backends, _ := row["backends"].([]any)
	if len(backends) != 1 || backends[0] != "gcal" {
		t.Fatalf("backends: %#v", row)
	}
	notBuilt, _ := row["notBuilt"].([]any)
	if len(notBuilt) != 0 {
		t.Fatalf("notBuilt: %#v", row)
	}
}

func TestCalendulaRunsPinnedOrtie(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "calendula.toml")
	// --version exits 0 and prints no access token. A missing PATH entry
	// fails earlier, as "Spawn secret command".
	body := "[accounts.test]\ndefault = true\ngcal.auth.token.command = [\"ortie\", \"--version\"]\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	runner, err := Materialize(map[string][]string{"calendula": {path}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(runner.Cleanup)

	// The token command runs locally. The following Calendar API call stays
	// on the machine: a closed proxy, so the version text is not sent out.
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("https_proxy", "http://127.0.0.1:1")
	t.Setenv("ALL_PROXY", "http://127.0.0.1:1")
	t.Setenv("all_proxy", "http://127.0.0.1:1")

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_, err = runner.RunJSON(ctx, "calendula", "calendar", "list")
	if err == nil {
		t.Fatal("calendar list succeeded without a Google token")
	}
	msg := err.Error()
	// The token command has to succeed before calendula opens the proxy.
	// A missing ortie fails earlier with "Spawn secret command".
	if !strings.Contains(msg, "connect http proxy 127.0.0.1:1") {
		t.Fatalf("calendula did not run ortie: %s", msg)
	}
	if strings.Contains(msg, "ortie v") || strings.Contains(msg, "+rustls-ring") {
		t.Fatalf("ortie stdout leaked: %s", msg)
	}
}

func TestTokenHelpersSitBesideCLIs(t *testing.T) {
	runner, err := Materialize(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(runner.Cleanup)

	for _, name := range append(append([]string{}, Names...), Helpers...) {
		info, err := os.Stat(filepath.Join(runner.dir, executable(name)))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if info.Mode().Perm()&0o111 == 0 {
			t.Fatalf("%s is not executable: %o", name, info.Mode().Perm())
		}
	}
	if _, ok := runner.bins["cat"]; ok {
		t.Fatal("cat is recorded as a CLI")
	}
	if _, ok := runner.bins["writefile"]; ok {
		t.Fatal("writefile is recorded as a CLI")
	}

	if runtime.GOOS == "linux" {
		for _, name := range Helpers {
			f, err := elf.Open(filepath.Join(runner.dir, name))
			if err != nil {
				t.Fatal(err)
			}
			libs, err := f.ImportedLibraries()
			f.Close()
			if err != nil {
				t.Fatal(err)
			}
			if len(libs) != 0 {
				t.Fatalf("%s dynamically links %v", name, libs)
			}
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err = runner.RunJSON(ctx, "cat")
	if err == nil || err.Error() != `unknown cli "cat"` {
		t.Fatalf("cat as a tool: %v", err)
	}
	_, err = runner.RunJSON(ctx, "writefile")
	if err == nil || err.Error() != `unknown cli "writefile"` {
		t.Fatalf("writefile as a tool: %v", err)
	}
}

func TestEmbeddedHelpersRoundTrip(t *testing.T) {
	runner, err := Materialize(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(runner.Cleanup)

	dir := t.TempDir()
	path := filepath.Join(dir, "stored")
	body := []byte("fixture-body\x00more")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	write := exec.CommandContext(ctx, filepath.Join(runner.dir, executable("writefile")), path)
	write.Stdin = bytes.NewReader(body)
	var writeOut, writeErr bytes.Buffer
	write.Stdout = &writeOut
	write.Stderr = &writeErr
	if err := write.Run(); err != nil {
		t.Fatalf("writefile: %v stderr %q", err, writeErr.String())
	}
	if writeOut.Len() != 0 || writeErr.Len() != 0 {
		t.Fatalf("writefile stdout %q stderr %q", writeOut.Bytes(), writeErr.Bytes())
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o", info.Mode().Perm())
	}

	cat := exec.CommandContext(ctx, filepath.Join(runner.dir, executable("cat")), path)
	var catOut, catErr bytes.Buffer
	cat.Stdout = &catOut
	cat.Stderr = &catErr
	if err := cat.Run(); err != nil {
		t.Fatalf("cat: %v stderr %q", err, catErr.String())
	}
	if !bytes.Equal(catOut.Bytes(), body) {
		t.Fatalf("cat stdout = %q", catOut.Bytes())
	}
	if catErr.Len() != 0 {
		t.Fatalf("cat stderr = %q", catErr.String())
	}
}

func TestCalendulaSpawnsCat(t *testing.T) {
	dir := t.TempDir()
	tokenPath := filepath.Join(dir, "fixture.token")
	const marker = "fixture-not-a-token"
	if err := os.WriteFile(tokenPath, []byte(marker), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "calendula.toml")
	body := "[accounts.test]\ndefault = true\ngcal.auth.token.command = [\"cat\", " + strconv.Quote(tokenPath) + "]\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	runner, err := Materialize(map[string][]string{"calendula": {path}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(runner.Cleanup)

	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("https_proxy", "http://127.0.0.1:1")
	t.Setenv("ALL_PROXY", "http://127.0.0.1:1")
	t.Setenv("all_proxy", "http://127.0.0.1:1")

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_, err = runner.RunJSON(ctx, "calendula", "calendar", "list")
	if err == nil {
		t.Fatal("calendar list succeeded")
	}
	msg := err.Error()
	if strings.Contains(msg, "Spawn secret command") || strings.Contains(msg, "No such file or directory") {
		t.Fatalf("calendula did not run cat: %s", msg)
	}
	if strings.Contains(msg, marker) {
		t.Fatalf("cat stdout leaked: %s", msg)
	}
}

func TestOrtieStorageCommandRunsCat(t *testing.T) {
	dir := t.TempDir()
	tokenPath := filepath.Join(dir, "fixture.token")
	const marker = "not-json"
	if err := os.WriteFile(tokenPath, []byte(marker), 0o600); err != nil {
		t.Fatal(err)
	}
	configHome := filepath.Join(dir, "xdg")
	ortieDir := filepath.Join(configHome, "ortie")
	if err := os.MkdirAll(ortieDir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := "[accounts.fixture]\ndefault = true\nclient-id = \"example\"\nstorage.read.command = [\"cat\", " + strconv.Quote(tokenPath) + "]\nstorage.write.command = [\"writefile\", " + strconv.Quote(tokenPath) + "]\n"
	if err := os.WriteFile(filepath.Join(ortieDir, "config.toml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", configHome)
	t.Setenv("HOME", dir)

	runner, err := Materialize(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(runner.Cleanup)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd, err := runner.Command(ctx, "ortie", nil, "--log-level", "off", "-a", "fixture", "token", "show")
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	if err == nil {
		t.Fatalf("token show succeeded: stdout %q stderr %q", stdout.String(), stderr.String())
	}
	combined := stdout.String() + stderr.String()
	if strings.Contains(combined, "Spawn command to read") || strings.Contains(combined, "No such file or directory") {
		t.Fatalf("ortie did not run cat: %s", combined)
	}
	if strings.Contains(stdout.String(), marker) {
		t.Fatalf("storage stdout leaked: %q", stdout.String())
	}
}

func TestOrtieIsNotATool(t *testing.T) {
	runner, err := Materialize(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(runner.Cleanup)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, args := range [][]string{
		{"token", "show"},
		{"mcp"},
		{"--version"},
	} {
		obj, err := runner.RunJSON(ctx, "ortie", args...)
		if err == nil || obj != nil {
			t.Fatalf("ortie %v returned %#v, %v", args, obj, err)
		}
		if err.Error() != "ortie is not a tool" {
			t.Fatalf("ortie %v: %v", args, err)
		}
	}
}
