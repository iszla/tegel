package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runWith(t *testing.T, args []string, in io.Reader, out io.Writer) error {
	t.Helper()
	return run(args, in, out, out, console{interactive: true, accessible: true})
}

func TestPromptAsksForMissingValues(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shop")
	var out strings.Builder
	// accessible mode reads plain lines: module path, then module numbers.
	in := strings.NewReader("github.com/acme/shop\n4\n0\n")
	err := runWith(t, []string{"new", dir, "--skip-install"}, in, &out)
	if err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	gomod, _ := os.ReadFile(filepath.Join(dir, "go.mod"))
	main, _ := os.ReadFile(filepath.Join(dir, "main.go"))
	if !strings.Contains(string(gomod), "module github.com/acme/shop") || !strings.Contains(string(main), "openapi.New(app)") {
		t.Fatalf("go.mod:\n%s\nmain.go:\n%s\noutput:\n%s", gomod, main, out.String())
	}
}
