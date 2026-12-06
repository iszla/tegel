//go:build unix

package scaffold_test

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iszla/tegel/cmd/tegel/scaffold"
)

// noisyGo puts a go on PATH that chatters on stderr, as go mod tidy does
// while it resolves modules, and then runs the real go.
func noisyGo(t *testing.T) {
	t.Helper()
	real, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go on PATH")
	}
	bin := t.TempDir()
	script := "#!/bin/sh\necho 'go: finding module for package noise' >&2\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte(script), 0o700); err != nil { //nolint:gosec // a test helper script
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// The next steps tegel prints mustn't drown in the tools' progress output.
func TestFinalizeKeepsToolOutputUnlessItFails(t *testing.T) {
	noisyGo(t)
	dir := bareService(t)
	var out bytes.Buffer
	if err := scaffold.Finalize(context.Background(), dir, cat(t), scaffold.Options{},
		scaffold.FinalizeOptions{Stdout: &out, Stderr: &out}); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if strings.Contains(out.String(), "finding module") {
		t.Errorf("tool output shown on success:\n%s", out.String())
	}

	out.Reset()
	if err := scaffold.Finalize(context.Background(), dir, cat(t), scaffold.Options{},
		scaffold.FinalizeOptions{Verbose: true, Stdout: &out, Stderr: &out}); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "finding module") {
		t.Errorf("verbose hides tool output:\n%s", out.String())
	}

	t.Setenv("GOPROXY", "off")
	src := "package main\n\nimport _ \"example.invalid/missing\"\n"
	if err := os.WriteFile(filepath.Join(dir, "missing.go"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := scaffold.Finalize(context.Background(), dir, cat(t), scaffold.Options{},
		scaffold.FinalizeOptions{Stdout: &out, Stderr: &out}); err == nil {
		t.Fatal("go mod tidy must fail")
	}
	if !strings.Contains(out.String(), "finding module") || !strings.Contains(out.String(), "example.invalid/missing") {
		t.Errorf("a failing step's output must be shown:\n%s", out.String())
	}
}
