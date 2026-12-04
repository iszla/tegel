//go:build integration

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestNewWithKitBuildsAndPasses generates a service with the greet test
// kit against this checkout: its imports must be rewritten, its migration
// numbered after the service's, and its own test must pass in the service.
func TestNewWithKitBuildsAndPasses(t *testing.T) {
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "shop")
	if out, err := runWithKits(t, "new", dir, "--module", "github.com/acme/shop", "--local", repo, "--kit", "greet"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	lint := filepath.Join(repo, ".bin", "golangci-lint")
	for _, args := range [][]string{{"go", "vet", "./..."}, {lint, "run", "./..."}, {"go", "test", "-race", "./..."}} {
		if args[0] == lint {
			if _, err := os.Stat(lint); err != nil {
				continue
			}
		}
		cmd := exec.Command(args[0], args[1:]...) //nolint:gosec // fixed tools
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOWORK=off", "GIT_TERMINAL_PROMPT=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
}
