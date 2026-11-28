package cli

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Names are the embedded CLIs, in a stable order.
var Names = []string{"himalaya", "calendula", "cardamum"}

// Runner executes the embedded CLIs. ConfigPaths are repeated -c flags.
type Runner struct {
	dir         string
	bins        map[string]string
	configPaths map[string][]string
	versions    map[string]string
}

// Materialize copies the embedded binaries into a private directory.
func Materialize(configPaths map[string][]string) (*Runner, error) {
	versions, err := lockedVersions()
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "mcpager-clis-")
	if err != nil {
		return nil, err
	}
	r := &Runner{
		dir:         dir,
		bins:        make(map[string]string, len(Names)),
		configPaths: configPaths,
		versions:    versions,
	}
	for _, name := range Names {
		body, err := Binaries.ReadFile("bin/" + name)
		if err != nil {
			r.Cleanup()
			return nil, fmt.Errorf("embedded %s: %w", name, err)
		}
		path := filepath.Join(dir, executable(name))
		if err := os.WriteFile(path, body, 0o755); err != nil {
			r.Cleanup()
			return nil, err
		}
		r.bins[name] = path
	}
	return r, nil
}

// Cleanup removes the extracted binaries.
func (r *Runner) Cleanup() {
	if r != nil && r.dir != "" {
		_ = os.RemoveAll(r.dir)
	}
}

// CheckVersions runs `<cli> --version` and requires the locked tag.
func (r *Runner) CheckVersions(ctx context.Context) error {
	for _, name := range Names {
		out, err := r.output(ctx, name, nil, "--version")
		if err != nil {
			return fmt.Errorf("%s --version: %w\n%s", name, err, out)
		}
		want := name + " " + r.versions[name]
		if !strings.Contains(out, want) {
			return fmt.Errorf("%s --version = %q, want a line containing %q", name, out, want)
		}
	}
	return nil
}

// Command builds a CLI invocation. configPaths, when non-nil, are prepended
// as repeated -c flags. args follow, for example "--json", "-a", "work", "envelope", "list".
func (r *Runner) Command(ctx context.Context, name string, configPaths []string, args ...string) (*exec.Cmd, error) {
	bin, ok := r.bins[name]
	if !ok {
		return nil, fmt.Errorf("unknown cli %q", name)
	}
	var argv []string
	for _, path := range configPaths {
		argv = append(argv, "-c", path)
	}
	argv = append(argv, args...)
	return exec.CommandContext(ctx, bin, argv...), nil
}

func (r *Runner) output(ctx context.Context, name string, configPaths []string, args ...string) (string, error) {
	cmd, err := r.Command(ctx, name, configPaths, args...)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err = cmd.Run()
	return buf.String(), err
}

func executable(name string) string {
	if os.PathSeparator == '\\' {
		return name + ".exe"
	}
	return name
}
