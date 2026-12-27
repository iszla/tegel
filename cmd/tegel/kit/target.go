package kit

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"text/template"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/semver"

	"github.com/iszla/tegel/cmd/tegel/catalog"
)

// RecordPath is where a service records the kits it was given.
const RecordPath = ".tegel/kits.json"

// Record is .tegel/kits.json: what each kit copied, from which release, so
// a later diff against tegel's copy is possible.
type Record struct {
	Kits []Entry `json:"kits"`
}

// Entry is one added kit.
type Entry struct {
	ID string `json:"id"`
	// Tegel is the release train the kit was copied from.
	Tegel string `json:"tegel"`
	// Files maps each copied path to "sha256:<hex>" of what was written.
	Files map[string]string `json:"files"`
}

// Target is a service on disk.
type Target struct {
	Dir    string
	Module string
	// Migrations are the .sql files in migrations/, as slash paths inside
	// it.
	Migrations []string
	Record     Record
	gomod      *modfile.File
	mainGo     string
}

// Open reads the service in dir.
func Open(dir string) (*Target, error) {
	b, err := os.ReadFile(filepath.Join(dir, "go.mod")) //nolint:gosec // the service the user named
	if err != nil {
		return nil, fmt.Errorf("%s is not a Go service: %w", dir, err)
	}
	gm, err := modfile.Parse("go.mod", b, nil)
	if err != nil {
		return nil, err
	}
	t := &Target{Dir: dir, Module: gm.Module.Mod.Path, gomod: gm}
	mainGo, err := os.ReadFile(filepath.Join(dir, "main.go")) //nolint:gosec // inside the service
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	t.mainGo = string(mainGo)
	// Like modules/migrate, which reads subdirectories too.
	err = fs.WalkDir(os.DirFS(filepath.Join(dir, "migrations")), ".", func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || path.Ext(p) != ".sql" {
			return err
		}
		t.Migrations = append(t.Migrations, p)
		return nil
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	rb, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(RecordPath))) //nolint:gosec // inside the service
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(rb, &t.Record); err != nil {
			return nil, fmt.Errorf("%s: %w", RecordPath, err)
		}
	}
	return t, nil
}

// Has reports whether kit id was added before.
func (t *Target) Has(id string) bool {
	return slices.ContainsFunc(t.Record.Kits, func(e Entry) bool { return e.ID == id })
}

func (t *Target) requires(modPath string) (string, bool) {
	for _, r := range t.gomod.Require {
		if r.Mod.Path == modPath {
			return r.Mod.Version, true
		}
	}
	return "", false
}

// GoGet lists what `go get` needs for k: its direct third-party
// requirements, except those the service already has at the same or a
// newer version (go get would downgrade them).
func (t *Target) GoGet(k *Kit) []string {
	var out []string
	for _, pv := range k.GoGet() {
		path, want, _ := strings.Cut(pv, "@")
		if have, ok := t.requires(path); ok && (t.replaced(path) || semver.Compare(have, want) >= 0) {
			continue
		}
		out = append(out, pv)
	}
	return out
}

func (t *Target) replaced(modPath string) bool {
	return slices.ContainsFunc(t.gomod.Replace, func(r *modfile.Replace) bool { return r.Old.Path == modPath })
}

// Check reports why k can't be added: added before, a required module
// missing, screens that don't fit the service's frontend, or tegel modules
// older than the train the kit was tested with.
func (t *Target) Check(k *Kit, c *catalog.Catalog) error {
	if t.Has(k.ID) {
		return fmt.Errorf("kit %s was already added (see %s)", k.ID, RecordPath)
	}
	var missing []string
	for _, req := range k.Requires.Modules {
		if !t.satisfies(req, c) {
			missing = append(missing, req)
		}
	}
	var errs []error
	if len(missing) > 0 {
		errs = append(errs, fmt.Errorf("kit %s needs modules this service doesn't have: %s (adding modules to an existing service isn't supported yet; `tegel new <dir> --kit %s` creates a service with every module the kit needs: %s)", k.ID, strings.Join(missing, ", "), k.ID, strings.Join(k.Requires.Modules, ",")))
	}
	if k.Web != nil || k.Area != nil {
		if built, svelte, err := t.frontend(); err != nil {
			errs = append(errs, err)
		} else if built && !svelte {
			errs = append(errs, fmt.Errorf("kit %s has screens in Svelte, which this service's frontend isn't made with (`tegel new <dir> --kit %s` creates a service that is)", k.ID, k.ID))
		}
	}
	var old []string
	for _, r := range t.gomod.Require {
		want := c.Train.Modules[r.Mod.Path]
		if want == "" || t.replaced(r.Mod.Path) || semver.Compare(r.Mod.Version, want) >= 0 {
			continue
		}
		old = append(old, fmt.Sprintf("%s %s (needs %s)", strings.TrimPrefix(r.Mod.Path, TegelRepo+"/"), r.Mod.Version, want))
	}
	if len(old) > 0 {
		errs = append(errs, fmt.Errorf("kit %s was tested with tegel %s; upgrade first (tegel upgrade): %s", k.ID, c.Train.Train, strings.Join(old, ", ")))
	}
	return errors.Join(errs...)
}

// satisfies reports whether the service has module req (a catalog id or
// group:<name>): a direct requirement on its tegel module and, for modules
// sharing a path, their wiring in main.go.
func (t *Target) satisfies(req string, c *catalog.Catalog) bool {
	has := func(m catalog.Module) bool {
		direct := slices.ContainsFunc(t.gomod.Require, func(r *modfile.Require) bool {
			return r.Mod.Path == TegelRepo+"/"+m.Path && !r.Indirect
		})
		return direct && strings.Contains(t.mainGo, m.Detect)
	}
	if group, ok := strings.CutPrefix(req, "group:"); ok {
		return slices.ContainsFunc(c.Modules, func(m catalog.Module) bool { return m.Group == group && has(m) })
	}
	m, ok := c.Get(req)
	return ok && has(m)
}

