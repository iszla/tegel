// Package kit loads kits (ADR-0012): feature areas copied into a service as
// source. A kit is a runnable tegel service with a kit.yaml naming the
// paths that are copied; its migrations are renumbered after the
// service's, and its Go imports are rewritten to the service's module.
package kit

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/mod/modfile"
	"gopkg.in/yaml.v3"
)

// TegelRepo is the import path prefix of tegel modules, which the service
// gets from the catalog and the train, not from a kit's go.mod.
const TegelRepo = "github.com/iszla/tegel"

// EmbeddedGoMod is the name of a kit's go.mod in an exported copy: a
// directory holding a real go.mod can't be embedded in the CLI.
const EmbeddedGoMod = "go.mod.kit"

// Manifest is a kit's kit.yaml.
type Manifest struct {
	ID          string `yaml:"id"`
	Title       string `yaml:"title"`
	Description string `yaml:"description"`
	Requires    struct {
		// Modules are catalog ids, or group:<name>.
		Modules []string `yaml:"modules"`
		// Kits are added first.
		Kits []string `yaml:"kits"`
	} `yaml:"requires"`
	// Copy lists the paths (files or directories) copied into the service,
	// at the same place. migrations/*.sql are always copied, renumbered.
	Copy []string `yaml:"copy"`
	// Imports and Wire go into main.go (templates: {{.Module}}).
	Imports []string `yaml:"imports"`
	Wire    string   `yaml:"wire"`
	// Web is the kit's screen, wired into web/src/App.tsx.
	Web *Screen `yaml:"web"`
	// Area is the kit's part of the workspace's screen.
	Area *Area `yaml:"area"`
	// NPM packages, "name@version", installed in web/.
	NPM []string `yaml:"npm"`
}

// Kit is a loaded kit.
type Kit struct {
	Manifest
	// SourceModule is the module path of the kit's own go.mod.
	SourceModule string
	gomod        *modfile.File
	files        fs.FS
}

// Set is every kit of a tree.
type Set struct{ kits map[string]*Kit }

var (
	idRE        = regexp.MustCompile(`^[a-z][a-z0-9]*$`)
	migrationRE = regexp.MustCompile(`^V(\d+)__(.+\.sql)$`)
	versionRE   = regexp.MustCompile(`^V(.+?)__`)
	// serviceMigrationRE is migrate's grammar for a service's versioned
	// migrations (V2__x.sql, V2_1__x.sql, V2.1__x.sql): major version and
	// the name after the version.
	serviceMigrationRE = regexp.MustCompile(`^V(\d+)(?:[._]\d+)*__(.+\.sql)$`)
)

