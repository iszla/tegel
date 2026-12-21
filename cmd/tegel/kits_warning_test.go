package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runKitsIn(t *testing.T, stdin string, tty console, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	tty.kits = os.DirFS("kit/testdata/kits")
	err := run(args, strings.NewReader(stdin), &out, &out, tty)
	return out.String(), err
}

func TestNewWithKitWithoutYesRefusesWhenNotInteractive(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shop")
	out, err := runKitsIn(t, "", console{}, "new", dir, "--module", "github.com/acme/shop", "--kit", "greet", "--skip-install")
	if err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("want a refusal naming --yes, got %v\n%s", err, out)
	}
	if !strings.Contains(out, "not production ready") {
		t.Errorf("want the warning shown:\n%s", out)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Fatal("nothing may be written before kits are accepted")
	}
}

func TestAddKitWithoutYesRefusesWhenNotInteractive(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shop")
	if out, err := runWithKits(t, "new", dir, "--module", "github.com/acme/shop", "--with", "migrate,ssr", "--skip-install"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	_, err := runKitsIn(t, "", console{}, "add", "kit", "greet", "--dir", dir, "--skip-install")
	if err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("want a refusal naming --yes, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "internal", "greet")); err == nil {
		t.Fatal("nothing may be copied before kits are accepted")
	}
}

func TestKitWarningWithYes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shop")
	out, err := runKitsIn(t, "", console{}, "new", dir, "--module", "github.com/acme/shop", "--kit", "greet", "--skip-install", "--yes")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{"not production ready", "greet", "starting point"} {
		if !strings.Contains(out, want) {
			t.Errorf("warning lacks %q:\n%s", want, out)
		}
	}
}

func TestKitWarningAsksInATerminal(t *testing.T) {
	tty := console{interactive: true, accessible: true}
	dir := filepath.Join(t.TempDir(), "no")
	if out, err := runKitsIn(t, "n\n", tty, "new", dir, "--module", "github.com/acme/no", "--with", "migrate,ssr", "--kit", "greet", "--skip-install"); err == nil {
		t.Fatalf("answering no must stop, got:\n%s", out)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Fatal("nothing may be written after no")
	}
	dir = filepath.Join(t.TempDir(), "yes")
	if out, err := runKitsIn(t, "y\n", tty, "new", dir, "--module", "github.com/acme/yes", "--with", "migrate,ssr", "--kit", "greet", "--skip-install"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "internal", "greet")); err != nil {
		t.Fatal(err)
	}
}

func TestKitsListSaysTheyAreStartingPoints(t *testing.T) {
	out, err := runWithKits(t, "kits")
	if err != nil || !strings.Contains(out, "not production ready") {
		t.Fatalf("%v\n%s", err, out)
	}
}
