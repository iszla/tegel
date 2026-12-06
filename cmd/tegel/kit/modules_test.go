package kit_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/iszla/tegel/cmd/tegel/kit"
)

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(dir, "migrations"))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	slices.Sort(out)
	return out
}

func TestAddModuleMigrations(t *testing.T) {
	audit, jobs := t.TempDir(), t.TempDir()
	write(t, audit, "migrations/V1__audit_init.sql", "CREATE TABLE tegel_audit (id TEXT);\n")
	write(t, audit, "migrations/V2__audit_index.sql", "CREATE INDEX x ON tegel_audit (id);\n")
	write(t, audit, "migrations/embed.go", "package migrations\n")
	write(t, jobs, "migrations/V1__jobs_init.sql", "CREATE TABLE tegel_job_items (id TEXT);\n")
	dir := service(t, "v0.9.0", nil, "V1__init.sql", "V2__orders.sql", "R__views.sql")
	tg, err := kit.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	mods := []kit.ModuleSource{
		{Path: "github.com/iszla/tegel/modules/audit", Dir: audit},
		{Path: "github.com/iszla/tegel/modules/jobs", Dir: jobs},
		{Path: "github.com/iszla/tegel/core", Dir: t.TempDir()}, // no migrations
	}
	added, err := tg.AddModuleMigrations(mods)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"V3__audit_init.sql", "V4__audit_index.sql", "V5__jobs_init.sql"}
	if !slices.Equal(added, want) {
		t.Fatalf("added %v", added)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "migrations", "V3__audit_init.sql"))
	if !strings.Contains(string(b), "tegel_audit") {
		t.Fatalf("content %q", b)
	}

	// Run again after a module release adds a migration: only that one.
	write(t, jobs, "migrations/V2__jobs_more.sql", "SELECT 1;\n")
	added, err = tg.AddModuleMigrations(mods)
	if err != nil || !slices.Equal(added, []string{"V6__jobs_more.sql"}) {
		t.Fatalf("second run: %v %v", added, err)
	}
	if got := names(t, dir); len(got) != 7 {
		t.Fatalf("migrations %v", got)
	}

	// A service that never had a migrations/ folder gets one.
	empty := service(t, "v0.9.0", nil)
	tg, _ = kit.Open(empty)
	if added, err := tg.AddModuleMigrations(mods[:1]); err != nil || len(added) != 2 || added[0] != "V1__audit_init.sql" {
		t.Fatalf("empty service: %v %v", added, err)
	}
}

// The service's migrations are read as migrate reads them: from
// subdirectories too, with dotted versions (V2_1, V2.1) continued after
// their major version.
func TestAddModuleMigrationsReadsServiceMigrationsLikeMigrate(t *testing.T) {
	audit := t.TempDir()
	write(t, audit, "migrations/V1__audit_init.sql", "SELECT 1;\n")
	write(t, audit, "migrations/V2__audit_more.sql", "SELECT 2;\n")
	mods := []kit.ModuleSource{{Path: "github.com/iszla/tegel/modules/audit", Dir: audit}}
	for name, tc := range map[string]struct {
		have []string
		want []string
	}{
		"nested":         {[]string{"archive/V1__init.sql", "archive/V2__orders.sql"}, []string{"V3__audit_init.sql", "V4__audit_more.sql"}},
		"copied nested":  {[]string{"V1__init.sql", "archive/V2__audit_init.sql"}, []string{"V3__audit_more.sql"}},
		"dotted":         {[]string{"V1__init.sql", "V2_1__fix.sql"}, []string{"V3__audit_init.sql", "V4__audit_more.sql"}},
		"dotted, copied": {[]string{"V1.5__audit_init.sql"}, []string{"V2__audit_more.sql"}},
	} {
		tg, err := kit.Open(service(t, "v0.9.0", nil, tc.have...))
		if err != nil {
			t.Fatal(err)
		}
		added, err := tg.AddModuleMigrations(mods)
		if err != nil || !slices.Equal(added, tc.want) {
			t.Errorf("%s: added %v, want %v (%v)", name, added, tc.want, err)
		}
	}
}

// Listing modules only reads the service: a missing requirement is an
// error pointing at go mod tidy, not a go.mod edit at a version go picks.
// The developer's own GOFLAGS still apply.
func TestBuiltModulesLeavesGoModAndGOFLAGSAlone(t *testing.T) {
	audit, markdown := t.TempDir(), t.TempDir()
	write(t, audit, "go.mod", "module github.com/iszla/tegel/modules/audit\n\ngo 1.27\n")
	write(t, audit, "audit.go", "package audit\n\nconst X = 1\n")
	write(t, markdown, "go.mod", "module github.com/iszla/tegel/modules/markdown\n\ngo 1.27\n")
	write(t, markdown, "markdown.go", "package markdown\n\nconst X = 1\n")
	dir := t.TempDir()
	gomod := "module github.com/acme/shop\n\ngo 1.27\n\nrequire github.com/iszla/tegel/modules/audit v0.0.0\n\n" +
		"replace github.com/iszla/tegel/modules/audit => " + audit + "\n\n" +
		"replace github.com/iszla/tegel/modules/markdown => " + markdown + "\n"
	write(t, dir, "go.mod", gomod)
	write(t, dir, "main.go", "package main\n\nfunc main() {}\n")
	write(t, dir, "extra.go", "//go:build extra\n\npackage main\n\nimport _ \"github.com/iszla/tegel/modules/audit\"\n")

	t.Setenv("GOFLAGS", "-tags=extra")
	mods, err := kit.BuiltModules(context.Background(), dir)
	if err != nil || len(mods) != 1 || mods[0].Path != "github.com/iszla/tegel/modules/audit" {
		t.Fatalf("GOFLAGS -tags must apply: %+v %v", mods, err)
	}

	write(t, dir, "md.go", "package main\n\nimport _ \"github.com/iszla/tegel/modules/markdown\"\n")
	if _, err := kit.BuiltModules(context.Background(), dir); err == nil || !strings.Contains(err.Error(), "go mod tidy") {
		t.Fatalf("want a go mod tidy hint, got %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "go.mod")); string(b) != gomod {
		t.Fatalf("go.mod changed:\n%s", b)
	}
}

// The modules come from the packages the service builds, through `go
// list`, so a module's own test dependencies don't count.
func TestBuiltModules(t *testing.T) {
	mod := t.TempDir()
	write(t, mod, "go.mod", "module github.com/iszla/tegel/modules/audit\n\ngo 1.27\n")
	write(t, mod, "audit.go", "package audit\n\nconst X = 1\n")
	write(t, mod, "migrations/V1__audit_init.sql", "SELECT 1;\n")
	dir := t.TempDir()
	write(t, dir, "go.mod", "module github.com/acme/shop\n\ngo 1.27\n\nrequire github.com/iszla/tegel/modules/audit v0.0.0\n\nreplace github.com/iszla/tegel/modules/audit => "+mod+"\n")
	write(t, dir, "main.go", "package main\n\nimport \"github.com/iszla/tegel/modules/audit\"\n\nfunc main() { _ = audit.X }\n")
	mods, err := kit.BuiltModules(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(mods) != 1 || mods[0].Path != "github.com/iszla/tegel/modules/audit" || mods[0].Dir != mod {
		t.Fatalf("%+v", mods)
	}
}
