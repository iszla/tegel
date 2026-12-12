package kit_test

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/iszla/tegel/cmd/tegel/kit"
)

// greet is a tiny kit: a package importing its own subpackage, a template,
// a React screen and two migrations.
func greet() fstest.MapFS {
	return fstest.MapFS{
		"greet/kit.yaml": {Data: []byte(`id: greet
title: Greeting
description: Says hello.
requires:
  modules: [migrate, ssr]
copy: [internal/greet, views/templates/greet, web/src/greet]
imports: ["{{.Module}}/internal/greet"]
wire: |
  greet.New(app, db, pages)
web:
  comment: The greeting at /hello, loaded only there
  component: Greet
  from: ./greet
  path: '^\/hello(\/|$)'
npm: ["left-pad@1.3.0"]
`)},
		"greet/go.mod": {Data: []byte(`module example.com/greetkit

go 1.27

require (
	github.com/iszla/tegel/core v0.0.0
	github.com/google/uuid v1.6.0
	golang.org/x/text v0.30.0 // indirect
)

replace github.com/iszla/tegel/core => ../../core
`)},
		"greet/main.go":                          {Data: []byte("package main\n\nfunc main() {}\n")},
		"greet/internal/greet/greet.go":          {Data: []byte("package greet\n\nimport (\n\t\"fmt\"\n\n\t\"example.com/greetkit/internal/greet/store\"\n)\n\nvar _ = fmt.Sprint(store.X)\n")},
		"greet/internal/greet/store/store.go":    {Data: []byte("package store\n\n// X is example.com/greetkit/internal/greet/store in a comment.\nconst X = 1\n")},
		"greet/internal/greet/CLAUDE.md":         {Data: []byte("@README.md\n")},
		"greet/views/templates/greet/hi.html":    {Data: []byte("<p>hi</p>\n")},
		"greet/web/src/greet/Greet.tsx":          {Data: []byte("export function Greet() { return null; }\n")},
		"greet/migrations/V1__greet_init.sql":    {Data: []byte("CREATE TABLE greet_hellos (tenant_id TEXT NOT NULL);\n")},
		"greet/migrations/V2__greet_more.sql":    {Data: []byte("ALTER TABLE greet_hellos ADD COLUMN n INT;\n")},
		"greet/migrations/migrations.go":         {Data: []byte("package migrations\n")},
		"greet/views/templates/other/x.html":     {Data: []byte("not copied\n")},
		"social/kit.yaml":                        {Data: []byte("id: social\ntitle: Social\ndescription: d\nrequires:\n  kits: [profiles]\ncopy: [internal/social]\n")},
		"social/go.mod":                          {Data: []byte("module example.com/socialkit\n\ngo 1.27\n")},
		"social/internal/social/social.go":       {Data: []byte("package social\n")},
		"profiles/kit.yaml":                      {Data: []byte("id: profiles\ntitle: Profiles\ndescription: d\ncopy: [internal/profiles]\n")},
		"profiles/go.mod":                        {Data: []byte("module example.com/profileskit\n\ngo 1.27\n")},
		"profiles/internal/profiles/profiles.go": {Data: []byte("package profiles\n")},
	}
}

