package scaffold_test

import (
	"bytes"
	"encoding/json"
	"flag"
	"go/format"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/iszla/tegel/cmd/tegel/catalog"
	"github.com/iszla/tegel/cmd/tegel/kit"
	"github.com/iszla/tegel/cmd/tegel/scaffold"
)

var update = flag.Bool("update", false, "rewrite golden files")

// cases are the golden scaffolds; testdata/golden/<name> holds the expected tree.
func cases() map[string]scaffold.Options {
	return map[string]scaffold.Options{
		"minimal":      {Name: "minimal", Module: "example.com/minimal"},
		"sqlite-full":  {Name: "shop", Module: "github.com/acme/shop", Modules: []string{"openapi", "spa", "migrate", "telemetry"}},
		"postgres-api": {Name: "orders", Module: "github.com/acme/orders", Modules: []string{"openapi", "postgres", "migrate", "session"}},
		"identity":     {Name: "gate", Module: "github.com/acme/gate", Modules: []string{"openapi", "spa", "migrate", "auth-totp", "audit", "storage", "images", "tenant", "jobs", "ssr", "i18n", "se"}},
		"oidc":         {Name: "portal", Module: "github.com/acme/portal", Modules: []string{"openapi", "spa", "auth-oidc", "authz"}},
		"small-live":   {Name: "pulse", Module: "github.com/acme/pulse", Modules: []string{"auth-local", "live", "spa"}},
		"access":       {Name: "desk", Module: "github.com/acme/desk", Modules: []string{"openapi", "migrate", "tenant", "auth-local", "audit", "authz", "markdown", "live", "inbox", "webhooks", "mail", "automations"}},
	}
}

func render(t *testing.T, o scaffold.Options) map[string][]byte {
	t.Helper()
	c := cat(t)
	c.Train = catalog.Train{} // goldens must not change with every release; pins are tested below
	files, err := scaffold.Render(c, o)
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestGolden(t *testing.T) {
	for name, o := range cases() {
		t.Run(name, func(t *testing.T) {
			files := render(t, o)
			dir := filepath.Join("testdata", "golden", name)
			if *update {
				if err := os.RemoveAll(dir); err != nil {
					t.Fatal(err)
				}
				if err := scaffold.Write(dir, files); err != nil {
					t.Fatal(err)
				}
				return
			}
			want := map[string][]byte{}
			err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return err
				}
				b, err := os.ReadFile(p)
				rel, _ := filepath.Rel(dir, p)
				want[filepath.ToSlash(rel)] = b
				return err
			})
			if err != nil {
				t.Fatalf("%v (run: go test ./scaffold -update)", err)
			}
			for p, b := range files {
				if w, ok := want[p]; !ok {
					t.Errorf("unexpected file %s", p)
				} else if !bytes.Equal(w, b) {
					t.Errorf("%s differs from golden (run: go test ./scaffold -update)\n--- got\n%s", p, b)
				}
			}
			for p := range want {
				if _, ok := files[p]; !ok {
					t.Errorf("missing file %s", p)
				}
			}
		})
	}
}

func TestLiveWithAndWithoutPermissions(t *testing.T) {
	for with, want := range map[string]string{
		"live":       "live.New(app, db, live.SignedIn(tenants))",
		"live,authz": "live.New(app, db, live.Grants(az))",
	} {
		main := string(render(t, scaffold.Options{Name: "svc", Module: "example.com/svc", Modules: strings.Split(with, ",")})["main.go"])
		if !strings.Contains(main, want) {
			t.Errorf("%s: no %s in\n%s", with, want, main)
		}
		if strings.Contains(main, "OnChange") != strings.Contains(with, "authz") {
			t.Errorf("%s: az.OnChange\n%s", with, main)
		}
	}
}

func TestGoFilesAreGofmtClean(t *testing.T) {
	for name, o := range cases() {
		for p, b := range render(t, o) {
			if !strings.HasSuffix(p, ".go") {
				continue
			}
			if f, err := format.Source(b); err != nil || !bytes.Equal(f, b) {
				t.Errorf("%s/%s: not gofmt-clean (%v)\n%s", name, p, err, b)
			}
		}
	}
}

