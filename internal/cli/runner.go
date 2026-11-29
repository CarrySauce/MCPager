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
// ortie is extracted beside the others so a CLI can exec it by name.
// It is not a tool. RunJSON refuses it.
var Names = []string{"himalaya", "calendula", "cardamum", "ortie"}

// Helpers are static programs extracted into the same directory as Names.
// cat copies a file to stdout. writefile replaces a file with stdin at
// mode 0600 and prints nothing. Ortie runs them by those names for token
// storage. They are not CLIs, not version-checked, and not tools.
var Helpers = []string{"cat", "writefile"}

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
		if err := r.extract(name, true); err != nil {
			r.Cleanup()
			return nil, err
		}
	}
	for _, name := range Helpers {
		if err := r.extract(name, false); err != nil {
			r.Cleanup()
			return nil, err
		}
	}
	return r, nil
}

func (r *Runner) extract(name string, record bool) error {
	body, err := Binaries.ReadFile("bin/" + name)
	if err != nil {
		return fmt.Errorf("embedded %s: %w", name, err)
	}
	path := filepath.Join(r.dir, executable(name))
	if err := os.WriteFile(path, body, 0o755); err != nil {
		return err
	}
	if record {
		r.bins[name] = path
	}
	return nil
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
	cmd := exec.CommandContext(ctx, bin, argv...)
	// The directory of pinned binaries is first on PATH. Calendula runs
	// `ortie` by that name, and Ortie runs `cat` and `writefile` the same
	// way. An absolute path would not match those argv arrays.
	cmd.Env = r.commandEnv()
	return cmd, nil
}

// commandEnv is the process environment with this runner's bin directory
// ahead of PATH, so the pinned ortie, cat, and writefile win over any
// other copy.
func (r *Runner) commandEnv() []string {
	prefix := r.dir + string(os.PathListSeparator)
	env := os.Environ()
	out := make([]string, 0, len(env))
	found := false
	for _, entry := range env {
		key, val, ok := strings.Cut(entry, "=")
		if ok && strings.EqualFold(key, "PATH") {
			out = append(out, key+"="+prefix+val)
			found = true
			continue
		}
		out = append(out, entry)
	}
	if !found {
		out = append(out, "PATH="+r.dir)
	}
	return out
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
