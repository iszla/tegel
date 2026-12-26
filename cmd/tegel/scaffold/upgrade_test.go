package scaffold_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/mod/module"
	"golang.org/x/mod/zip"

	"github.com/iszla/tegel/cmd/tegel/catalog"
	"github.com/iszla/tegel/cmd/tegel/scaffold"
)

const repo = "github.com/iszla/tegel/"

func put(t *testing.T, dir, name, content string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func get(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name))) //nolint:gosec // a test's own file
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// proxy is a module proxy in a folder.
type proxy struct {
	t   *testing.T
	dir string
}

func newProxy(t *testing.T) proxy {
	p := proxy{t, t.TempDir()}
	t.Setenv("GOPROXY", "file://"+filepath.ToSlash(p.dir))
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOPRIVATE", "")
	t.Setenv("GOMODCACHE", t.TempDir())
	t.Setenv("GOFLAGS", "-modcacherw") // so that the test can clean up
	return p
}

// release publishes a version of a tegel module with one package.
func (p proxy) release(mod, version, code string, migrations ...string) {
	p.t.Helper()
	path, src := repo+mod, p.t.TempDir()
	put(p.t, src, "go.mod", "module "+path+"\n\ngo 1.27\n")
	put(p.t, src, "x.go", "package "+filepath.Base(mod)+"\n\n"+code+"\n")
	for _, m := range migrations {
		put(p.t, src, "migrations/"+m, "SELECT 1;\n")
	}
	at := path + "/@v/" + version
	put(p.t, p.dir, at+".info", fmt.Sprintf(`{"Version":%q}`, version))
	put(p.t, p.dir, at+".mod", get(p.t, src, "go.mod"))
	list := filepath.Join(p.dir, filepath.FromSlash(path), "@v", "list")
	old, _ := os.ReadFile(list) //nolint:gosec // a test's own file
	put(p.t, p.dir, path+"/@v/list", string(old)+version+"\n")
	z, err := os.Create(filepath.Join(p.dir, filepath.FromSlash(at)+".zip")) //nolint:gosec // a test's own file
	if err != nil {
		p.t.Fatal(err)
	}
	if err := zip.CreateFromDir(z, module.Version{Path: path, Version: version}, src); err != nil {
		p.t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		p.t.Fatal(err)
	}
}

// service uses audit, whose tables it has, and builds with authz, whose
// tables it left out.
func (p proxy) service() string {
	p.t.Helper()
	p.release("modules/migrate", "v0.1.0", "func Run() {}")
	p.release("modules/audit", "v0.4.0", "func Log() {}", "V1__audit_init.sql")
	p.release("modules/authz", "v0.1.0", "func New() {}", "V1__authz_init.sql")
	dir := p.t.TempDir()
	put(p.t, dir, "go.mod", "module example.com/shop\n\ngo 1.27\n\nrequire (\n\t"+
		repo+"modules/audit v0.4.0\n\t"+repo+"modules/authz v0.1.0\n\t"+repo+"modules/migrate v0.1.0\n)\n")
	put(p.t, dir, "main.go", "package main\n\nimport (\n\t\""+repo+"modules/audit\"\n\t\""+repo+"modules/authz\"\n\t\""+repo+
		"modules/migrate\"\n)\n\nfunc main() { audit.Log(); authz.New(); migrate.Run() }\n")
	put(p.t, dir, "migrations/V1__init.sql", "SELECT 1;\n")
	put(p.t, dir, "migrations/V2__audit_init.sql", "SELECT 1;\n")
	var out bytes.Buffer
	if err := scaffold.Finalize(context.Background(), dir, &catalog.Catalog{}, scaffold.Options{}, scaffold.FinalizeOptions{Stdout: &out, Stderr: &out}); err != nil {
		p.t.Fatalf("%v\n%s", err, &out)
	}
	// Finalize copies what the service then chose to leave out.
	if err := os.Remove(filepath.Join(dir, "migrations", "V3__authz_init.sql")); err != nil {
		p.t.Fatal(err)
	}
	return dir
}

func upgrade(dir string, versions map[string]string) (string, error) {
	train := catalog.Train{Train: "v0.5.0", Modules: map[string]string{}}
	for mod, v := range versions {
		train.Modules[repo+mod] = v
	}
	var out bytes.Buffer
	err := scaffold.Upgrade(context.Background(), dir, &catalog.Catalog{Train: train}, scaffold.FinalizeOptions{Stdout: &out, Stderr: &out})
	return out.String(), err
}