func keys(m map[string][]byte) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func TestModuleFilesOnlyWhenSelected(t *testing.T) {
	minimal := keys(render(t, cases()["minimal"]))
	full := keys(render(t, cases()["sqlite-full"]))
	for _, p := range []string{"web/package.json", "web/web.go", "web/dist/.gitkeep", "migrations/V1__init.sql", "migrations/migrations.go", "sqlc.yaml", "scripts/install-sqlc.sh", "internal/hello/hello.go", "internal/hello/hello_test.go"} {
		if slices.Contains(minimal, p) {
			t.Errorf("minimal has %s", p)
		}
		if !slices.Contains(full, p) {
			t.Errorf("full lacks %s", p)
		}
	}
	for _, p := range []string{"main.go", "main_test.go", "go.mod", "config.yaml", "Taskfile.yml", "Dockerfile", "compose.yaml", "Caddyfile", "compose.dev.yaml", ".air.toml", ".github/workflows/ci.yml", "renovate.json", ".gitignore", ".gitattributes", "CLAUDE.md", "STATUS.md", "README.md", ".dockerignore"} {
		if !slices.Contains(minimal, p) {
			t.Errorf("minimal lacks %s", p)
		}
	}
	pg := render(t, cases()["postgres-api"])
	if !bytes.Contains(pg["compose.yaml"], []byte("postgres:18")) || bytes.Contains(render(t, cases()["sqlite-full"])["compose.yaml"], []byte("postgres:18")) {
		t.Error("compose.yaml should have a postgres service only with postgres")
	}
	if !bytes.Contains(pg["sqlc.yaml"], []byte("engine: postgresql")) {
		t.Errorf("sqlc engine: %s", pg["sqlc.yaml"])
	}
}

func TestLocalReplacesEveryTegelModule(t *testing.T) {
	o := cases()["minimal"]
	o.Local = "/src/tegel"
	o.LocalModules = []string{"core", "modules/db", "tegeltest"}
	gomod := string(render(t, o)["go.mod"])
	for _, want := range []string{
		"replace github.com/iszla/tegel/core => /src/tegel/core",
		"replace github.com/iszla/tegel/modules/db => /src/tegel/modules/db",
		"replace github.com/iszla/tegel/tegeltest => /src/tegel/tegeltest",
	} {
		if !strings.Contains(gomod, want) {
			t.Errorf("go.mod lacks %q:\n%s", want, gomod)
		}
	}
	if strings.Contains(string(render(t, cases()["minimal"])["go.mod"]), "replace") {
		t.Error("replace without Local")
	}
	// task verify refuses local replaces by design: the README says so
	// instead of telling the developer to install the hook.
	if readme := string(render(t, o)["README.md"]); !strings.Contains(readme, "/src/tegel") || strings.Contains(readme, "run `task hooks` once") {
		t.Errorf("README.md of a --local service:\n%s", readme)
	}
}

// The README gets a developer from a fresh scaffold to a running service:
// ports, the keyring key that `go run .` needs, and the first user.
func TestReadmeCoversFirstStart(t *testing.T) {
	minimal := string(render(t, cases()["minimal"])["README.md"])
	for _, want := range []string{"TEGEL_SERVER_ADDR", "TEGEL_MANAGEMENT_ADDR"} {
		if !strings.Contains(minimal, want) {
			t.Errorf("README.md lacks %q:\n%s", want, minimal)
		}
	}
	for _, unwanted := range []string{"keyring", "users create"} {
		if strings.Contains(minimal, unwanted) {
			t.Errorf("README.md of a service without it mentions %q:\n%s", unwanted, minimal)
		}
	}
	o := cases()["access"]
	o.Modules = append(o.Modules, "keyring")
	readme := string(render(t, o)["README.md"])
	for _, want := range []string{"task keys", "keyring generate", "TEGEL_KEYRING_KEYS_FILE", "go run . users create", "--role admin"} {
		if !strings.Contains(readme, want) {
			t.Errorf("README.md lacks %q:\n%s", want, readme)
		}
	}
}

