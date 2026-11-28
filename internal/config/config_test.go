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
