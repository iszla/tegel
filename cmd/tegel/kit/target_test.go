package kit_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iszla/tegel/cmd/tegel/catalog"
	"github.com/iszla/tegel/cmd/tegel/kit"
)

func catalogWith(t *testing.T, train map[string]string) *catalog.Catalog {
	t.Helper()
	c, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	c.Train = catalog.Train{Train: "v0.9.0", Modules: train}
	return c
}

// service writes a minimal service: go.mod requiring the given tegel
// module dirs at v, and migrations.
func service(t *testing.T, v string, mods []string, migrations ...string) string {
	t.Helper()
	dir := t.TempDir()
	gm := "module github.com/acme/shop\n\ngo 1.27\n\nrequire (\n"
	for _, m := range mods {
		gm += "\tgithub.com/iszla/tegel/" + m + " " + v + "\n"
	}
	gm += ")\n"
	write(t, dir, "go.mod", gm)
	for _, m := range migrations {
		write(t, dir, "migrations/"+m, "-- x\n")
	}
	return dir
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

var greetModules = []string{"core", "modules/db/sqlite", "modules/migrate", "modules/ssr"}

func TestOpenAndCheck(t *testing.T) {
	c := catalogWith(t, map[string]string{"github.com/iszla/tegel/modules/ssr": "v0.3.0"})
	k, _ := load(t).Get("greet")

	tg, err := kit.Open(service(t, "v0.3.0", greetModules, "V1__init.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if tg.Module != "github.com/acme/shop" || strings.Join(tg.Migrations, ",") != "V1__init.sql" {
		t.Fatalf("got %+v", tg)
	}
	if err := tg.Check(k, c); err != nil {
		t.Fatalf("complete service: %v", err)
	}

	tg, _ = kit.Open(service(t, "v0.3.0", []string{"core", "modules/db/sqlite"}))
	if err := tg.Check(k, c); err == nil || !strings.Contains(err.Error(), "migrate") || !strings.Contains(err.Error(), "ssr") {
		t.Fatalf("missing modules must be named: %v", err)
	}

	tg, _ = kit.Open(service(t, "v0.2.0", greetModules))
	if err := tg.Check(k, c); err == nil || !strings.Contains(err.Error(), "modules/ssr v0.2.0") || !strings.Contains(err.Error(), "v0.3.0") {
		t.Fatalf("too-old tegel must be named: %v", err)
	}
}

func TestAddWritesFilesAndRecord(t *testing.T) {
	c := catalogWith(t, nil)
	k, _ := load(t).Get("greet")
	dir := service(t, "v0.3.0", greetModules, "V1__init.sql")
	tg, _ := kit.Open(dir)
	if err := tg.Add("v0.9.0", k); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"internal/greet/greet.go", "views/templates/greet/hi.html", "migrations/V2__greet_init.sql", "migrations/V3__greet_more.sql"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
	}
	b, err := os.ReadFile(filepath.Join(dir, ".tegel", "kits.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rec kit.Record
	if err := json.Unmarshal(b, &rec); err != nil {
		t.Fatal(err)
	}
	if len(rec.Kits) != 1 || rec.Kits[0].ID != "greet" || rec.Kits[0].Tegel != "v0.9.0" || !strings.HasPrefix(rec.Kits[0].Files["migrations/V2__greet_init.sql"], "sha256:") {
		t.Fatalf("record: %s", b)
	}

	tg, _ = kit.Open(dir)
	if !tg.Has("greet") {
		t.Fatal("Has must read the record")
	}
	if err := tg.Check(k, c); err == nil || !strings.Contains(err.Error(), "already") {
		t.Fatalf("adding twice: %v", err)
	}
}

func TestAddNeverOverwrites(t *testing.T) {
	k, _ := load(t).Get("greet")
	dir := service(t, "v0.3.0", greetModules)
	write(t, dir, "internal/greet/greet.go", "package greet // mine\n")
	tg, _ := kit.Open(dir)
	if err := tg.Add("v0.9.0", k); err == nil || !strings.Contains(err.Error(), "internal/greet/greet.go") {
		t.Fatalf("want a conflict, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "views/templates/greet/hi.html")); err == nil {
		t.Fatal("nothing may be written when any file conflicts")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "internal/greet/greet.go")); !strings.Contains(string(b), "mine") {
		t.Fatal("overwrote the developer's file")
	}
}

func TestWiring(t *testing.T) {
	k, _ := load(t).Get("greet")
	w, err := k.Wiring("github.com/acme/shop")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"github.com/acme/shop/internal/greet"`, "greet.New(app, db, pages)",
		"web/src/main.ts",
		"\tif (/^\\/hello(\\/|$)/.test(window.location.pathname)) {\n\t  // The greeting at /hello, loaded only there\n",
		"\t  const { Greet } = await import(\"./greet\");\n\t  mount(Greet, { target });\n\t} else {\n",
		`const { default: App } = await import("./App.svelte");`, "task web:api",
	} {
		if !strings.Contains(w, want) {
			t.Fatalf("missing %q in:\n%s", want, w)
		}
	}
}

// The workspace needs its texts compiled, and its kits are added to it.
func TestWiringOfTheWorkspace(t *testing.T) {
	k := &kit.Kit{}
	k.Web = &kit.Screen{Component: "Workspace", From: "./workspace", Path: "^/app", Areas: true}
	area := &kit.Kit{}
	area.Area = &kit.Area{Export: "crm", From: "./crm"}
	for want, k := range map[string]*kit.Kit{
		"mount(Workspace, { target, props: { areas } });": k,
		"lingui()":       k,
		"lingui extract": k,
		"last in the Promise.all that loads the workspace:\n\timport(\"./crm\").then((m) => m.crm),\n": area,
	} {
		if w, err := k.Wiring("example.com/shop"); err != nil || !strings.Contains(w, want) {
			t.Errorf("missing %q in:\n%s%v", want, w, err)
		}
	}
}

// Adding a kit never downgrades what the service already requires.
func TestGoGetKeepsNewerServiceVersions(t *testing.T) {
	k, _ := load(t).Get("greet") // requires github.com/google/uuid v1.6.0
	for have, want := range map[string]string{
		"":       "github.com/google/uuid@v1.6.0",
		"v1.5.0": "github.com/google/uuid@v1.6.0",
		"v1.6.0": "",
		"v1.7.0": "",
	} {
		dir := service(t, "v0.3.0", greetModules)
		if have != "" {
			b, _ := os.ReadFile(filepath.Join(dir, "go.mod"))
			write(t, dir, "go.mod", string(b)+"require github.com/google/uuid "+have+"\n")
		}
		tg, err := kit.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(tg.GoGet(k), " "); got != want {
			t.Errorf("service has %q: GoGet = %q, want %q", have, got, want)
		}
	}
}

// auth-tokens shares modules/auth with auth, so go.mod can't tell whether
// a service has it: main.go must create the tokens. A module that is only
// an indirect requirement isn't part of the service either.
func TestCheckLooksPastSharedAndIndirectModules(t *testing.T) {
	c := catalogWith(t, nil)
	k := &kit.Kit{}
	k.ID = "tracker"
	k.Requires.Modules = []string{"auth-tokens", "markdown"}
	gomod := "module github.com/acme/shop\n\ngo 1.27\n\nrequire (\n" +
		"\tgithub.com/iszla/tegel/modules/auth v0.3.0\n" +
		"\tgithub.com/iszla/tegel/modules/auth/local v0.3.0\n" +
		"\tgithub.com/iszla/tegel/modules/markdown v0.3.0 // indirect\n)\n"

	dir := t.TempDir()
	write(t, dir, "go.mod", gomod)
	write(t, dir, "main.go", "package main\n\nfunc wire() {\n\tauthn := auth.New(app, auth.Session(sm))\n}\n")
	tg, err := kit.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	err = tg.Check(k, c)
	if err == nil || !strings.Contains(err.Error(), "auth-tokens") || !strings.Contains(err.Error(), "markdown") {
		t.Fatalf("want auth-tokens and markdown missing, got %v", err)
	}

	dir = t.TempDir()
	write(t, dir, "go.mod", strings.Replace(gomod, " // indirect", "", 1))
	write(t, dir, "main.go", "package main\n\nfunc wire() {\n\ttokens := auth.NewTokens(app, db)\n}\n")
	tg, _ = kit.Open(dir)
	if err := tg.Check(k, c); err != nil {
		t.Fatalf("service with tokens wired: %v", err)
	}
}