// tegel new --kit wires the kit's screen into App.tsx: loaded lazily on
// its paths, before the service's own page and its hooks.
func TestKitScreensAreWiredIntoApp(t *testing.T) {
	o := cases()["sqlite-full"]
	o.Kits = []scaffold.KitWire{{Web: &kit.Screen{Comment: "The greeting", Component: "Greet", From: "./greet", Path: `^\/hello(\/|$)`}}}
	app := string(render(t, o)["web/src/App.tsx"])
	for _, want := range []string{
		`import { lazy, Suspense, useEffect, useState } from "react";`,
		`const Greet = lazy(() => import("./greet").then((m) => ({ default: m.Greet })));`,
		"export function App() {\n  // The greeting\n  if (/^\\/hello(\\/|$)/.test(window.location.pathname)) {",
		"return <Home />;",
		"function Home() {\n  const [message, setMessage]",
	} {
		if !strings.Contains(app, want) {
			t.Errorf("App.tsx lacks %q:\n%s", want, app)
		}
	}
	o = cases()["minimal"]
	o.Modules = []string{"spa"}
	o.Kits = []scaffold.KitWire{{Web: &kit.Screen{Component: "Greet", From: "./greet", Path: "^/hello"}}}
	if app := string(render(t, o)["web/src/App.tsx"]); !strings.HasPrefix(app, `import { lazy, Suspense } from "react";`) {
		t.Errorf("App.tsx without openapi:\n%s", app)
	}
}

// Kits with an area are shown by the workspace, in the order they were
// asked for, and have no screen of their own.
func TestKitAreasAreWiredIntoTheWorkspace(t *testing.T) {
	o := cases()["sqlite-full"]
	o.Kits = []scaffold.KitWire{
		{Web: &kit.Screen{Component: "Workspace", From: "./workspace", Path: "^/app", Areas: true}},
		{Area: &kit.Area{Export: "customers", From: "./customers"}},
		{Area: &kit.Area{Export: "crm", From: "./crm"}},
	}
	app := string(render(t, o)["web/src/App.tsx"])
	want := `const Workspace = lazy(async () => {
  const [{ Workspace }, ...areas] = await Promise.all([
    import("./workspace"),
    import("./customers").then((m) => m.customers),
    import("./crm").then((m) => m.crm),
  ]);
  return { default: () => <Workspace areas={areas} /> };
});
`
	if !strings.Contains(app, want) || strings.Contains(app, "<Customers") {
		t.Errorf("App.tsx lacks %q:\n%s", want, app)
	}
}

// A new frontend is Svelte with tegel's components, which the Go code imports
// so that they are a module of the service.
func TestFrontendIsSvelte(t *testing.T) {
	files := render(t, cases()["sqlite-full"])
	for p, want := range map[string]string{
		"web/package.json":          `"svelte"`,
		"web/index.html":            `/src/main.ts"`,
		"web/web.go":                `_ "github.com/iszla/tegel/modules/ui"`,
		"web/src/routes.ts":         "new Router([",
		"web/src/App.svelte":        "<Pages {router} />",
		"web/src/pages/Home.svelte": "await greet(",
		"web/src/test-setup.ts":     "fake-navigation",
		"Taskfile.yml":              "- task: web:test",
	} {
		if !strings.Contains(string(files[p]), want) {
			t.Errorf("%s lacks %q:\n%s", p, want, files[p])
		}
	}
	for p, b := range files {
		if strings.HasSuffix(p, ".tsx") || strings.HasPrefix(p, "web/") && strings.Contains(string(b), "react") {
			t.Errorf("%s is for React:\n%s", p, b)
		}
	}
}

// The kits' screens are React (ADR-0032), so a service made with one is too.
func TestFrontendOfKitsIsReact(t *testing.T) {
	o := cases()["sqlite-full"]
	o.Kits = []scaffold.KitWire{{Area: &kit.Area{Export: "crm", From: "./crm"}}}
	files := render(t, o)
	for p, b := range files {
		if strings.HasSuffix(p, ".svelte") || strings.HasPrefix(p, "web/") && (strings.Contains(string(b), "svelte") || strings.Contains(string(b), "modules/ui")) {
			t.Errorf("%s is for Svelte:\n%s", p, b)
		}
	}
	for p, want := range map[string]string{"web/index.html": `/src/main.tsx"`, "web/src/main.tsx": "createRoot", "web/src/App.tsx": "export function App()"} {
		if !strings.Contains(string(files[p]), want) {
			t.Errorf("%s lacks %q:\n%s", p, want, files[p])
		}
	}
	// Without a screen a kit doesn't decide.
	o.Kits = []scaffold.KitWire{{Wire: "greet.New(app)"}}
	if files := render(t, o); files["web/src/App.svelte"] == nil {
		t.Error("a kit without a screen made the frontend React")
	}
}

