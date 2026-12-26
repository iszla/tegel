package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iszla/tegel/cmd/tegel/kit"
)

func runWithKits(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := run(args, strings.NewReader(""), &out, &out, console{kits: os.DirFS("kit/testdata/kits")})
	return out.String(), err
}

func TestKitsLists(t *testing.T) {
	out, err := runWithKits(t, "kits")
	if err != nil || !strings.Contains(out, "greet") || !strings.Contains(out, "Greeting") {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(out, "needs: migrate,ssr") {
		t.Errorf("want the modules each kit needs, got:\n%s", out)
	}
}

func TestNewWithKitWiresAndRecordsIt(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shop")
	out, err := runWithKits(t, "new", dir, "--module", "github.com/acme/shop", "--kit", "greet", "--skip-install", "--yes")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	main, _ := os.ReadFile(filepath.Join(dir, "main.go"))
	for _, want := range []string{`"github.com/acme/shop/internal/greet"`, "greet.New(app, db, pages)", "migrate.New(", "ssr.New("} {
		if !bytes.Contains(main, []byte(want)) {
			t.Errorf("main.go lacks %q (the kit and the modules it requires):\n%s", want, main)
		}
	}
	for _, p := range []string{"internal/greet/greet.go", "views/templates/greet/hi.html", "migrations/V1__init.sql", "migrations/V2__greet_hellos.sql"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	var rec kit.Record
	b, _ := os.ReadFile(filepath.Join(dir, ".tegel", "kits.json"))
	if err := json.Unmarshal(b, &rec); err != nil || len(rec.Kits) != 1 || rec.Kits[0].ID != "greet" {
		t.Fatalf("kits.json: %v %s", err, b)
	}
	if !strings.Contains(out, "greet") {
		t.Errorf("output should name the kit:\n%s", out)
	}
}

func TestAddKitToExistingService(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shop")
	if out, err := runWithKits(t, "new", dir, "--module", "github.com/acme/shop", "--with", "migrate,ssr", "--skip-install"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	before, _ := os.ReadFile(filepath.Join(dir, "main.go"))
	out, err := runWithKits(t, "add", "kit", "greet", "--dir", dir, "--skip-install", "--yes")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{`"github.com/acme/shop/internal/greet"`, "greet.New(app, db, pages)", "doesn't edit your code"} {
		if !strings.Contains(out, want) {
			t.Errorf("wiring output lacks %q:\n%s", want, out)
		}
	}
	after, _ := os.ReadFile(filepath.Join(dir, "main.go"))
	if !bytes.Equal(before, after) {
		t.Fatal("add kit must not edit main.go")
	}
	if _, err := os.Stat(filepath.Join(dir, "migrations", "V2__greet_hellos.sql")); err != nil {
		t.Fatal(err)
	}
	if out, err := runWithKits(t, "add", "kit", "greet", "--dir", dir, "--skip-install", "--yes"); err == nil || !strings.Contains(err.Error(), "already") {
		t.Fatalf("adding twice: %v\n%s", err, out)
	}
}

func TestAddKitRefusesServiceWithoutItsModules(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shop")
	if out, err := runWithKits(t, "new", dir, "--module", "github.com/acme/shop", "--with", "openapi", "--skip-install"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	_, err := runWithKits(t, "add", "kit", "greet", "--dir", dir, "--skip-install", "--yes")
	if err == nil || !strings.Contains(err.Error(), "migrate") || !strings.Contains(err.Error(), "ssr") {
		t.Fatalf("want the missing modules named, got %v", err)
	}
	if !strings.Contains(err.Error(), "tegel new <dir> --kit greet") {
		t.Errorf("want the way to get a service with the kit, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "internal", "greet")); err == nil {
		t.Fatal("nothing may be copied when a check fails")
	}
}

// A kit's Svelte screens would do nothing in a frontend made with React, as
// services had before Svelte.
func TestAddKitWithScreensNeedsSvelte(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "svc")
	with := "migrate,ssr,spa,openapi,images,storage,jobs,keyring,tenant,auth-local,authz"
	if out, err := runCLI(t, "new", dir, "--module", "example.com/svc", "--with", with, "--skip-install"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	writeFile(t, dir, "web/package.json", `{"dependencies": {"react": "19"}}`)
	_, err := runCLI(t, "add", "kit", "blog", "--dir", dir, "--skip-install", "--yes")
	if err == nil || !strings.Contains(err.Error(), "Svelte") || !strings.Contains(err.Error(), "tegel new <dir> --kit blog") {
		t.Fatalf("want the reason and the way to get a service with the kit, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "internal", "blog")); err == nil {
		t.Error("the kit was copied")
	}
}

func TestUnknownKit(t *testing.T) {
	_, err := runWithKits(t, "new", filepath.Join(t.TempDir(), "x"), "--module", "example.com/x", "--kit", "ghost", "--skip-install", "--yes")
	if err == nil || !strings.Contains(err.Error(), "greet") {
		t.Fatalf("want the available kits listed, got %v", err)
	}
}

func TestAddKitsCopyNothingWhenAnyWouldOverwrite(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "svc")
	with := "migrate,ssr,spa,openapi,images,storage,jobs,keyring,tenant,auth-local,auth-tokens,audit,authz,live,inbox,markdown,webhooks,i18n,automations,mcp"
	if out, err := runCLI(t, "new", dir, "--module", "example.com/svc", "--with", with, "--skip-install"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	// go.mod lacks modules that aren't released yet, until it is tidied.
	mod, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"automations", "mcp"} {
		if !bytes.Contains(mod, []byte("modules/"+m+" ")) {
			mod = append(mod, "\nrequire github.com/iszla/tegel/modules/"+m+" v0.0.0\n"...)
		}
	}
	writeFile(t, dir, "go.mod", string(mod))
	writeFile(t, dir, "internal/tracker/api_apps.go", "package tracker // mine\n")
	out, err := runCLI(t, "add", "kit", "blog,tracker", "--dir", dir, "--skip-install", "--yes")
	if err == nil || !strings.Contains(err.Error(), "internal/tracker/api_apps.go") {
		t.Fatalf("want the conflict named, got %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "internal", "blog")); err == nil {
		t.Error("blog was copied although tracker conflicts")
	}
	if _, err := os.Stat(filepath.Join(dir, ".tegel", "kits.json")); err == nil {
		t.Error("a kit was recorded although tracker conflicts")
	}
}

func TestEmbeddedBlogKitRenders(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "news")
	out, err := runCLI(t, "new", dir, "--module", "github.com/acme/news", "--kit", "blog", "--skip-install", "--yes")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	main, _ := os.ReadFile(filepath.Join(dir, "main.go"))
	for _, want := range []string{`"github.com/acme/news/internal/blog"`, "blog.New(app, blog.Deps{", "local.New(", "tenant.New(", "images.New("} {
		if !bytes.Contains(main, []byte(want)) {
			t.Errorf("main.go lacks %q", want)
		}
	}
	for _, p := range []string{"internal/blog/posts.go", "migrations/V2__blog_init.sql", "views/templates/layouts/blog.html", "web/src/blog/Editor.svelte", "internal/blog/CLAUDE.md"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	app, _ := os.ReadFile(filepath.Join(dir, "web", "src", "main.ts"))
	for _, want := range []string{`import("./blog")`, `\/admin\/blog(\/|$)`, "mount(BlogAdmin, { target })"} {
		if !bytes.Contains(app, []byte(want)) {
			t.Errorf("main.ts lacks %q:\n%s", want, app)
		}
	}
	if strings.Contains(out, "main.ts") {
		t.Errorf("tegel new wires main.ts itself, nothing to do by hand:\n%s", out)
	}
}

// Both kits take their users from whichever module signs them in.
func TestKitsWithOpenIDConnect(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "svc")
	out, err := runCLI(t, "new", dir, "--module", "example.com/svc", "--with", "auth-oidc", "--kit", "blog,tracker", "--skip-install", "--yes")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	main, _ := os.ReadFile(filepath.Join(dir, "main.go"))
	for _, want := range []string{"users := oidc.New(", "blog.UserAuthors(users,", "People: users", "users.SignInURL()", `authz.WithBootstrapRole("admin")`, "CheckSubjects(users.Active)"} {
		if !bytes.Contains(main, []byte(want)) {
			t.Errorf("main.go lacks %q:\n%s", want, main)
		}
	}
	if bytes.Contains(main, []byte("local.New(")) {
		t.Error("main.go has local users too")
	}
	if _, err := runCLI(t, "new", filepath.Join(t.TempDir(), "x"), "--module", "example.com/x", "--with", "auth-oidc,auth-totp", "--skip-install"); err == nil || !strings.Contains(err.Error(), "auth-oidc") {
		t.Errorf("second factors belong to local users: %v", err)
	}
}

// Kits in one service share one OpenAPI document, and Huma panics when two
// types there have the same schema name.
func TestKitSchemaNamesAreUnique(t *testing.T) {
	owner := map[string]string{}
	for _, id := range []string{"blog", "tracker"} {
		b, err := os.ReadFile(filepath.Join("..", "..", "kits", id, "web", "openapi.json"))
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Components struct {
				Schemas map[string]json.RawMessage `json:"schemas"`
			} `json:"components"`
		}
		if err := json.Unmarshal(b, &doc); err != nil {
			t.Fatal(err)
		}
		if len(doc.Components.Schemas) == 0 {
			t.Fatalf("%s: no schemas", id)
		}
		for name := range doc.Components.Schemas {
			if name == "ErrorModel" || name == "ErrorDetail" { // Huma's own
				continue
			}
			if other, dup := owner[name]; dup {
				t.Errorf("%s and %s both have a schema %s", other, id, name)
			}
			owner[name] = id
		}
	}
}
