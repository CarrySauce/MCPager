package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// ResolveRuntime applies process environment on top of a loaded file.
//
// PORT, when set, replaces listen with 0.0.0.0:$PORT.
// MCPAGER_ALLOWED_ORIGINS, when set to a non-empty comma-separated list,
// replaces allowed_origins.
//
// Each CLI config is one path. MCPAGER_HIMALAYA_CONFIG (and the calendula
// and cardamum names) replaces that CLI's [cli.*.config] list. The matching
// MCPAGER_*_CONFIG_TOML variable is the file body: it is written to a private
// file and that path is used. Setting both the path and the body is an error.
// When neither is set, the paths from the config file are kept, and an empty
// list leaves the CLI's own search.
//
// The returned function removes files created for *_CONFIG_TOML.
func ResolveRuntime(cfg File) (File, func(), error) {
	noop := func() {}
	if port := os.Getenv("PORT"); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return File{}, noop, fmt.Errorf("PORT must be a TCP port between 1 and 65535")
		}
		cfg.Listen = "0.0.0.0:" + port
	}
	if raw, ok := os.LookupEnv("MCPAGER_ALLOWED_ORIGINS"); ok && strings.TrimSpace(raw) != "" {
		var origins []string
		for _, part := range strings.Split(raw, ",") {
			part = strings.TrimSpace(part)
			if part != "" {
				origins = append(origins, part)
			}
		}
		cfg.AllowedOrigins = origins
	}

	dir, err := applyCLIEnv(&cfg)
	if err != nil {
		if dir != "" {
			_ = os.RemoveAll(dir)
		}
		return File{}, noop, err
	}
	if dir == "" {
		return cfg, noop, nil
	}
	return cfg, func() { _ = os.RemoveAll(dir) }, nil
}

type cliEnv struct {
	name    string
	pathVar string
	bodyVar string
	apply   func(*File, []string)
}

func cliEnvVars() []cliEnv {
	return []cliEnv{
		{
			name: "himalaya", pathVar: "MCPAGER_HIMALAYA_CONFIG", bodyVar: "MCPAGER_HIMALAYA_CONFIG_TOML",
			apply: func(f *File, paths []string) { f.CLI.Himalaya.Config = paths },
		},
		{
			name: "calendula", pathVar: "MCPAGER_CALENDULA_CONFIG", bodyVar: "MCPAGER_CALENDULA_CONFIG_TOML",
			apply: func(f *File, paths []string) { f.CLI.Calendula.Config = paths },
		},
		{
			name: "cardamum", pathVar: "MCPAGER_CARDAMUM_CONFIG", bodyVar: "MCPAGER_CARDAMUM_CONFIG_TOML",
			apply: func(f *File, paths []string) { f.CLI.Cardamum.Config = paths },
		},
	}
}

func applyCLIEnv(cfg *File) (string, error) {
	var dir string
	for _, spec := range cliEnvVars() {
		path := os.Getenv(spec.pathVar)
		body, bodySet := os.LookupEnv(spec.bodyVar)
		if path != "" && bodySet {
			return dir, fmt.Errorf("set only one of %s and %s", spec.pathVar, spec.bodyVar)
		}
		if path != "" {
			info, err := os.Stat(path)
			if err != nil {
				return dir, fmt.Errorf("%s: %w", spec.pathVar, err)
			}
			if info.IsDir() {
				return dir, fmt.Errorf("%s is a directory, want the %s config.toml file", spec.pathVar, spec.name)
			}
			spec.apply(cfg, []string{path})
			continue
		}
		if !bodySet {
			continue
		}
		if strings.TrimSpace(body) == "" {
			return dir, fmt.Errorf("%s is empty", spec.bodyVar)
		}
		if dir == "" {
			var err error
			dir, err = os.MkdirTemp("", "mcpager-cli-config-")
			if err != nil {
				return "", err
			}
		}
		dest := filepath.Join(dir, spec.name+".toml")
		if err := os.WriteFile(dest, []byte(body), 0o600); err != nil {
			return dir, err
		}
		spec.apply(cfg, []string{dest})
	}
	return dir, nil
}