// The languages module sets up translations of the React app too. Svelte
// has none yet (ADR-0032).
func TestLanguagesInTheReactApp(t *testing.T) {
	o := cases()["minimal"]
	screen := []scaffold.KitWire{{Web: &kit.Screen{Component: "Greet", From: "./greet", Path: "^/hello"}}}
	for _, without := range []struct {
		mods string
		kits []scaffold.KitWire
	}{{"spa", screen}, {"spa,i18n", nil}} {
		o.Modules, o.Kits = strings.Split(without.mods, ","), without.kits
		files := render(t, o)
		if files["web/lingui.config.ts"] != nil || strings.Contains(string(files["web/package.json"])+string(files["Taskfile.yml"]), "lingui") {
			t.Errorf("a service with %s has Lingui", without.mods)
		}
	}
	o.Modules, o.Kits = []string{"spa", "i18n"}, screen
	files := render(t, o)
	for p, want := range map[string]string{"web/lingui.config.ts": "sourceLocale", "web/package.json": `"texts": "lingui extract"`, "web/vite.config.ts": "descriptorFields", "web/tsconfig.json": "lingui.config.ts", "Taskfile.yml": "npm --prefix web run texts"} {
		if !strings.Contains(string(files[p]), want) {
			t.Errorf("%s lacks %q:\n%s", p, want, files[p])
		}
	}
}

func TestWriteRefusesNonEmptyDir(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := scaffold.Write(dir, map[string][]byte{"a": nil}); err == nil {
		t.Fatal("expected error")
	}
}

// A fresh `git init` or clone holds .git (and maybe other dotfiles), which
// tegel doesn't write; a dotfile it would write still counts.
func TestWriteAcceptsDotfilesItDoesNotWrite(t *testing.T) {
	dir := t.TempDir()
	for _, p := range []string{".git/HEAD", ".editorconfig"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, p), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := scaffold.Write(dir, map[string][]byte{"a": nil, ".github/x": nil}); err != nil {
		t.Fatal(err)
	}
	dir = t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := scaffold.Write(dir, map[string][]byte{".gitignore": nil}); err == nil || !strings.Contains(err.Error(), ".gitignore") {
		t.Fatalf("a dotfile tegel writes must block: %v", err)
	}
}

// Generated services install sqlc with the same pinned, checksum-verified
// script as this repo; keep the copies identical.
func TestSqlcInstallerMatchesRepoScript(t *testing.T) {
	repo, err := os.ReadFile("../../../scripts/install-sqlc.sh")
	if err != nil {
		t.Fatal(err)
	}
	if got := render(t, cases()["sqlite-full"])["scripts/install-sqlc.sh"]; !bytes.Equal(got, repo) {
		t.Fatal("catalog/modules/migrate/files/scripts/install-sqlc.sh differs from scripts/install-sqlc.sh")
	}
}

func TestGoModPinsTheReleaseTrain(t *testing.T) {
	c := cat(t)
	c.Train = catalog.Train{Train: "v0.3.0", Modules: map[string]string{
		catalog.TegelRepo + "/core":              "v0.3.0",
		catalog.TegelRepo + "/tegeltest":         "v0.3.1",
		catalog.TegelRepo + "/modules/session":   "v0.2.1",
		catalog.TegelRepo + "/modules/db/sqlite": "v0.3.0",
	}}
	o := scaffold.Options{Name: "svc", Module: "example.com/svc", Modules: []string{"session", "sqlite", "openapi"}}
	files, err := scaffold.Render(c, o)
	if err != nil {
		t.Fatal(err)
	}
	gomod := string(files["go.mod"])
	for _, want := range []string{
		"\tgithub.com/iszla/tegel/core v0.3.0\n",
		"\tgithub.com/iszla/tegel/tegeltest v0.3.1\n",
		"\tgithub.com/iszla/tegel/modules/session v0.2.1\n",
		"\tgithub.com/iszla/tegel/modules/db/sqlite v0.3.0\n",
	} {
		if !strings.Contains(gomod, want) {
			t.Errorf("go.mod lacks %q:\n%s", want, gomod)
		}
	}
	if strings.Contains(gomod, "modules/openapi") {
		t.Errorf("module missing from the train must be left to go mod tidy:\n%s", gomod)
	}
	o.Local, o.LocalModules = "/src/tegel", []string{"core"}
	files, _ = scaffold.Render(c, o)
	if strings.Contains(string(files["go.mod"]), "v0.3.0") {
		t.Errorf("local builds must not pin the train:\n%s", files["go.mod"])
	}
}

