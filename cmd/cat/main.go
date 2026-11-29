// Command cat copies files to stdout. The image has no coreutils and no
// shell, and Ortie's storage read command is an argv array, so this
// binary is the program named cat.
package main

import (
	"fmt"
	"io"
	"os"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		args = []string{"-"}
	}
	status := 0
	for _, name := range args {
		if err := copyOne(name, stdin, stdout); err != nil {
			fmt.Fprintf(stderr, "cat: %s: %v\n", name, err)
			status = 1
		}
	}
	return status
}

func copyOne(name string, stdin io.Reader, stdout io.Writer) error {
	if name == "-" {
		_, err := io.Copy(stdout, stdin)
		return err
	}
	f, err := os.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(stdout, f)
	return err
}
