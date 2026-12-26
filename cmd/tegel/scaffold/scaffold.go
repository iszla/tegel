// Package scaffold renders a new tegel service from the catalog.
// Render is pure (golden-tested); Write puts the files on disk; Finalize
// resolves dependencies and generates what needs the Go/Node toolchains.
package scaffold

import (
	"errors"
	"fmt"
	"go/format"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"text/template"

	"golang.org/x/mod/module"

	"github.com/iszla/tegel/cmd/tegel/catalog"
	"github.com/iszla/tegel/cmd/tegel/kit"
)

// Options describe the service to generate.
type Options struct {
	// Name is the service name: lowercase letters, digits and dashes.
	Name string
	// Module is the Go module path, e.g. github.com/acme/shop.
	Module string
	// Modules are catalog ids; required ones are added automatically.
	Modules []string
	// Local, when set, is a tegel checkout: go.mod gets replace directives
	// for LocalModules (tegel module dirs) pointing into it.
	Local        string
	LocalModules []string
	// Kits are wired into main.go after the modules.
	Kits []KitWire
}

// KitWire is a kit's wiring, already rendered for the service: main.go,
// and its screen (if any) in web/src/App.tsx.
type KitWire struct {
	Imports []string
	Wire    string
	Web     *kit.Screen
	Area    *kit.Area
}

var nameRE = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// Validate checks Name and Module.
func (o Options) Validate() error {
	var errs []error
	if !nameRE.MatchString(o.Name) {
		errs = append(errs, fmt.Errorf("name %q: use lowercase letters, digits and dashes", o.Name))
	}
	if err := module.CheckPath(o.Module); err != nil {
		errs = append(errs, fmt.Errorf("module %q: %w", o.Module, err))
	}
	return errors.Join(errs...)
}

// Versions pinned into generated files.
type Versions struct {
	Go, Lint, Air, Task, Mailpit string
}

// DefaultVersions are the tool versions this tegel release was tested with.
func DefaultVersions() Versions {
	return Versions{Go: "1.27", Lint: "v2.15.0", Air: "v1.67.4", Task: "v3.49.1", Mailpit: "v1.35.0"}
}

type data struct {
	Options
	// Requires are "path version" lines pinning tegel to the catalog's train.
	Requires    []string
	Modules     []catalog.Module
	Versions    Versions
	ImportBlock string
	Wire        string
	Configs     []string
	// Screens are the kits' screens, routed to first in App.tsx;
	// ReactImports is what App.tsx imports from "react".
	Screens []kit.Screen
	// Areas are the kits' parts of a screen that shows them.
	Areas        []kit.Area
	ReactImports string
	has          map[string]bool
}

// Has reports whether module id is part of the service.
func (d data) Has(id string) bool { return d.has[id] }

// React reports whether the frontend is made with React: the kits' screens
// are, until they move to Svelte (ADR-0032). Without them it is Svelte with
// tegel's components.
func (d data) React() bool { return len(d.Screens)+len(d.Areas) > 0 }

// Const declares a kit's screen in App.tsx.
func (d data) Const(s kit.Screen) string { return s.Const(d.Areas...) }

// Render returns every file of the service, keyed by slash path.
func Render(c *catalog.Catalog, o Options) (map[string][]byte, error) {
	if err := o.Validate(); err != nil {
		return nil, err
	}
	mods, err := c.Resolve(o.Modules)
	if err != nil {
		return nil, err
	}
	d := data{Options: o, Modules: mods, Versions: DefaultVersions(), has: map[string]bool{}}
	for _, m := range mods {
		d.has[m.ID] = true
	}

	tegel := []string{catalog.TegelRepo + "/core"}
	var local, wire []string
	for _, m := range mods {
		for _, imp := range m.Imports {
			imp, err := execString(m.ID+" import", imp, d)
			if err != nil {
				return nil, err
			}
			if strings.HasPrefix(imp, o.Module+"/") {
				local = append(local, imp)
			} else {
				tegel = append(tegel, imp)
			}
		}
		w, err := execString(m.ID+" wire", m.Wire, d)
		if err != nil {
			return nil, err
		}
		wire = appendLines(wire, w)
		if m.Config != "" {
			cfg, err := execString(m.ID+" config", m.Config, d)
			if err != nil {
				return nil, err
			}
			d.Configs = append(d.Configs, strings.TrimRight(cfg, "\n"))
		}
	}
	for _, k := range o.Kits {
		for _, imp := range k.Imports {
			if strings.HasPrefix(imp, o.Module+"/") {
				local = append(local, imp)
			} else {
				tegel = append(tegel, imp)
			}
		}
		wire = appendLines(wire, k.Wire)
		if k.Web != nil {
			d.Screens = append(d.Screens, *k.Web)
		}
		if k.Area != nil {
			d.Areas = append(d.Areas, *k.Area)
		}
	}
	var react []string
	if len(d.Screens) > 0 {
		react = append(react, "lazy", "Suspense")
	}
	if d.Has("openapi") {
		react = append(react, "useEffect", "useState")
	}
	d.ReactImports = strings.Join(react, ", ")
	var std []string
	if d.Has("spa") {
		std = append(std, "io/fs")
	}
	d.ImportBlock = importBlock(std, tegel, local)
	if o.Local == "" {
		var extra []string
		if d.Has("spa") && !d.React() {
			extra = append(extra, uiModule)
		}
		d.Requires = pins(c.Train, mods, extra...)
	}
	d.Wire = strings.Join(wire, "\n")

	files := map[string][]byte{}
	trees := []fs.FS{c.Base()}
	for _, m := range mods {
		trees = append(trees, c.Files(m.ID))
	}
	for _, tree := range trees {
		if err := renderTree(tree, d, files); err != nil {
			return nil, err
		}
	}
	return files, nil
}

