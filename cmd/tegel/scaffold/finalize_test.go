package scaffold_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iszla/tegel/cmd/tegel/scaffold"
)

// bareService writes a service with no dependencies, so Finalize's Go
// steps run offline.
func bareService(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range map[string]string{
		"go.mod":  "module example.com/x\n\ngo 1.27\n",
		"main.go": "package main\n\nfunc main() {}\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// Without npm the frontend isn't built and has no package-lock.json, which
// the Dockerfile copies: say so, with the commands to run.
func TestFinalizeWarnsWhenNPMIsMissing(t *testing.T) {
	dir := bareService(t)
	var out bytes.Buffer
	err := scaffold.Finalize(context.Background(), dir, cat(t), scaffold.Options{Modules: []string{"spa"}},
		scaffold.FinalizeOptions{Stdout: &out, Stderr: &out})
	if err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	for _, want := range []string{"npm", "cd web && npm install", "npm run build"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
}

// When a step fails, the error lists what is left to do by hand: re-running
// tegel new isn't possible, the directory has files now.
func TestFinalizeFailureListsRemainingSteps(t *testing.T) {
	t.Setenv("GOPROXY", "off")
	dir := bareService(t)
	src := "package main\n\nimport _ \"example.invalid/missing\"\n"
	if err := os.WriteFile(filepath.Join(dir, "missing.go"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err := scaffold.Finalize(context.Background(), dir, cat(t), scaffold.Options{Modules: []string{"spa"}},
		scaffold.FinalizeOptions{NPM: true, Stdout: &out, Stderr: &out})
	if err == nil {
		t.Fatal("go mod tidy must fail")
	}
	for _, want := range []string{"go mod tidy", "tegel migrations", "cd web && npm install", "npm run build"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q:\n%v", want, err)
		}
	}
}
