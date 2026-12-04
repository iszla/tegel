package monorepo_test

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/iszla/tegel/tools/repo/internal/monorepo"
)

const prefix = "github.com/iszla/tegel"

func gomod(path string, requires ...string) *fstest.MapFile {
	s := "module " + path + "\n\ngo 1.27\n"
	for _, r := range requires {
		if !strings.Contains(r, " ") {
			r += " v0.0.0"
		}
		s += "\nrequire " + r + "\n"
	}
	return &fstest.MapFile{Data: []byte(s)}
}

func testRepo() fstest.MapFS {
	return fstest.MapFS{
		"core/go.mod":                   gomod(prefix + "/core"),
		"modules/db/go.mod":             gomod(prefix+"/modules/db", prefix+"/core"),
		"modules/db/postgres/go.mod":    gomod(prefix+"/modules/db/postgres", prefix+"/modules/db", "github.com/jackc/pgx/v5 v5.7.0"),
		"modules/spa/go.mod":            gomod(prefix+"/modules/spa", prefix+"/core"),
		"examples/todo/go.mod":          gomod(prefix+"/examples/todo", prefix+"/modules/spa"),
		"tools/repo/go.mod":             gomod(prefix + "/tools/repo"),
		"web/node_modules/x/go.mod":     gomod("example.com/ignored"),
		"modules/spa/testdata/m/go.mod": gomod("example.com/ignored2"),
		"Taskfile.yml":                  &fstest.MapFile{Data: []byte("version: '3'\n")},
	}
}

func discover(t *testing.T) monorepo.Repo {
	t.Helper()
	repo, err := monorepo.Discover(testRepo(), prefix)
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	return repo
}

func dirs(mods []monorepo.Module) []string {
	out := make([]string, len(mods))
	for i, m := range mods {
		out[i] = m.Dir
	}
	return out
}

func equal(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestDiscoverFindsModulesSkippingNodeModulesAndTestdata(t *testing.T) {
	repo := discover(t)
	equal(t, dirs(repo.Modules), []string{
		"core", "examples/todo", "modules/db", "modules/db/postgres", "modules/spa", "tools/repo",
	})
}

func TestDiscoverFollowsGoWorkWhenPresent(t *testing.T) {
	fsys := testRepo()
	fsys["go.work"] = &fstest.MapFile{Data: []byte("go 1.27\n\nuse (\n\t./core\n\t./modules/spa\n)\n")}
	fsys["tools/lint/go.mod"] = gomod(prefix + "/tools/lint")
	repo, err := monorepo.Discover(fsys, prefix)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, dirs(repo.Modules), []string{"core", "modules/spa"})
}

func TestDiscoverRecordsOnlyIntraRepoRequires(t *testing.T) {
	repo := discover(t)
	pg, ok := repo.ByDir("modules/db/postgres")
	if !ok {
		t.Fatal("postgres module not found")
	}
	if pg.Path != prefix+"/modules/db/postgres" {
		t.Fatalf("path = %q", pg.Path)
	}
	equal(t, pg.Requires, []string{"modules/db"})
}

func TestReleasableExcludesExamplesAndTools(t *testing.T) {
	repo := discover(t)
	equal(t, dirs(repo.Releasable()), []string{"core", "modules/db", "modules/db/postgres", "modules/spa"})
}

func TestKitsAreNotReleased(t *testing.T) {
	// Kits are copied into services as source (ADR-0012), never required.
	if (monorepo.Module{Dir: "kits/blog"}).Releasable() {
		t.Fatal("kits/blog must not be released")
	}
}

func TestTopoOrderPutsDependenciesFirst(t *testing.T) {
	repo := discover(t)
	order, err := repo.TopoOrder()
	if err != nil {
		t.Fatal(err)
	}
	equal(t, dirs(order), []string{
		"core", "modules/db", "modules/db/postgres", "modules/spa", "examples/todo", "tools/repo",
	})
}

func TestTopoOrderDetectsCycles(t *testing.T) {
	fsys := fstest.MapFS{
		"a/go.mod": gomod(prefix+"/a", prefix+"/b"),
		"b/go.mod": gomod(prefix+"/b", prefix+"/a"),
	}
	repo, err := monorepo.Discover(fsys, prefix)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.TopoOrder(); err == nil {
		t.Fatal("expected cycle error")
	}
}

func TestOwnerPicksDeepestModule(t *testing.T) {
	repo := discover(t)
	cases := map[string]string{
		"modules/db/postgres/pool.go": "modules/db/postgres",
		"modules/db/tx.go":            "modules/db",
		"core/app.go":                 "core",
		"Taskfile.yml":                "",
		"modules/README.md":           "",
	}
	for file, want := range cases {
		got, ok := repo.Owner(file)
		if want == "" {
			if ok {
				t.Errorf("Owner(%q) = %q, want none", file, got.Dir)
			}
			continue
		}
		if !ok || got.Dir != want {
			t.Errorf("Owner(%q) = %q, want %q", file, got.Dir, want)
		}
	}
}

func TestAffectedIncludesTransitiveDependents(t *testing.T) {
	repo := discover(t)
	got := repo.Affected([]string{"core/app.go"})
	equal(t, dirs(got), []string{
		"core", "modules/db", "modules/db/postgres", "modules/spa", "examples/todo",
	})
}

func TestAffectedLeafChangeOnlyHitsLeaf(t *testing.T) {
	repo := discover(t)
	equal(t, dirs(repo.Affected([]string{"modules/db/postgres/pool.go"})), []string{"modules/db/postgres"})
}

func TestAffectedRootFileHitsEverything(t *testing.T) {
	repo := discover(t)
	equal(t, dirs(repo.Affected([]string{".golangci.yml"})), dirs(mustTopo(t, repo)))
}

func TestAffectedNothingChanged(t *testing.T) {
	repo := discover(t)
	if got := repo.Affected(nil); len(got) != 0 {
		t.Fatalf("got %v", dirs(got))
	}
}

func mustTopo(t *testing.T, repo monorepo.Repo) []monorepo.Module {
	t.Helper()
	order, err := repo.TopoOrder()
	if err != nil {
		t.Fatal(err)
	}
	return order
}