// A local go.work or a local replace hides what a clean clone lacks (a
// missing require, unreleased tegel code). task verify builds as a clean
// clone does; the pre-push hook runs it.
func TestVerifyBuildsAsACleanClone(t *testing.T) {
	files := render(t, cases()["minimal"])
	task := string(files["Taskfile.yml"])
	for _, want := range []string{
		"  verify:\n",
		"GOWORK: \"off\"",
		"go mod tidy -diff",
		"go vet ./...",
		"=>[[:space:]]*(\\.|/)",
		"      - task: verify\n",
		"  hooks:\n",
		"git rev-parse --git-path hooks/pre-push",
	} {
		if !strings.Contains(task, want) {
			t.Errorf("Taskfile.yml lacks %q", want)
		}
	}
	for _, f := range []string{".gitignore", ".dockerignore"} {
		for _, want := range []string{"go.work\n", "go.work.sum\n"} {
			if !bytes.Contains(files[f], []byte(want)) {
				t.Errorf("%s lacks %q", f, want)
			}
		}
	}
}

// The app runs as nonroot, so the data volume must exist in the image
// owned by it, and every module's data must live on it.
func TestDataVolumeIsWritableAndHoldsAllData(t *testing.T) {
	for name, o := range map[string]scaffold.Options{
		"sqlite":  {Name: "a", Module: "example.com/a", Modules: []string{"sqlite"}},
		"storage": {Name: "b", Module: "example.com/b", Modules: []string{"postgres", "storage"}},
	} {
		files := render(t, o)
		docker, compose := string(files["Dockerfile"]), string(files["compose.yaml"])
		if !strings.Contains(docker, "COPY --from=build --chown=65532:65532 /out/data /data") || !strings.Contains(docker, "VOLUME /data") {
			t.Errorf("%s: /data not created for nonroot:\n%s", name, docker)
		}
		if !strings.Contains(compose, "- data:/data") {
			t.Errorf("%s: compose mounts no data volume", name)
		}
		if name == "storage" && !strings.Contains(docker, "TEGEL_STORAGE_ROOT=/data/files") {
			t.Errorf("storage root is off the volume:\n%s", docker)
		}
	}
	files := render(t, scaffold.Options{Name: "c", Module: "example.com/c", Modules: []string{"postgres"}})
	if c := string(files["compose.yaml"]); strings.Contains(c, "POSTGRES_PASSWORD:-") {
		t.Errorf("production compose falls back to a default database password:\n%s", c)
	}
}

// Docker-published ports skip host firewalls, and the dev database,
// management port and Grafana have well-known or no credentials.
func TestComposeDevPortsBindLoopback(t *testing.T) {
	files := render(t, scaffold.Options{Name: "dev", Module: "example.com/dev", Modules: []string{"postgres", "telemetry"}})
	var ports int
	for _, name := range []string{"compose.dev.yaml", "compose.observability.yaml"} {
		f, ok := files[name]
		if !ok {
			t.Fatalf("no %s", name)
		}
		inPorts := false
		for line := range strings.Lines(string(f)) {
			trimmed := strings.TrimSpace(line)
			switch {
			case trimmed == "ports:":
				inPorts = true
			case inPorts && strings.HasPrefix(trimmed, "- "):
				ports++
				if !strings.HasPrefix(trimmed, `- "127.0.0.1:`) {
					t.Errorf("%s publishes %s on every interface", name, trimmed)
				}
			default:
				inPorts = false
			}
		}
	}
	if ports != 6 {
		t.Fatalf("found %d published ports, want 6", ports)
	}
}

// The build stage copies the whole context (COPY . .), so key files the
// keyring setup leaves in the service must stay out of it, as out of git.
func TestDockerignoreKeepsSecretsOutOfTheBuild(t *testing.T) {
	files := render(t, scaffold.Options{Name: "k", Module: "example.com/k", Modules: []string{"keyring"}})
	ignored := strings.Fields(string(files[".dockerignore"]))
	for _, want := range []string{"secrets/", "*.key", "*.pem", ".env*"} {
		if !slices.Contains(ignored, want) {
			t.Errorf(".dockerignore lacks %s:\n%s", want, files[".dockerignore"])
		}
	}
}

// Image tags move; Renovate pins the generated Dockerfile's and compose
// files' images to digests, so a new image arrives as a reviewed PR.
func TestRenovatePinsImageDigests(t *testing.T) {
	var cfg struct {
		Extends []string `json:"extends"`
	}
	if err := json.Unmarshal(render(t, scaffold.Options{Name: "r", Module: "example.com/r"})["renovate.json"], &cfg); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(cfg.Extends, "docker:pinDigests") {
		t.Fatalf("renovate.json extends %v", cfg.Extends)
	}
}