func TestUpgrade(t *testing.T) {
	p := newProxy(t)
	dir := p.service()
	p.release("cmd/tegel", "v0.3.0", "")
	p.release("modules/audit", "v0.5.0", "func Log() {}", "V1__audit_init.sql", "V2__audit_more.sql")
	p.release("modules/authz", "v0.2.0", "func New() {}", "V1__authz_init.sql", "V2__authz_more.sql")
	train := map[string]string{"cmd/tegel": "v0.3.0", "modules/audit": "v0.5.0", "modules/authz": "v0.2.0", "modules/migrate": "v0.0.9"}

	out, err := upgrade(dir, train)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	mod := get(t, dir, "go.mod")
	for _, want := range []string{"modules/audit v0.5.0", "modules/authz v0.2.0", "modules/migrate v0.1.0"} { // never down
		if !strings.Contains(mod, want) {
			t.Errorf("no %s in\n%s", want, mod)
		}
	}
	if strings.Contains(get(t, dir, "go.sum"), "audit v0.4.0") {
		t.Error("go.sum isn't tidy")
	}
	get(t, dir, "migrations/V3__audit_more.sql")
	if got, _ := filepath.Glob(filepath.Join(dir, "migrations", "*authz*")); got != nil {
		t.Errorf("tables that the service left out came back: %v", got)
	}
	for _, want := range []string{"tegel v0.5.0", "modules/audit v0.4.0 → v0.5.0", "without the migrations of modules/authz", "The code compiles"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if out, err = upgrade(dir, train); err != nil || !strings.Contains(out, "are those of tegel v0.5.0") || strings.Contains(out, "Added") {
		t.Errorf("again: %v\n%s", err, out)
	}
}

func TestUpgradeWithAnOldTegelChangesNothing(t *testing.T) {
	p := newProxy(t)
	dir := p.service()
	p.release("cmd/tegel", "v0.4.0", "")
	p.release("modules/audit", "v0.5.0", "func Log() {}")
	was := get(t, dir, "go.mod")
	_, err := upgrade(dir, map[string]string{"cmd/tegel": "v0.3.0", "modules/audit": "v0.5.0"})
	if err == nil || !strings.Contains(err.Error(), "cmd/tegel@latest upgrade") || get(t, dir, "go.mod") != was {
		t.Fatalf("%v\n%s", err, get(t, dir, "go.mod"))
	}
}

func TestUpgradeToAMissingVersionPutsGoModBack(t *testing.T) {
	p := newProxy(t)
	dir := p.service()
	mod, sum := get(t, dir, "go.mod"), get(t, dir, "go.sum")
	out, err := upgrade(dir, map[string]string{"modules/audit": "v0.9.0"})
	if err == nil || !strings.Contains(out, "v0.9.0") {
		t.Fatalf("%v\n%s", err, out)
	}
	if get(t, dir, "go.mod") != mod || get(t, dir, "go.sum") != sum {
		t.Fatal("go.mod or go.sum changed")
	}
}

func TestUpgradeTellsWhenTheCodeMustChange(t *testing.T) {
	p := newProxy(t)
	dir := p.service()
	p.release("modules/audit", "v0.5.0", "func Log(string) {}", "V1__audit_init.sql")
	out, err := upgrade(dir, map[string]string{"modules/audit": "v0.5.0"})
	if err == nil || !strings.Contains(err.Error(), "CHANGELOG.md") || !strings.Contains(out, "not enough arguments in call to audit.Log") {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(get(t, dir, "go.mod"), "audit v0.5.0") {
		t.Error("the upgrade was undone")
	}
}

func TestUpgradeLeavesReplacedModules(t *testing.T) {
	p := newProxy(t)
	dir := p.service()
	local := t.TempDir()
	put(t, local, "go.mod", "module "+repo+"modules/audit\n\ngo 1.27\n")
	put(t, local, "x.go", "package audit\n\nfunc Log() {}\n")
	put(t, dir, "go.mod", get(t, dir, "go.mod")+"\nreplace "+repo+"modules/audit => "+filepath.ToSlash(local)+"\n")
	out, err := upgrade(dir, map[string]string{"modules/audit": "v0.5.0"})
	if err != nil || !strings.Contains(out, "modules/audit has a replace") || !strings.Contains(get(t, dir, "go.mod"), "audit v0.4.0") {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestUpgradeNeedsAReleasedTegel(t *testing.T) {
	err := scaffold.Upgrade(context.Background(), bareService(t), &catalog.Catalog{}, scaffold.FinalizeOptions{})
	if err == nil {
		t.Fatal("a development version has no versions")
	}
}
