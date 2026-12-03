package gitx_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/iszla/tegel/tools/repo/internal/gitx"
)

func newRepo(t *testing.T) gitx.Git {
	t.Helper()
	g := gitx.New(t.TempDir())
	must(t, g.Run("init", "-q", "-b", "main"))
	must(t, g.Run("config", "user.email", "test@example.com"))
	must(t, g.Run("config", "user.name", "test"))
	must(t, g.Run("config", "commit.gpgsign", "false"))
	must(t, g.Run("config", "tag.gpgsign", "false"))
	return g
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func commitFile(t *testing.T, g gitx.Git, file, msg string) {
	t.Helper()
	p := filepath.Join(g.Dir, file)
	must(t, os.MkdirAll(filepath.Dir(p), 0o755))
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	must(t, err)
	_, err = f.WriteString(msg + "\n")
	must(t, err)
	must(t, f.Close())
	must(t, g.Run("add", "-A"))
	must(t, g.Run("commit", "-q", "-m", msg))
}

func TestLatestTagPicksHighestSemverForPrefix(t *testing.T) {
	g := newRepo(t)
	commitFile(t, g, "core/a.go", "feat: a")
	for _, tag := range []string{"core/v0.1.0", "core/v0.10.0", "core/v0.9.0", "core/v1.0.0-rc.1", "modules/spa/v2.0.0", "v0.3.0"} {
		must(t, g.Tag(tag))
	}
	cases := map[string]string{"core/": "v0.10.0", "modules/spa/": "v2.0.0", "": "v0.3.0", "modules/db/": ""}
	for prefix, want := range cases {
		got, err := g.LatestTag(prefix)
		must(t, err)
		if got != want {
			t.Errorf("LatestTag(%q) = %q, want %q", prefix, got, want)
		}
	}
}

func TestCommitsSinceScopesToDirAndExcludesNested(t *testing.T) {
	g := newRepo(t)
	commitFile(t, g, "modules/db/a.go", "feat: before tag")
	must(t, g.Tag("modules/db/v0.1.0"))
	commitFile(t, g, "modules/db/b.go", "fix: db fix\n\nbody line")
	commitFile(t, g, "modules/db/postgres/c.go", "feat: postgres only")
	commitFile(t, g, "core/d.go", "feat: core only")

	got, err := g.CommitsSince("modules/db/v0.1.0", "modules/db", []string{"modules/db/postgres"})
	must(t, err)
	if len(got) != 1 || got[0] != "fix: db fix\n\nbody line" {
		t.Fatalf("got %q", got)
	}

	all, err := g.CommitsSince("", "modules/db", nil)
	must(t, err)
	if len(all) != 3 {
		t.Fatalf("got %d commits: %q", len(all), all)
	}
}

func TestChangedFilesAgainstBase(t *testing.T) {
	g := newRepo(t)
	commitFile(t, g, "core/a.go", "feat: a")
	must(t, g.Run("branch", "base"))
	commitFile(t, g, "modules/spa/b.go", "feat: b")
	commitFile(t, g, "Taskfile.yml", "chore: c")
	got, err := g.ChangedFiles("base")
	must(t, err)
	if len(got) != 2 || got[0] != "Taskfile.yml" || got[1] != "modules/spa/b.go" {
		t.Fatalf("got %q", got)
	}
}

func TestIsClean(t *testing.T) {
	g := newRepo(t)
	commitFile(t, g, "a.txt", "chore: a")
	clean, err := g.IsClean()
	must(t, err)
	if !clean {
		t.Fatal("expected clean")
	}
	must(t, os.WriteFile(filepath.Join(g.Dir, "b.txt"), []byte("x"), 0o644))
	clean, err = g.IsClean()
	must(t, err)
	if clean {
		t.Fatal("expected dirty")
	}
}
