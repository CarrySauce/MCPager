// Command writefile writes stdin to the path in argv and sets mode 0600.
// Ortie runs it as an argv array, so the image has no shell.
package main

import (
	"io"
	"os"
)

func main() {
	if len(os.Args) != 2 || os.Args[1] == "" {
		os.Exit(2)
	}
	data, err := io.ReadAll(os.Stdin)
	if err != nil {
		os.Exit(1)
	}
	path := os.Args[1]
	if err := os.WriteFile(path, data, 0o600); err != nil {
		os.Exit(1)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		os.Exit(1)
	}
}