// The keyring instruction works on a fresh clone: secrets/ isn't in git,
// and without -T the container's log lines would end up in the key file.
func TestKeyringInstructionCreatesSecretsDir(t *testing.T) {
	compose := string(render(t, scaffold.Options{Name: "k", Module: "example.com/k", Modules: []string{"keyring"}})["compose.yaml"])
	if !strings.Contains(compose, "mkdir -p secrets && docker compose run --rm -T app keyring generate > secrets/keyring") {
		t.Fatalf("compose.yaml:\n%s", compose)
	}
}

// POSTGRES_PASSWORD goes into TEGEL_DB_URL unescaped, where / or # break
// the URL: both places that ask for it say to use a hex secret.
func TestPostgresPasswordAdviceIsURLSafe(t *testing.T) {
	files := render(t, scaffold.Options{Name: "p", Module: "example.com/p", Modules: []string{"postgres"}})
	for _, name := range []string{"compose.yaml", "README.md"} {
		if !strings.Contains(string(files[name]), "openssl rand -hex 32") {
			t.Errorf("%s doesn't ask for a hex password:\n%s", name, files[name])
		}
	}
}

// Optional blocks must land under the right key, in any combination.
func TestComposeFilesAreValid(t *testing.T) {
	all := cases()
	for name, with := range map[string][]string{
		"keyring+postgres":      {"keyring", "postgres"},
		"keyring+oidc+postgres": {"keyring", "auth-oidc", "postgres"},
	} {
		all[name] = scaffold.Options{Name: "svc", Module: "example.com/svc", Modules: with}
	}
	for name, o := range all {
		for p, b := range render(t, o) {
			if !strings.HasSuffix(p, ".yaml") && !strings.HasSuffix(p, ".yml") {
				continue
			}
			var doc struct {
				Services map[string]struct {
					Environment map[string]string
					Secrets     []string
				}
			}
			if err := yaml.Unmarshal(b, &doc); err != nil {
				t.Errorf("%s: %s: %v", name, p, err)
				continue
			}
			if p != "compose.yaml" {
				continue
			}
			app := doc.Services["app"]
			for _, key := range []string{"TEGEL_KEYRING_KEYS_FILE", "TEGEL_OIDC_ISSUER", "TEGEL_DB_URL"} {
				if _, ok := app.Environment[key]; ok != bytes.Contains(b, []byte(key)) {
					t.Errorf("%s: %s is not in the app's environment", name, key)
				}
			}
		}
	}
}

// Without it testcontainers' cleanup container can't reach Docker on SELinux
// hosts (Fedora, RHEL), and no test that needs PostgreSQL runs.
func TestTaskfileLetsTestcontainersRunOnSELinux(t *testing.T) {
	for _, with := range [][]string{{"postgres"}, {"sqlite"}} {
		files := render(t, scaffold.Options{Name: "svc", Module: "example.com/svc", Modules: with})
		var doc struct{ Env map[string]string }
		if err := yaml.Unmarshal(files["Taskfile.yml"], &doc); err != nil {
			t.Fatal(err)
		}
		usesContainers := bytes.Contains(files["main_test.go"], []byte("containers."))
		if got := doc.Env["TESTCONTAINERS_RYUK_CONTAINER_PRIVILEGED"] == "true"; got != usesContainers {
			t.Errorf("%v: privileged cleanup container = %v, tests use containers = %v", with, got, usesContainers)
		}
	}
}

// Someone removed at the OpenID provider must not stay signed in for long,
// nor keep API tokens. session refuses an idle timeout above the lifetime.
func TestOpenIDServicesLetGoOfRemovedUsers(t *testing.T) {
	files := render(t, scaffold.Options{Name: "svc", Module: "example.com/svc", Modules: []string{"sqlite", "auth-oidc", "auth-tokens"}})
	var cfg struct {
		Session struct {
			IdleTimeout string `yaml:"idle_timeout"`
			MaxLifetime string `yaml:"max_lifetime"`
		}
	}
	if err := yaml.Unmarshal(files["config.yaml"], &cfg); err != nil || cfg.Session.MaxLifetime != "24h" || cfg.Session.IdleTimeout != "24h" {
		t.Errorf("session %+v, %v", cfg.Session, err)
	}
	if !bytes.Contains(files["main.go"], []byte("users.OnDelete(tokens.RevokeSubject)")) {
		t.Error("deleted users keep their API tokens")
	}
}
