package config

import (
	"fmt"
	"os"
	"strings"

	"github.com/BurntSushi/toml"
)

// File is the on-disk MCPager config. It never carries the bearer token.
type File struct {
	Listen         string    `toml:"listen"`
	Path           string    `toml:"path"`
	AllowedOrigins []string  `toml:"allowed_origins"`
	CLI            CLIConfig `toml:"cli"`
}

// CLIConfig holds optional -c paths for each wrapped CLI.
type CLIConfig struct {
	Himalaya  CLI `toml:"himalaya"`
	Calendula CLI `toml:"calendula"`
	Cardamum  CLI `toml:"cardamum"`
}

// CLI is one wrapped binary's extra config files.
type CLI struct {
	Config []string `toml:"config"`
}

// Load reads path when it is set. An empty path uses defaults.
func Load(path string) (File, error) {
	cfg := File{
		Listen: "127.0.0.1:8080",
		Path:   "/mcp",
	}
	if path == "" {
		return cfg, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return File{}, err
	}
	if err := rejectToken(raw); err != nil {
		return File{}, err
	}
	if _, err := toml.Decode(string(raw), &cfg); err != nil {
		return File{}, err
	}
	if cfg.Listen == "" {
		cfg.Listen = "127.0.0.1:8080"
	}
	if cfg.Path == "" {
		cfg.Path = "/mcp"
	}
	if !strings.HasPrefix(cfg.Path, "/") {
		return File{}, fmt.Errorf("path must start with /")
	}
	return cfg, nil
}

// CLIConfigPaths is the -c list for each CLI, in join-key order.
func (f File) CLIConfigPaths() map[string][]string {
	return map[string][]string{
		"himalaya":  append([]string(nil), f.CLI.Himalaya.Config...),
		"calendula": append([]string(nil), f.CLI.Calendula.Config...),
		"cardamum":  append([]string(nil), f.CLI.Cardamum.Config...),
	}
}

func rejectToken(raw []byte) error {
	for _, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		key, _, ok := strings.Cut(trimmed, "=")
		if !ok {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(key), "token") {
			return fmt.Errorf("config must not contain a token; set MCPAGER_TOKEN")
		}
	}
	return nil
}