// Load reads <id>/kit.yaml for every kit in fsys.
func Load(fsys fs.FS) (*Set, error) {
	paths, err := fs.Glob(fsys, "*/kit.yaml")
	if err != nil {
		return nil, err
	}
	s := &Set{kits: map[string]*Kit{}}
	var errs []error
	for _, p := range paths {
		k, err := loadKit(fsys, path.Dir(p))
		if err != nil {
			errs = append(errs, fmt.Errorf("kit %s: %w", path.Dir(p), err))
			continue
		}
		s.kits[k.ID] = k
	}
	for _, k := range s.kits {
		for _, req := range k.Requires.Kits {
			if _, ok := s.kits[req]; !ok {
				errs = append(errs, fmt.Errorf("kit %s requires unknown kit %q", k.ID, req))
			}
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	for _, id := range s.IDs() {
		if err := s.checkOverlap(s.kits[id]); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// checkOverlap refuses a kit that copies a path of a kit it requires: one
// would overwrite the other.
func (s *Set) checkOverlap(k *Kit) error {
	required, err := s.required(k)
	if err != nil {
		return err
	}
	inside := func(a, b string) bool { return a == b || strings.HasPrefix(a, b+"/") }
	for _, r := range required {
		for _, theirs := range r.Copy {
			for _, own := range k.Copy {
				if inside(own, theirs) || inside(theirs, own) {
					return fmt.Errorf("kit %s copies %s, which overlaps %s of the required kit %s", k.ID, own, theirs, r.ID)
				}
			}
		}
	}
	return nil
}

// required lists the kits k requires, also through others, in the order
// they are added.
func (s *Set) required(k *Kit) ([]*Kit, error) {
	all, err := s.Resolve([]string{k.ID})
	if err != nil {
		return nil, err
	}
	return all[:len(all)-1], nil
}

// requiredMigrations is where a kit's folder holds the migrations of the
// kits it requires.
const requiredMigrations = "migrations/required"

// Vendored is what a kit's folder holds of the kits it requires, which
// makes it a complete service (ADR-0024). Never edit the copy: change the
// kit it came from and run task kits:sync.
type Vendored struct {
	// Files by slash path inside the kit.
	Files map[string][]byte
	// Paths hold nothing but these files.
	Paths []string
}

// Vendored returns the copies kit id must hold. Migrations get versions
// below 1, V0_<kit>_<version>, so they run before the kit's own and don't
// take its numbers.
func (s *Set) Vendored(id string) (Vendored, error) {
	v := Vendored{Files: map[string][]byte{}}
	k, ok := s.kits[id]
	if !ok {
		return v, fmt.Errorf("unknown kit %q", id)
	}
	required, err := s.required(k)
	if err != nil {
		return v, err
	}
	for i, r := range required {
		files, err := r.copied(k.SourceModule)
		if err != nil {
			return v, err
		}
		maps.Copy(v.Files, files)
		v.Paths = append(v.Paths, r.Copy...)
		migs, err := r.migrations()
		if err != nil {
			return v, err
		}
		for _, m := range migs {
			b, err := fs.ReadFile(r.files, "migrations/"+m)
			if err != nil {
				return v, err
			}
			parts := migrationRE.FindStringSubmatch(m)
			v.Files[fmt.Sprintf("%s/V0_%d_%s__%s", requiredMigrations, i+1, parts[1], parts[2])] = b
		}
	}
	if len(required) > 0 {
		v.Paths = append(v.Paths, requiredMigrations)
	}
	slices.Sort(v.Paths)
	return v, nil
}

func loadKit(fsys fs.FS, dir string) (*Kit, error) {
	files, err := fs.Sub(fsys, dir)
	if err != nil {
		return nil, err
	}
	k := &Kit{files: files}
	b, err := fs.ReadFile(files, "kit.yaml")
	if err != nil {
		return nil, err
	}
	if err := yaml.Unmarshal(b, &k.Manifest); err != nil {
		return nil, fmt.Errorf("kit.yaml: %w", err)
	}
	if k.ID != dir || !idRE.MatchString(k.ID) {
		return nil, fmt.Errorf("id %q must match the directory and be lowercase letters and digits", k.ID)
	}
	if k.Title == "" || k.Description == "" {
		return nil, errors.New("title and description are required")
	}
	gm, err := fs.ReadFile(files, "go.mod")
	if errors.Is(err, fs.ErrNotExist) {
		gm, err = fs.ReadFile(files, EmbeddedGoMod) // an exported copy
	}
	if err != nil {
		return nil, err
	}
	if k.gomod, err = modfile.ParseLax("go.mod", gm, nil); err != nil {
		return nil, err
	}
	if k.gomod.Module == nil {
		return nil, errors.New("go.mod has no module line")
	}
	k.SourceModule = k.gomod.Module.Mod.Path
	for _, c := range k.Copy {
		if !fs.ValidPath(c) || c == "." || c == "go.mod" || c == "main.go" || c == "kit.yaml" || c == "migrations" || strings.HasPrefix(c, "migrations/") {
			return nil, fmt.Errorf("copy path %q: must be inside the kit and not go.mod, main.go, kit.yaml or migrations", c)
		}
		if _, err := fs.Stat(files, c); err != nil {
			return nil, fmt.Errorf("copy path %q: %w", c, err)
		}
	}
	migs, err := k.migrations()
	if err != nil {
		return nil, err
	}
	for _, m := range migs {
		if !strings.HasPrefix(migrationRE.FindStringSubmatch(m)[2], k.ID+"_") {
			return nil, fmt.Errorf("migration %s: name it V<n>__%s_<what>.sql so it is recognisable in the service", m, k.ID)
		}
	}
	return k, nil
}

// migrations lists the kit's versioned migrations in version order.
func (k *Kit) migrations() ([]string, error) {
	entries, err := fs.ReadDir(k.files, "migrations")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || path.Ext(name) != ".sql" {
			continue
		}
		if !migrationRE.MatchString(name) {
			return nil, fmt.Errorf("migration %s: kits use versioned migrations V<n>__<name>.sql only", name)
		}
		out = append(out, name)
	}
	slices.SortFunc(out, func(a, b string) int { return version(a) - version(b) })
	return out, nil
}

func version(name string) int {
	n, _ := strconv.Atoi(migrationRE.FindStringSubmatch(name)[1])
	return n
}

// Get returns kit id.
func (s *Set) Get(id string) (*Kit, bool) {
	k, ok := s.kits[id]
	return k, ok
}

// IDs lists the kits, sorted.
func (s *Set) IDs() []string {
	ids := make([]string, 0, len(s.kits))
	for id := range s.kits {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// Resolve returns the kits ids with the kits they require, each required
// kit before the kits needing it.
func (s *Set) Resolve(ids []string) ([]*Kit, error) {
	var out []*Kit
	seen := map[string]bool{}
	var visit func(id string, path []string) error
	visit = func(id string, chain []string) error {
		if slices.Contains(chain, id) {
			return fmt.Errorf("kits require each other: %s", strings.Join(append(chain, id), " → "))
		}
		if seen[id] {
			return nil
		}
		k, ok := s.kits[id]
		if !ok {
			return fmt.Errorf("unknown kit %q (available: %s)", id, strings.Join(s.IDs(), ", "))
		}
		for _, req := range k.Requires.Kits {
			if err := visit(req, append(chain, id)); err != nil {
				return err
			}
		}
		seen[id] = true
		out = append(out, k)
		return nil
	}
	for _, id := range ids {
		if id = strings.ToLower(strings.TrimSpace(id)); id != "" {
			if err := visit(id, nil); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// GoGet lists the kit's direct, non-tegel requirements as path@version.
func (k *Kit) GoGet() []string {
	var out []string
	for _, r := range k.gomod.Require {
		if r.Indirect || r.Mod.Path == TegelRepo || strings.HasPrefix(r.Mod.Path, TegelRepo+"/") {
			continue
		}
		out = append(out, r.Mod.Path+"@"+r.Mod.Version)
	}
	slices.Sort(out)
	return out
}

// nextVersion is the whole version after the highest major version of a
// service's migrations (paths inside migrations/).
func nextVersion(migrations []string) (int, error) {
	next := 1
	for _, m := range migrations {
		name := path.Base(m)
		if !versionRE.MatchString(name) {
			continue // repeatable (R__) or not a migration
		}
		v := serviceMigrationRE.FindStringSubmatch(name)
		if v == nil {
			return 0, fmt.Errorf("service migration %s: the version must be numbers separated by . or _", m)
		}
		n, err := strconv.Atoi(v[1])
		if err != nil {
			return 0, fmt.Errorf("service migration %s: %w", m, err)
		}
		next = max(next, n+1)
	}
	return next, nil
}

// migrationName is the name after the version of a service's versioned
// migration (a path inside migrations/), or "".
func migrationName(m string) string {
	if v := serviceMigrationRE.FindStringSubmatch(path.Base(m)); v != nil {
		return v[2]
	}
	return ""
}

// Service is what Plan needs to know about the target service.
type Service struct {
	// Module is the service's Go module path.
	Module string
	// Migrations are the .sql files in the service's migrations/, as
	// slash paths inside it (migrate reads subdirectories too).
	Migrations []string
}

// Plan returns the kit's files as they land in svc, keyed by slash path:
// Go imports of the kit's module rewritten to svc.Module, and migrations
// numbered after svc's highest version.
func (k *Kit) Plan(svc Service) (map[string][]byte, error) {
	next, err := nextVersion(svc.Migrations)
	if err != nil {
		return nil, err
	}
	files, err := k.copied(svc.Module)
	if err != nil {
		return nil, err
	}
	migs, err := k.migrations()
	if err != nil {
		return nil, err
	}
	for i, m := range migs {
		b, err := fs.ReadFile(k.files, "migrations/"+m)
		if err != nil {
			return nil, err
		}
		files[fmt.Sprintf("migrations/V%d__%s", next+i, migrationRE.FindStringSubmatch(m)[2])] = b
	}
	return files, nil
}

// copied returns the files at the kit's copy paths, with Go imports of its
// module changed to module.
func (k *Kit) copied(module string) (map[string][]byte, error) {
	files := map[string][]byte{}
	for _, c := range k.Copy {
		err := fs.WalkDir(k.files, c, func(p string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() {
				return err
			}
			b, err := fs.ReadFile(k.files, p)
			if err != nil {
				return err
			}
			if path.Ext(p) == ".go" {
				if b, err = rewriteImports(p, b, k.SourceModule, module); err != nil {
					return err
				}
			}
			files[p] = b
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return files, nil
}

// rewriteImports changes imports of from (and its packages) to to.
func rewriteImports(name string, src []byte, from, to string) ([]byte, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, src, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	changed := false
	ast.Inspect(f, func(n ast.Node) bool {
		spec, ok := n.(*ast.ImportSpec)
		if !ok {
			return true
		}
		p, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			return false
		}
		if p == from || strings.HasPrefix(p, from+"/") {
			spec.Path.Value = strconv.Quote(to + strings.TrimPrefix(p, from))
			changed = true
		}
		return false
	})
	if !changed {
		return src, nil
	}
	var buf bytes.Buffer
	if err := format.Node(&buf, fset, f); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Export returns the files of k that the CLI embeds: kit.yaml, go.mod (as
// EmbeddedGoMod), the copy paths and the migrations, keyed by slash path
// inside the kit.
func (k *Kit) Export() (map[string][]byte, error) {
	out := map[string][]byte{}
	for src, dst := range map[string]string{"kit.yaml": "kit.yaml", "go.mod": EmbeddedGoMod} {
		b, err := fs.ReadFile(k.files, src)
		if errors.Is(err, fs.ErrNotExist) && src == "go.mod" {
			b, err = fs.ReadFile(k.files, EmbeddedGoMod)
		}
		if err != nil {
			return nil, err
		}
		out[dst] = b
	}
	migs, err := k.migrations()
	if err != nil {
		return nil, err
	}
	paths := slices.Clone(k.Copy)
	for _, m := range migs {
		paths = append(paths, "migrations/"+m)
	}
	for _, c := range paths {
		err := fs.WalkDir(k.files, c, func(p string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() {
				return err
			}
			b, err := fs.ReadFile(k.files, p)
			out[p] = b
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}
