// Command cat writes the named files, or stdin, to stdout.
// Ortie runs it as an argv array, so the image has no shell.
package main

import (
	"io"
	"os"
)

func main() {
	if len(os.Args) == 1 {
		if _, err := io.Copy(os.Stdout, os.Stdin); err != nil {
			os.Exit(1)
		}
		return
	}
	for _, path := range os.Args[1:] {
		f, err := os.Open(path)
		if err != nil {
			os.Exit(1)
		}
		_, err = io.Copy(os.Stdout, f)
		f.Close()
		if err != nil {
			os.Exit(1)
		}
	}
}