// uiModule has the components of a Svelte frontend.
const uiModule = "modules/ui"

// pins lists the train's versions of core, tegeltest, the selected modules
// and those at the paths in extra. Modules the train doesn't know are left to go mod tidy.
func pins(train catalog.Train, mods []catalog.Module, extra ...string) []string {
	paths := append([]string{"core", "tegeltest"}, extra...)
	for _, m := range mods {
		paths = append(paths, m.Path)
		if m.ID == "postgres" {
			paths = append(paths, "tegeltest/containers")
		}
	}
	var out []string
	for _, p := range paths {
		full := catalog.TegelRepo + "/" + p
		if v := train.Modules[full]; v != "" {
			out = append(out, full+" "+v)
		}
	}
	return slices.Compact(slices.Sorted(slices.Values(out)))
}

func importBlock(groups ...[]string) string {
	var parts []string
	for _, g := range groups {
		if len(g) == 0 {
			continue
		}
		g = slices.Compact(slices.Sorted(slices.Values(g)))
		lines := make([]string, len(g))
		for i, imp := range g {
			lines[i] = "\t" + `"` + imp + `"`
		}
		parts = append(parts, strings.Join(lines, "\n"))
	}
	return "import (\n" + strings.Join(parts, "\n\n") + "\n)"
}

func execString(name, text string, d data) (string, error) {
	t, err := template.New(name).Option("missingkey=error").Parse(text)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	if err := t.Execute(&b, d); err != nil {
		return "", err
	}
	return b.String(), nil
}

func renderTree(tree fs.FS, d data, files map[string][]byte) error {
	return fs.WalkDir(tree, ".", func(p string, e fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && p == "." {
			return fs.SkipAll // module without extra files
		}
		if err != nil || e.IsDir() {
			return err
		}
		b, err := fs.ReadFile(tree, p)
		if err != nil {
			return err
		}
		if name, ok := strings.CutSuffix(p, ".tmpl"); ok {
			s, err := execString(p, string(b), d)
			if err != nil {
				return err
			}
			if strings.TrimSpace(s) == "" {
				return nil // conditional file not needed for this selection
			}
			p, b = name, []byte(s)
		}
		if path.Ext(p) == ".go" {
			formatted, err := format.Source(b)
			if err != nil {
				return fmt.Errorf("%s: %w\n%s", p, err, b)
			}
			b = formatted
		}
		if _, dup := files[p]; dup {
			return fmt.Errorf("%s is generated twice", p)
		}
		files[p] = b
		return nil
	})
}

// Write creates dir and writes files. dir must be missing or empty, apart
// from dotfiles none of the files would replace (.git of a fresh clone).
func Write(dir string, files map[string][]byte) error {
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	written := map[string]bool{} // top-level names of files
	for p := range files {
		top, _, _ := strings.Cut(p, "/")
		written[top] = true
	}
	var blocking []string
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), ".") || written[e.Name()] {
			blocking = append(blocking, e.Name())
		}
	}
	if len(blocking) > 0 {
		return fmt.Errorf("%s is not empty: %s (only dotfiles tegel doesn't write, like .git, may be there)", dir, strings.Join(blocking, ", "))
	}
	for _, p := range slices.Sorted(func(yield func(string) bool) {
		for p := range files {
			if !yield(p) {
				return
			}
		}
	}) {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), kit.DirMode); err != nil {
			return err
		}
		if err := os.WriteFile(full, files[p], kit.FileMode(p)); err != nil {
			return err
		}
	}
	return nil
}

// appendLines adds a wire snippet's lines, indented; a module without
// wiring adds none.
func appendLines(wire []string, snippet string) []string {
	for line := range strings.SplitSeq(strings.TrimSpace(snippet), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			wire = append(wire, "\t"+line)
		}
	}
	return wire
}
