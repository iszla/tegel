package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iszla/tegel/tools/repo/internal/gitx"
)

const prefix = "github.com/iszla/tegel"

func write(t *testing.T, dir, file, content string) {
	t.Helper()
	p := filepath.Join(dir, file)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, dir, file string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, file))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func git(t *testing.T, g gitx.Git, args ...string) string {
	t.Helper()
	out, err := g.Output(args...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func commitAll(t *testing.T, g gitx.Git, msg string) {
	t.Helper()
	git(t, g, "add", "-A")
	git(t, g, "commit", "-q", "-m", msg)
}

// fixture: core <- modules/spa <- examples/todo, plus tools/repo.
func fixture(t *testing.T) (string, gitx.Git) {
	t.Helper()
	dir := t.TempDir()
	g := gitx.New(dir)
	git(t, g, "init", "-q", "-b", "main")
	git(t, g, "config", "user.email", "test@example.com")
	git(t, g, "config", "user.name", "test")
	git(t, g, "config", "commit.gpgsign", "false")
	git(t, g, "config", "tag.gpgsign", "false")

	write(t, dir, "core/go.mod", "module "+prefix+"/core\n\ngo 1.27\n")
	write(t, dir, "core/core.go", "package core\n")
	write(t, dir, "modules/spa/go.mod", "module "+prefix+"/modules/spa\n\ngo 1.27\n\nrequire "+prefix+"/core v0.0.0\n\nreplace "+prefix+"/core => ../../core\n")
	write(t, dir, "modules/spa/spa.go", "package spa\n")
	write(t, dir, "examples/todo/go.mod", "module "+prefix+"/examples/todo\n\ngo 1.27\n\nrequire "+prefix+"/modules/spa v0.0.0\n")
	write(t, dir, "tools/repo/go.mod", "module "+prefix+"/tools/repo\n\ngo 1.27\n")
	write(t, dir, "cmd/tegel/catalog/train.json", `{"train": "", "modules": {}}`+"\n")
	commitAll(t, g, "feat: initial")
	return dir, g
}

func runOK(t *testing.T, dir string, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	if err := run(args, &out, dir); err != nil {
		t.Fatalf("run %v: %v\n%s", args, err, out.String())
	}
	return out.String()
}

func TestModulesListsInDependencyOrder(t *testing.T) {
	dir, _ := fixture(t)
	if got := runOK(t, dir, "modules"); got != "core\nmodules/spa\nexamples/todo\ntools/repo\n" {
		t.Fatalf("got %q", got)
	}
	if got := runOK(t, dir, "modules", "--releasable"); got != "core\nmodules/spa\n" {
		t.Fatalf("got %q", got)
	}
}

func TestModulesJSON(t *testing.T) {
	dir, _ := fixture(t)
	if got := runOK(t, dir, "modules", "--releasable", "--json"); got != `["core","modules/spa"]`+"\n" {
		t.Fatalf("got %q", got)
	}
}

func TestAffectedJSONEmptyIsEmptyArray(t *testing.T) {
	dir, g := fixture(t)
	git(t, g, "branch", "base")
	if got := runOK(t, dir, "affected", "--base", "base", "--json"); got != "[]\n" {
		t.Fatalf("got %q", got)
	}
}

func TestAffectedSinceBase(t *testing.T) {
	dir, g := fixture(t)
	git(t, g, "branch", "base")
	write(t, dir, "modules/spa/more.go", "package spa\n")
	commitAll(t, g, "feat: more")
	if got := runOK(t, dir, "affected", "--base", "base"); got != "modules/spa\nexamples/todo\n" {
		t.Fatalf("got %q", got)
	}
}

func TestReleasePlanDoesNotChangeAnything(t *testing.T) {
	dir, g := fixture(t)
	out := runOK(t, dir, "release", "plan")
	if !strings.Contains(out, "train v0.1.0") || !strings.Contains(out, "core") {
		t.Fatalf("unexpected plan output:\n%s", out)
	}
	if tags := git(t, g, "tag"); tags != "" {
		t.Fatalf("plan created tags: %q", tags)
	}
}

func TestReleaseApplyFirstThenIncremental(t *testing.T) {
	dir, g := fixture(t)
	runOK(t, dir, "release", "apply")

	tags := strings.Fields(git(t, g, "tag"))
	wantTags := []string{"core/v0.1.0", "modules/spa/v0.1.0", "v0.1.0"}
	if strings.Join(tags, " ") != strings.Join(wantTags, " ") {
		t.Fatalf("tags = %v, want %v", tags, wantTags)
	}
	if spa := read(t, dir, "modules/spa/go.mod"); !strings.Contains(spa, prefix+"/core v0.1.0") || !strings.Contains(spa, "replace") {
		t.Fatalf("spa go.mod not updated:\n%s", spa)
	}
	var bom struct {
		Train   string            `json:"train"`
		Modules map[string]string `json:"modules"`
	}
	if err := json.Unmarshal([]byte(read(t, dir, "release/trains/v0.1.0.json")), &bom); err != nil {
		t.Fatal(err)
	}
	if bom.Train != "v0.1.0" || bom.Modules[prefix+"/modules/spa"] != "v0.1.0" || len(bom.Modules) != 2 {
		t.Fatalf("bom = %+v", bom)
	}
	// tegel new pins the train it was released with.
	if catalog := read(t, dir, "cmd/tegel/catalog/train.json"); catalog != read(t, dir, "release/trains/v0.1.0.json") {
		t.Fatalf("catalog train.json not updated:\n%s", catalog)
	}
	if subject := git(t, g, "log", "-1", "--format=%s"); strings.TrimSpace(subject) != "chore(release): v0.1.0" {
		t.Fatalf("release commit subject = %q", subject)
	}

	write(t, dir, "core/new.go", "package core\n")
	commitAll(t, g, "feat(core): new thing")
	runOK(t, dir, "release", "apply")

	tags = strings.Fields(git(t, g, "tag", "--points-at", "HEAD"))
	wantTags = []string{"core/v0.2.0", "modules/spa/v0.1.1", "v0.2.0"}
	if strings.Join(tags, " ") != strings.Join(wantTags, " ") {
		t.Fatalf("tags = %v, want %v", tags, wantTags)
	}
	if spa := read(t, dir, "modules/spa/go.mod"); !strings.Contains(spa, prefix+"/core v0.2.0") {
		t.Fatalf("spa go.mod not updated:\n%s", spa)
	}
}

func TestReleaseApplyRefusesDirtyTree(t *testing.T) {
	dir, _ := fixture(t)
	write(t, dir, "core/dirty.go", "package core\n")
	var out bytes.Buffer
	if err := run([]string{"release", "apply"}, &out, dir); err == nil || !strings.Contains(err.Error(), "clean") {
		t.Fatalf("expected clean-tree error, got %v", err)
	}
}

func TestUnknownCommand(t *testing.T) {
	dir, _ := fixture(t)
	var out bytes.Buffer
	if err := run([]string{"bogus"}, &out, dir); err == nil {
		t.Fatal("expected error")
	}
}
