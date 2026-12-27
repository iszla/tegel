//go:build integration

package scaffold_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/iszla/tegel/cmd/tegel/scaffold"
)

// TestGeneratedServicesBuildLintAndPass generates every golden case against
// this checkout and runs the new service's own vet, lint and tests.
func TestGeneratedServicesBuildLintAndPass(t *testing.T) {
	repo, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	local, err := scaffold.LocalModules(repo)
	if err != nil {
		t.Fatal(err)
	}
	_, npmErr := exec.LookPath("npm")
	lint := filepath.Join(repo, ".bin", "golangci-lint")

	for name, o := range cases() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o.Local, o.LocalModules = repo, local
			dir := filepath.Join(t.TempDir(), o.Name)
			if err := scaffold.Write(dir, render(t, o)); err != nil {
				t.Fatal(err)
			}
			err := scaffold.Finalize(context.Background(), dir, cat(t), o, scaffold.FinalizeOptions{
				NPM: npmErr == nil, Stdout: testWriter{t}, Stderr: testWriter{t},
			})
			if err != nil {
				t.Fatal(err)
			}
			sh := func(name string, args ...string) {
				t.Helper()
				cmd := exec.Command(name, args...)
				cmd.Dir = dir
				cmd.Env = append(os.Environ(), "GOWORK=off", "GIT_TERMINAL_PROMPT=0")
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("%s %v: %v\n%s", name, args, err, out)
				}
			}
			sh("go", "vet", "./...")
			if _, err := os.Stat(lint); err == nil {
				sh(lint, "run", "--allow-parallel-runners", "./...") // subtests lint in parallel
			}
			sh("go", "test", "-race", "./...")
			if _, err := os.Stat(filepath.Join(dir, "web")); err == nil && npmErr == nil {
				sh("npm", "--prefix", "web", "test")
			}
		})
	}
}

type testWriter struct{ t *testing.T }

func (w testWriter) Write(p []byte) (int, error) {
	w.t.Log(string(p))
	return len(p), nil
}