func load(t *testing.T) *kit.Set {
	t.Helper()
	s, err := kit.Load(greet())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestLoad(t *testing.T) {
	s := load(t)
	k, ok := s.Get("greet")
	if !ok {
		t.Fatal("greet missing")
	}
	if k.Title != "Greeting" || k.SourceModule != "example.com/greetkit" || !strings.Contains(k.Wire, "greet.New") {
		t.Fatalf("got %+v", k.Manifest)
	}
	if got := strings.Join(k.GoGet(), " "); got != "github.com/google/uuid@v1.6.0" {
		t.Fatalf("GoGet = %q: direct third-party requires only", got)
	}
	if got := strings.Join(s.IDs(), ","); got != "greet,profiles,social" {
		t.Fatalf("IDs = %s", got)
	}
}

func TestResolvePutsRequiredKitsFirst(t *testing.T) {
	s := load(t)
	ks, err := s.Resolve([]string{"social", "greet"})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, k := range ks {
		ids = append(ids, k.ID)
	}
	if strings.Join(ids, ",") != "profiles,social,greet" {
		t.Fatalf("got %v", ids)
	}
	if _, err := s.Resolve([]string{"nope"}); err == nil || !strings.Contains(err.Error(), "greet") {
		t.Fatalf("unknown kit must list the available ones: %v", err)
	}
}

func TestInvalidManifests(t *testing.T) {
	for name, edit := range map[string]func(fstest.MapFS){
		"id mismatch": func(f fstest.MapFS) {
			f["profiles/kit.yaml"].Data = []byte("id: other\ntitle: t\ndescription: d\ncopy: [internal/profiles]\n")
		},
		"missing copy path": func(f fstest.MapFS) {
			f["profiles/kit.yaml"].Data = []byte("id: profiles\ntitle: t\ndescription: d\ncopy: [internal/nope]\n")
		},
		"escaping copy path": func(f fstest.MapFS) {
			f["profiles/kit.yaml"].Data = []byte("id: profiles\ntitle: t\ndescription: d\ncopy: [../greet]\n")
		},
		"copies go.mod": func(f fstest.MapFS) {
			f["profiles/kit.yaml"].Data = []byte("id: profiles\ntitle: t\ndescription: d\ncopy: [go.mod]\n")
		},
		"migration not named": func(f fstest.MapFS) { f["greet/migrations/V3__other.sql"] = &fstest.MapFile{Data: []byte("x")} },
		"unknown kit needed": func(f fstest.MapFS) {
			f["social/kit.yaml"].Data = []byte("id: social\ntitle: t\ndescription: d\nrequires:\n  kits: [ghost]\ncopy: [internal/social]\n")
		},
		"no go.mod": func(f fstest.MapFS) { delete(f, "profiles/go.mod") },
	} {
		t.Run(name, func(t *testing.T) {
			f := greet()
			edit(f)
			if _, err := kit.Load(f); err == nil {
				t.Fatal("want an error")
			}
		})
	}
}

func TestPlanRewritesImportsAndRenumbersMigrations(t *testing.T) {
	k, _ := load(t).Get("greet")
	files, err := k.Plan(kit.Service{Module: "github.com/acme/shop", Migrations: []string{"V1__init.sql", "V7__orders.sql", "R__view.sql"}})
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for p := range files {
		paths = append(paths, p)
	}
	want := map[string]bool{
		"internal/greet/greet.go": true, "internal/greet/store/store.go": true, "internal/greet/CLAUDE.md": true,
		"views/templates/greet/hi.html": true, "web/src/greet/Greet.tsx": true,
		"migrations/V8__greet_init.sql": true, "migrations/V9__greet_more.sql": true,
	}
	if len(files) != len(want) {
		t.Fatalf("got %v", paths)
	}
	for p := range want {
		if _, ok := files[p]; !ok {
			t.Fatalf("missing %s in %v", p, paths)
		}
	}
	g := string(files["internal/greet/greet.go"])
	if !strings.Contains(g, `"github.com/acme/shop/internal/greet/store"`) || strings.Contains(g, "greetkit") {
		t.Fatalf("import not rewritten:\n%s", g)
	}
	if s := string(files["internal/greet/store/store.go"]); !strings.Contains(s, "example.com/greetkit/internal/greet/store in a comment") {
		t.Fatalf("only imports are rewritten, not comments:\n%s", s)
	}
}

// Service versions follow migrate's grammar: dotted versions continue
// after their major version; anything else is refused, not guessed around.
func TestPlanNumbersAfterServiceMigrations(t *testing.T) {
	k, _ := load(t).Get("greet")
	if _, err := k.Plan(kit.Service{Module: "github.com/acme/shop", Migrations: []string{"V1a__point.sql"}}); err == nil {
		t.Fatal("a version migrate can't read must be refused")
	}
	files, err := k.Plan(kit.Service{Module: "github.com/acme/shop", Migrations: []string{"V1__init.sql", "archive/V1_1__point.sql"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := files["migrations/V2__greet_init.sql"]; !ok {
		t.Fatalf("V1_1 continues at V2: %v", slices.Sorted(maps.Keys(files)))
	}
	files, err = k.Plan(kit.Service{Module: "github.com/acme/shop"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := files["migrations/V1__greet_init.sql"]; !ok {
		t.Fatal("a service without migrations starts at V1")
	}
}

func TestExportedCopyLoadsAndPlansTheSame(t *testing.T) {
	k, _ := load(t).Get("greet")
	files, err := k.Export()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := files["go.mod"]; ok {
		t.Fatal("an exported go.mod would stop the CLI from embedding the kit")
	}
	for _, p := range []string{"kit.yaml", "go.mod.kit", "internal/greet/greet.go", "migrations/V1__greet_init.sql"} {
		if _, ok := files[p]; !ok {
			t.Fatalf("export lacks %s", p)
		}
	}
	for _, p := range []string{"main.go", "migrations/migrations.go", "views/templates/other/x.html"} {
		if _, ok := files[p]; ok {
			t.Fatalf("export has %s, which is not copied", p)
		}
	}
	exported := fstest.MapFS{}
	for p, b := range files {
		exported["greet/"+p] = &fstest.MapFile{Data: b}
	}
	s, err := kit.Load(exported)
	if err != nil {
		t.Fatal(err)
	}
	e, _ := s.Get("greet")
	svc := kit.Service{Module: "github.com/acme/shop"}
	a, _ := k.Plan(svc)
	b, err := e.Plan(svc)
	if err != nil || len(a) != len(b) || e.SourceModule != k.SourceModule {
		t.Fatalf("plans differ: %v %d %d", err, len(a), len(b))
	}
}

// A kit's folder is a complete service, so it holds a copy of the kits it
// requires (ADR-0024).
func TestVendoredHoldsTheRequiredKits(t *testing.T) {
	f := greet()
	f["greet/kit.yaml"].Data = []byte(strings.Replace(string(f["greet/kit.yaml"].Data), "requires:\n", "requires:\n  kits: [social]\n", 1))
	f["social/internal/social/social.go"].Data = []byte("package social\n\nimport _ \"example.com/socialkit/internal/profiles\"\n")
	f["profiles/migrations/V1__profiles_init.sql"] = &fstest.MapFile{Data: []byte("CREATE TABLE profiles_x (n INT);\n")}
	f["social/migrations/V1__social_init.sql"] = &fstest.MapFile{Data: []byte("CREATE TABLE social_x (n INT);\n")}
	f["social/migrations/V2__social_more.sql"] = &fstest.MapFile{Data: []byte("CREATE TABLE social_y (n INT);\n")}
	s, err := kit.Load(f)
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.Vendored("greet")
	if err != nil {
		t.Fatal(err)
	}
	// Migrations run before the kit's own V1 and never take its numbers.
	want := []string{
		"internal/profiles/profiles.go", "internal/social/social.go",
		"migrations/required/V0_1_1__profiles_init.sql",
		"migrations/required/V0_2_1__social_init.sql", "migrations/required/V0_2_2__social_more.sql",
	}
	if got := slices.Sorted(maps.Keys(v.Files)); !slices.Equal(got, want) {
		t.Fatalf("got %v", got)
	}
	if g := string(v.Files["internal/social/social.go"]); !strings.Contains(g, `"example.com/greetkit/internal/profiles"`) {
		t.Fatalf("import not rewritten:\n%s", g)
	}
	if want := []string{"internal/profiles", "internal/social", "migrations/required"}; !slices.Equal(v.Paths, want) {
		t.Fatalf("paths %v: everything below them belongs to the required kits", v.Paths)
	}
	if v, err := s.Vendored("profiles"); err != nil || len(v.Files)+len(v.Paths) != 0 {
		t.Fatalf("a kit without requirements holds nothing: %v %v", v, err)
	}
	// The copies aren't part of what the CLI ships for greet.
	for p, b := range v.Files {
		f["greet/"+p] = &fstest.MapFile{Data: b}
	}
	if s, err = kit.Load(f); err != nil {
		t.Fatal(err)
	}
	k, _ := s.Get("greet")
	files, err := k.Export()
	if err != nil {
		t.Fatal(err)
	}
	for p := range v.Files {
		if _, ok := files[p]; ok {
			t.Fatalf("export has the copy %s", p)
		}
	}
}

func TestCopyPathsOfRequiredKitsMustNotOverlap(t *testing.T) {
	f := greet()
	f["social/kit.yaml"].Data = []byte("id: social\ntitle: Social\ndescription: d\nrequires:\n  kits: [profiles]\ncopy: [internal]\n")
	if _, err := kit.Load(f); err == nil || !strings.Contains(err.Error(), "internal/profiles") {
		t.Fatalf("got %v", err)
	}
}