// Add copies the kits into the service, in order, and records them.
// Nothing is written when any of their files exists already, or when two
// of them would write the same file.
func (t *Target) Add(train string, ks ...*Kit) error {
	plans := make([]map[string][]byte, len(ks))
	migrations := slices.Clone(t.Migrations)
	planned := map[string]string{} // path to the kit that writes it
	var errs []error
	for i, k := range ks {
		files, err := k.Plan(Service{Module: t.Module, Migrations: migrations})
		if err != nil {
			return err
		}
		plans[i] = files
		var exist []string
		for _, p := range sortedKeys(files) {
			if other, ok := planned[p]; ok {
				errs = append(errs, fmt.Errorf("kits %s and %s both write %s", other, k.ID, p))
			} else if _, err := os.Stat(filepath.Join(t.Dir, filepath.FromSlash(p))); err == nil {
				exist = append(exist, p)
			}
			planned[p] = k.ID
			if name, ok := strings.CutPrefix(p, "migrations/"); ok {
				migrations = append(migrations, name)
			}
		}
		if len(exist) > 0 {
			errs = append(errs, fmt.Errorf("kit %s would overwrite: %s", k.ID, strings.Join(exist, ", ")))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	for i, k := range ks {
		if err := t.write(k, plans[i], train); err != nil {
			return err
		}
	}
	return nil
}

func sortedKeys(files map[string][]byte) []string {
	return slices.Sorted(func(yield func(string) bool) {
		for p := range files {
			if !yield(p) {
				return
			}
		}
	})
}

func (t *Target) write(k *Kit, files map[string][]byte, train string) error {
	entry := Entry{ID: k.ID, Tegel: train, Files: map[string]string{}}
	for _, p := range sortedKeys(files) {
		full := filepath.Join(t.Dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), DirMode); err != nil {
			return err
		}
		if err := os.WriteFile(full, files[p], FileMode(p)); err != nil {
			return err
		}
		sum := sha256.Sum256(files[p])
		entry.Files[p] = "sha256:" + hex.EncodeToString(sum[:])
		if name, ok := strings.CutPrefix(p, "migrations/"); ok {
			t.Migrations = append(t.Migrations, name)
		}
	}
	t.Record.Kits = append(t.Record.Kits, entry)
	b, err := json.MarshalIndent(t.Record, "", "  ")
	if err != nil {
		return err
	}
	rec := filepath.Join(t.Dir, filepath.FromSlash(RecordPath))
	if err := os.MkdirAll(filepath.Dir(rec), DirMode); err != nil {
		return err
	}
	return os.WriteFile(rec, append(b, '\n'), FileMode(RecordPath))
}

// RenderImports returns the kit's main.go imports for a service module.
func (k *Kit) RenderImports(svcModule string) ([]string, error) {
	out := make([]string, len(k.Imports))
	for i, imp := range k.Imports {
		s, err := render(k.ID+" import", imp, svcModule)
		if err != nil {
			return nil, err
		}
		out[i] = s
	}
	return out, nil
}

// RenderWire returns the kit's main.go wiring for a service module.
func (k *Kit) RenderWire(svcModule string) (string, error) {
	return render(k.ID+" wire", k.Wire, svcModule)
}

// Wiring is the text telling the developer how to wire k by hand.
func (k *Kit) Wiring(svcModule string) (string, error) {
	imports, err := k.RenderImports(svcModule)
	if err != nil {
		return "", err
	}
	wire, err := k.RenderWire(svcModule)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Wire the %s kit by hand (tegel doesn't edit your code):\n\nmain.go, imports:\n", k.Title)
	for _, imp := range imports {
		fmt.Fprintf(&b, "\t%q\n", imp)
	}
	b.WriteString("\nmain.go, in wire(), after the modules it uses:\n")
	for line := range strings.SplitSeq(strings.TrimRight(wire, "\n"), "\n") {
		b.WriteString("\t" + line + "\n")
	}
	if s := k.Web; s != nil {
		fmt.Fprintf(&b, "\nweb/src/main.ts, in place of the lines that import and mount App:\n"+
			"\tconst target = document.getElementById(\"root\")!;\n\t%s\n", strings.ReplaceAll(s.Mount()+OwnApp, "\n", "\n\t"))
		if s.Areas {
			b.WriteString("\nweb/vite.config.ts, for the texts in .po files:\n" +
				"\timport { lingui } from \"@lingui/vite-plugin\";\n" +
				"\tplugins: [svelte({ configFile: false }), lingui()],\n" +
				"\nweb/package.json, in scripts:\n\t\"texts\": \"lingui extract\"\n")
		}
	}
	if a := k.Area; a != nil {
		fmt.Fprintf(&b, "\nweb/src/main.ts, last in the Promise.all that loads the workspace:\n\t%s,\n", a.load())
	}
	if k.Web != nil || k.Area != nil {
		b.WriteString("\nThen run task web:api: the screens use the API client generated from main.go.\n")
	}
	fmt.Fprintf(&b, "\nSee internal/%s/README.md.\n", k.ID)
	return b.String(), nil
}

func render(name, text, svcModule string) (string, error) {
	t, err := template.New(name).Option("missingkey=error").Parse(text)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	if err := t.Execute(&b, struct{ Module string }{svcModule}); err != nil {
		return "", err
	}
	return b.String(), nil
}
