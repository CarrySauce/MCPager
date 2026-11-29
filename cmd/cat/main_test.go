package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCatCopiesFileBytes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "body")
	body := []byte("fixture-body\x00more")
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{path}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d stderr %q", code, stderr.String())
	}
	if !bytes.Equal(stdout.Bytes(), body) {
		t.Fatalf("stdout = %q", stdout.Bytes())
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestCatConcatenatesAndReadsStdin(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a")
	b := filepath.Join(dir, "b")
	if err := os.WriteFile(a, []byte("A"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b, []byte("B"), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{a, "-", b}, strings.NewReader("S"), &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d stderr %q", code, stderr.String())
	}
	if stdout.String() != "ASB" {
		t.Fatalf("stdout = %q", stdout.String())
	}
}

func TestCatMissingFileWritesNoBody(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing")
	var stdout, stderr bytes.Buffer
	if code := run([]string{missing}, strings.NewReader("stdin-body"), &stdout, &stderr); code == 0 {
		t.Fatal("missing file exited 0")
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout = %q", stdout.Bytes())
	}
	if !strings.Contains(stderr.String(), "missing") || strings.Contains(stderr.String(), "stdin-body") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}
