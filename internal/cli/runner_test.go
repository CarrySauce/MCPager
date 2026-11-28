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
