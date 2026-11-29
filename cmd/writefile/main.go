// Command writefile replaces one file with stdin and leaves it mode 0600.
// Ortie's storage write command pipes the token JSON to this program.
// Stdout stays empty: a storage failure report must not echo that JSON.
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) != 1 || args[0] == "" {
		fmt.Fprintln(stderr, "writefile: usage: writefile PATH")
		return 1
	}
	body, err := io.ReadAll(stdin)
	if err != nil {
		fmt.Fprintf(stderr, "writefile: read stdin: %v\n", err)
		return 1
	}
	if len(body) == 0 {
		fmt.Fprintln(stderr, "writefile: empty input")
		return 1
	}
	if err := writeAtomically(args[0], body); err != nil {
		fmt.Fprintf(stderr, "writefile: %s: %v\n", args[0], err)
		return 1
	}
	return 0
}

func writeAtomically(dest string, body []byte) error {
	dir := filepath.Dir(dest)
	tmp, err := os.CreateTemp(dir, ".writefile-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	done := false
	defer func() {
		if !done {
			_ = os.Remove(tmpName)
		}
	}()
	// CreateTemp is masked by umask. The token file has to be 0600 anyway.
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(body); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, dest); err != nil {
		return err
	}
	done = true
	return os.Chmod(dest, 0o600)
}
