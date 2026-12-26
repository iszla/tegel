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
	for _, want := range []string{"sqlite", "migrate", "openapi", "Created " + dir + " (", "cd " + dir, "task run"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "task verify") {
		t.Errorf("only --local services need the task verify warning:\n%s", out)
	}
}

func TestNewRejectsStrayArguments(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "f2")
	out, err := runCLI(t, "new", dir, "--module", "example.com/f2", "--with", "openapi,", "sqlite", "--skip-install")
	if err == nil || !strings.Contains(err.Error(), "sqlite") {
		t.Fatalf("want the stray argument named, got %v\n%s", err, out)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Fatal("nothing may be written")
	}
}

func TestNewParsesFlagsAfterTheDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "f1")
	if out, err := runCLI(t, "new", "--module", "example.com/f1", dir, "--with", "openapi", "--skip-install"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if main, _ := os.ReadFile(filepath.Join(dir, "main.go")); !bytes.Contains(main, []byte("openapi.New(")) {
		t.Fatalf("--with after the directory was ignored:\n%s", main)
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

// `tegel new .` in a freshly cloned repo: the name comes from the
// directory itself, and .git doesn't count as content.
func TestNewInCurrentRepo(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "order-api")
	writeFile(t, dir, ".git/HEAD", "ref: refs/heads/main\n")
	t.Chdir(dir)
	if out, err := runCLI(t, "new", ".", "--module", "example.com/order-api", "--skip-install"); err != nil {
		t.Fatalf("%v\n%s", err, out)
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
	// --with adds what a module needs; show it.
	if !strings.Contains(out, "needs: auth-local,keyring") {
		t.Errorf("modules should list what each needs:\n%s", out)
	}
	if out, err := runCLI(t, "version"); err != nil || !strings.Contains(out, "tegel") {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := runCLI(t, "help"); err != nil || !strings.Contains(out, "tegel new") {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestSubcommandHelpIsNotAnError(t *testing.T) {
	for _, args := range [][]string{{"new", "--help"}, {"new", "-h"}, {"add", "kit", "--help"}, {"migrations", "--help"}, {"sync", "--help"}} {
		out, err := runCLI(t, args...)
		if err != nil {
			t.Errorf("%v: %v", args, err)
		}
		if !strings.Contains(out, "-dir") && !strings.Contains(out, "-module") {
			t.Errorf("%v: want the flags listed, got:\n%s", args, out)
		}
	}
}

func TestLocalFlagAddsReplaces(t *testing.T) {
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "svc")
	out, err := runCLI(t, "new", dir, "--module", "example.com/svc", "--local", repo, "--skip-install")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	gomod, _ := os.ReadFile(filepath.Join(dir, "go.mod"))
	if !bytes.Contains(gomod, []byte("replace github.com/iszla/tegel/core => "+repo+"/core")) {
		t.Fatalf("go.mod:\n%s", gomod)
	}
	// task verify refuses local replaces by design; say so up front.
	if !strings.Contains(out, "task verify") {
		t.Errorf("output should warn that task verify fails with --local:\n%s", out)
	}
}

// moduleService writes a service building fake tegel modules (dirs under
// modules/, through replace) whose migrations/ get the given files.
func moduleService(t *testing.T, mods map[string][]string) string {
	t.Helper()
	dir := t.TempDir()
	gomod := "module github.com/acme/shop\n\ngo 1.27\n"
	main := "package main\n\nimport (\n"
	for name, migs := range mods {
		mod := t.TempDir()
		path := "github.com/iszla/tegel/modules/" + name
		writeFile(t, mod, "go.mod", "module "+path+"\n\ngo 1.27\n")
		writeFile(t, mod, name+".go", "package "+name+"\n\nconst X = 1\n")
		for _, m := range migs {
			writeFile(t, mod, "migrations/"+m, "SELECT 1;\n")
		}
		gomod += "\nrequire " + path + " v0.0.0\n\nreplace " + path + " => " + mod + "\n"
		main += "\t_ \"" + path + "\"\n"
	}
	writeFile(t, dir, "go.mod", gomod)
	writeFile(t, dir, "main.go", main+")\n\nfunc main() {}\n")
	return dir
}

// Without modules/migrate nothing applies migrations: copying them would
// only take version numbers a later migrations/ needs.
func TestMigrationsNeedTheMigrateModule(t *testing.T) {
	dir := moduleService(t, map[string][]string{"session": {"V1__session_init.sql"}})
	out, err := runCLI(t, "migrations", "--dir", dir)
	if err != nil || !strings.Contains(out, "modules/migrate") {
		t.Fatalf("want a note naming modules/migrate: %q %v", out, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "migrations")); err == nil {
		t.Fatal("migrations/ must not be created")
	}
}

// A service compiles modules it doesn't use, such as authz by way of
// webhooks, or has their tables under another name. So sync goes on with the
// modules the service has migrations of, and only names the others.
func TestOnlyModulesInUseGetMigrations(t *testing.T) {
	mods := map[string][]string{"migrate": nil, "audit": {"V1__audit_init.sql", "V2__audit_more.sql"}, "authz": {"V1__authz_init.sql"}, "jobs": {"V1__jobs_init.sql"}}
	dir := moduleService(t, mods)
	writeFile(t, dir, "migrations/V1__audit_init.sql", "-- audit\n")
	files := func() string {
		t.Helper()
		got, err := filepath.Glob(filepath.Join(dir, "migrations", "*"))
		if err != nil {
			t.Fatal(err)
		}
		for i := range got {
			got[i] = filepath.Base(got[i])
		}
		return strings.Join(got, " ")
	}
	for _, cmd := range []string{"sync", "migrations"} {
		out, err := runCLI(t, cmd, "--dir", dir)
		if err != nil || !strings.Contains(out, "tegel migrations authz jobs") {
			t.Fatalf("%s: %q %v", cmd, out, err)
		}
		if got := files(); got != "V1__audit_init.sql V2__audit_more.sql" {
			t.Fatalf("%s: %s", cmd, got)
		}
	}

	if out, err := runCLI(t, "migrations", "nope", "--dir", dir); err == nil || !strings.Contains(err.Error(), "audit, authz, jobs") {
		t.Fatalf("%q %v", out, err)
	}
	if out, err := runCLI(t, "sync", "authz", "--dir", dir); err == nil {
		t.Fatalf("sync takes no modules: %q", out)
	}
	// The path in go.mod works too.
	out, err := runCLI(t, "migrations", "modules/authz", "--dir", dir)
	if err != nil || !strings.Contains(out, "Added migrations/V3__authz_init.sql") || !strings.Contains(out, "tegel migrations jobs") {
		t.Fatalf("%q %v", out, err)
	}
	if got := files(); got != "V1__audit_init.sql V2__audit_more.sql V3__authz_init.sql" {
		t.Fatal(got)
	}
}

func TestMigrationsCopiesModuleMigrations(t *testing.T) {
	dir := moduleService(t, map[string][]string{"migrate": nil, "audit": {"V1__audit_init.sql"}})
	writeFile(t, dir, "migrations/V1__init.sql", "-- app\n")
	out, err := runCLI(t, "migrations", "audit", "--dir", dir)
	if err != nil || !strings.Contains(out, "migrations/V2__audit_init.sql") {
		t.Fatalf("%q %v", out, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "migrations", "V2__audit_init.sql")); err != nil {
		t.Fatal(err)
	}
	if out, err = runCLI(t, "migrations", "--dir", dir); err != nil || !strings.Contains(out, "up to date") {
		t.Fatalf("again: %q %v", out, err)
	}
}

// sync is migrations and the browser files of modules.
func TestSync(t *testing.T) {
	dir := moduleService(t, map[string][]string{"migrate": nil, "audit": {"V1__audit_init.sql", "V2__audit_more.sql"}, "sse": nil})
	writeFile(t, dir, "migrations/V1__audit_init.sql", "-- audit\n")
	gomod, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	_, after, _ := strings.Cut(string(gomod), "modules/sse => ")
	sse, _, _ := strings.Cut(after, "\n")
	writeFile(t, sse, "browser/sse.js", "export {};\n")
	writeFile(t, dir, "web/package.json", "{}\n")
	out, err := runCLI(t, "sync", "--dir", dir)
	if err != nil || !strings.Contains(out, "Added migrations/V2__audit_more.sql") || !strings.Contains(out, "Wrote web/src/tegel/sse.js") {
		t.Fatalf("%q %v", out, err)
	}
	if out, err = runCLI(t, "sync", "--dir", dir); err != nil || strings.Contains(out, "Wrote") || !strings.Contains(out, "Browser files are up to date") {
		t.Fatalf("again: %q %v", out, err)
	}
	writeFile(t, dir, "web/src/tegel/sse.js", "mine();\n")
	if out, err = runCLI(t, "sync", "--dir", dir); err != nil || !strings.Contains(out, "web/src/tegel/sse.js was edited") {
		t.Fatalf("edited: %q %v", out, err)
	}
}

// Every outcome for a component has its own line.
func TestSyncComponents(t *testing.T) {
	dir := moduleService(t, map[string][]string{"ui": nil})
	gomod, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	_, after, _ := strings.Cut(string(gomod), "modules/ui => ")
	ui, _, _ := strings.Cut(after, "\n")
	for _, name := range []string{"browser/ui/A.svelte", "browser/ui/B.svelte", "browser/ui/C.svelte", "starter/theme.css"} {
		writeFile(t, ui, name, name+"\n")
	}
	sync := func(want ...string) {
		t.Helper()
		out, err := runCLI(t, "sync", "--dir", dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range want {
			if !strings.Contains(out, w) {
				t.Errorf("no %q in %q", w, out)
			}
		}
	}
	writeFile(t, dir, "web/package.json", "{}\n")
	sync("components of modules/ui are not copied")
	writeFile(t, dir, "web/package.json", `{"devDependencies": {"svelte": "5"}}`)
	sync("Wrote web/src/tegel/ui/A.svelte", "Wrote web/src/theme.css")
	b, err := os.ReadFile(filepath.Join(dir, "web/src/tegel/ui/B.svelte"))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "web/src/tegel/ui/B.svelte", string(b)+"mine\n")
	for _, name := range []string{"A", "B"} {
		if err := os.Remove(filepath.Join(ui, "browser", "ui", name+".svelte")); err != nil {
			t.Fatal(err)
		}
	}
	sync("Removed web/src/tegel/ui/A.svelte", "web/src/tegel/ui/B.svelte was edited, so it is left as it is, but tegel no longer has it")
}

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
