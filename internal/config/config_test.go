package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadExample(t *testing.T) {
	root := moduleRoot(t)
	cfg, err := Load(filepath.Join(root, "config.example.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Listen != "127.0.0.1:8080" || cfg.Path != "/mcp" {
		t.Fatalf("defaults: %+v", cfg)
	}
	if len(cfg.AllowedOrigins) != 0 {
		t.Fatalf("origins: %#v", cfg.AllowedOrigins)
	}
	paths := cfg.CLIConfigPaths()
	for _, name := range []string{"himalaya", "calendula", "cardamum"} {
		if len(paths[name]) != 0 {
			t.Fatalf("%s config paths: %#v", name, paths[name])
		}
	}
	if len(cfg.AccountDescriptions()) != 0 {
		t.Fatalf("example config sets account descriptions: %#v", cfg.AccountDescriptions())
	}
}

func TestAccountDescriptions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	body := `
listen = "127.0.0.1:9"

[accounts.work]
description = "  Work mail and calendar  "

[accounts.mailonly]
description = "   "

[accounts.ghost]
description = "A token is not this field"
`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	got := cfg.AccountDescriptions()
	if len(got) != 2 || got["work"] != "Work mail and calendar" || got["ghost"] != "A token is not this field" {
		t.Fatalf("%#v", got)
	}
	if _, ok := got["mailonly"]; ok {
		t.Fatalf("blank description was kept: %#v", got)
	}
}

func TestRejectToken(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	body := "listen = \"127.0.0.1:9\"\ntoken = \"secret\"\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("expected token key to be rejected")
	}
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found")
		}
		dir = parent
	}
}
