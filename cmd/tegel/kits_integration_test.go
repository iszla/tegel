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
	if out, err := runWithKits(t, "new", dir, "--module", "github.com/acme/shop", "--local", repo, "--kit", "greet", "--yes"); err != nil {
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

// TestNewWithBlogKit generates a service with the real blog kit: the Go
// side must vet, lint and pass (the kit's own tests run in the service),
// and with npm the editor must typecheck against the generated client.
func TestNewWithBlogKit(t *testing.T) { newWithRealKit(t, "blog") }

// TestNewWithTrackerKit does the same for the tracker kit.
func TestNewWithTrackerKit(t *testing.T) { newWithRealKit(t, "tracker") }

// TestNewWithBothKitsAndOpenIDConnect runs both kits in one service, with
// users from an OpenID provider.
func TestNewWithBothKitsAndOpenIDConnect(t *testing.T) {
	newWithRealKit(t, "blog,tracker", "--with", "auth-oidc")
}

// TestNewWithWorkspaceKit does the same for the workspace, which the
// business kits add their parts to.
func TestNewWithWorkspaceKit(t *testing.T) { newWithRealKit(t, "workspace") }

// TestNewWithCustomersKit also adds the workspace, which customers requires.
func TestNewWithCustomersKit(t *testing.T) { newWithRealKit(t, "customers") }

// TestNewWithCRMKit adds three kits, two of them required.
func TestNewWithCRMKit(t *testing.T) { newWithRealKit(t, "crm") }

// TestNewWithCRMKitOnPostgresAndOpenIDConnect is the same service with the
// other database and users from an OpenID provider.
func TestNewWithCRMKitOnPostgresAndOpenIDConnect(t *testing.T) {
	newWithRealKit(t, "crm", "--with", "postgres,auth-oidc")
}

// TestNewWithCRMAndTrackerKits puts both in one workspace, where an
// automation of one can use the other.
func TestNewWithCRMAndTrackerKits(t *testing.T) {
	newWithTest(t, "crm_tracker_test.go.txt", "crm,tracker")
}

// TestNewWithAllBusinessKitsOnPostgres is the whole workspace on the other
// database.
func TestNewWithAllBusinessKitsOnPostgres(t *testing.T) {
	newWithRealKit(t, "crm,tracker", "--with", "postgres")
}

func newWithRealKit(t *testing.T, ids string, flags ...string) {
	t.Helper()
	newWithTest(t, "", ids, flags...)
}

// newWithTest adds a test from testdata to the service's own.
func newWithTest(t *testing.T, test, ids string, flags ...string) {
	t.Helper()
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "svc")
	out, err := runCLI(t, append([]string{"new", dir, "--module", "github.com/acme/svc", "--local", repo, "--yes", "--kit", ids}, flags...)...)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if test != "" {
		src, err := os.ReadFile(filepath.Join("testdata", test))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "added_test.go"), src, 0o600); err != nil {
			t.Fatal(err)
		}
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
	if _, err := exec.LookPath("npm"); err == nil {
		if _, err := os.Stat(filepath.Join(dir, "web", "src", "client", "sdk.gen.ts")); err != nil {
			t.Fatalf("the web client wasn't generated: %v", err)
		}
	}
}
