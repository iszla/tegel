package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runCLI(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := run(args, strings.NewReader(""), &out, &out, console{})
	return out.String(), err
}

func TestNewWithFlagsWritesProject(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shop")
	out, err := runCLI(t, "new", dir, "--module", "github.com/acme/shop", "--with", "openapi,migrate", "--skip-install")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	main, err := os.ReadFile(filepath.Join(dir, "main.go"))
	if err != nil || !bytes.Contains(main, []byte("sqlite.New(app)")) {
		t.Fatalf("main.go: %v\n%s", err, main)
	}
	for _, want := range []string{"sqlite", "migrate", "openapi", "cd " + dir, "task run"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestNameDefaultsToDirectoryName(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "order-api")
	if _, err := runCLI(t, "new", dir, "--module", "example.com/order-api", "--skip-install"); err != nil {
		t.Fatal(err)
	}
	cfg, _ := os.ReadFile(filepath.Join(dir, "config.yaml"))
	if !bytes.Contains(cfg, []byte("name: order-api")) {
		t.Fatalf("config.yaml:\n%s", cfg)
	}
}

func TestNonInteractiveErrors(t *testing.T) {
	for _, args := range [][]string{
		{"new"},                     // no dir
		{"new", t.TempDir() + "/x"}, // no module and no terminal to ask
		{"new", t.TempDir() + "/x", "--module", "example.com/x", "--with", "kafka"},
		{"bogus"},
	} {
		if out, err := runCLI(t, args...); err == nil {
			t.Errorf("%v: expected error\n%s", args, out)
		}
	}
}

func TestModulesAndVersionAndHelp(t *testing.T) {
	out, err := runCLI(t, "modules")
	if err != nil || !strings.Contains(out, "sqlite") || !strings.Contains(out, "PostgreSQL") {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := runCLI(t, "version"); err != nil || !strings.Contains(out, "tegel") {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := runCLI(t, "help"); err != nil || !strings.Contains(out, "tegel new") {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestLocalFlagAddsReplaces(t *testing.T) {
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "svc")
	if out, err := runCLI(t, "new", dir, "--module", "example.com/svc", "--local", repo, "--skip-install"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	gomod, _ := os.ReadFile(filepath.Join(dir, "go.mod"))
	if !bytes.Contains(gomod, []byte("replace github.com/iszla/tegel/core => "+repo+"/core")) {
		t.Fatalf("go.mod:\n%s", gomod)
	}
}
