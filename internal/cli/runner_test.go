package cli

import (
	"context"
	"os"
	"path/filepath"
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
