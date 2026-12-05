package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveConfigBody(t *testing.T) {
	t.Setenv("MCPAGER_ALLOWED_ORIGINS", " https://app.example , https://other.example ")
	body := "[accounts.work]\ndefault = true\n"
	t.Setenv("MCPAGER_HIMALAYA_CONFIG_TOML", body)
	hideEnv(t, "MCPAGER_HIMALAYA_CONFIG")
	hideEnv(t, "MCPAGER_CALENDULA_CONFIG_TOML")
	hideEnv(t, "MCPAGER_CARDAMUM_CONFIG_TOML")

	dir := t.TempDir()
	cal := filepath.Join(dir, "calendula.toml")
	card := filepath.Join(dir, "cardamum.toml")
	if err := os.WriteFile(cal, []byte("[accounts.work]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(card, []byte("[accounts.work]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MCPAGER_CALENDULA_CONFIG", cal)
	t.Setenv("MCPAGER_CARDAMUM_CONFIG", card)

	cfg, cleanup, err := ResolveRuntime(File{Listen: "127.0.0.1:8080", Path: "/mcp"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	if cfg.Listen != "127.0.0.1:8080" {
		t.Fatalf("listen %s", cfg.Listen)
	}
	if len(cfg.AllowedOrigins) != 2 || cfg.AllowedOrigins[0] != "https://app.example" {
		t.Fatalf("origins %#v", cfg.AllowedOrigins)
	}
	paths := cfg.CLIConfigPaths()
	got, err := os.ReadFile(paths["himalaya"][0])
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != body {
		t.Fatalf("himalaya body %q", got)
	}
	if paths["calendula"][0] != cal || paths["cardamum"][0] != card {
		t.Fatalf("paths %#v", paths)
	}
	info, err := os.Stat(paths["himalaya"][0])
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %o", info.Mode().Perm())
	}
}

func TestResolveRejectsBothConfigForms(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "himalaya.toml")
	if err := os.WriteFile(path, []byte("[accounts.work]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MCPAGER_HIMALAYA_CONFIG", path)
	t.Setenv("MCPAGER_HIMALAYA_CONFIG_TOML", "[accounts.work]\n")
	hideEnv(t, "MCPAGER_CALENDULA_CONFIG")
	hideEnv(t, "MCPAGER_CALENDULA_CONFIG_TOML")
	hideEnv(t, "MCPAGER_CARDAMUM_CONFIG")
	hideEnv(t, "MCPAGER_CARDAMUM_CONFIG_TOML")
	hideEnv(t, "MCPAGER_ALLOWED_ORIGINS")

	_, _, err := ResolveRuntime(File{})
	if err == nil || !strings.Contains(err.Error(), "MCPAGER_HIMALAYA_CONFIG") {
		t.Fatalf("err %v", err)
	}
}

// hideEnv clears key for this test and restores whatever the process had.
func hideEnv(t *testing.T, key string) {
	t.Helper()
	t.Setenv(key, "hidden")
	if err := os.Unsetenv(key); err != nil {
		t.Fatal(err)
	}
}

func TestResolveInstructions(t *testing.T) {
	for _, name := range []string{"MCPAGER_HIMALAYA_CONFIG", "MCPAGER_HIMALAYA_CONFIG_TOML", "MCPAGER_CALENDULA_CONFIG", "MCPAGER_CALENDULA_CONFIG_TOML", "MCPAGER_CARDAMUM_CONFIG", "MCPAGER_CARDAMUM_CONFIG_TOML", "MCPAGER_ALLOWED_ORIGINS"} {
		hideEnv(t, name)
	}
	t.Setenv("MCPAGER_INSTRUCTIONS", "   ")
	cfg, cleanup, err := ResolveRuntime(File{Instructions: "from file"})
	if err != nil {
		t.Fatal(err)
	}
	cleanup()
	if cfg.Instructions != "from file" {
		t.Fatalf("blank env replaced instructions: %q", cfg.Instructions)
	}
	t.Setenv("MCPAGER_INSTRUCTIONS", "Work mail means work.")
	cfg, cleanup, err = ResolveRuntime(File{Instructions: "from file"})
	if err != nil {
		t.Fatal(err)
	}
	cleanup()
	if cfg.Instructions != "Work mail means work." {
		t.Fatalf("instructions = %q", cfg.Instructions)
	}
}
