// Package catalog is the embedded description of every module `tegel new`
// can add: metadata and wiring in modules/<id>/module.yaml, extra files in
// modules/<id>/files, and the files every service gets in base/. Files ending
// in .tmpl are text/templates; the suffix is dropped when rendered.
package catalog

import (
	"cmp"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

//go:embed all:base all:modules train.json
var embedded embed.FS

// TegelRepo is the import path prefix of every tegel module.
const TegelRepo = "github.com/iszla/tegel"

// Module is one entry of the catalog.
type Module struct {
	ID          string `yaml:"id"`
	Title       string `yaml:"title"`
	Description string `yaml:"description"`
	// Path is the tegel module directory, e.g. modules/db/sqlite.
	Path string `yaml:"path"`
	// Group allows at most one module per group (e.g. database).
	Group string `yaml:"group"`
	// Default marks the module picked when its group is required but empty.
	Default bool `yaml:"default"`
	// Requires lists module ids, or "group:<name>" for any module of a group.
	Requires []string `yaml:"requires"`
	// Order is the wiring position in main.go: construction order = start order.
	Order int `yaml:"order"`
	// Imports are added to main.go; they are templates ({{.Module}}).
	Imports []string `yaml:"imports"`
	// Wire is the main.go snippet (a template).
	Wire string `yaml:"wire"`
	// Config is appended to config.yaml (a template).
	Config string `yaml:"config"`
	// Detect is text in a service's main.go showing that the module is
	// wired. Modules sharing a Path need it (all but one of them): the
	// service's go.mod can't tell them apart.
	Detect string `yaml:"detect"`
}

// Train is the release train this catalog ships with: module path to
// version. release:apply writes it; it is empty before the first release.
type Train struct {
	Train   string            `json:"train"`
	Modules map[string]string `json:"modules"`
}

// Catalog holds every module, in wiring order.
type Catalog struct {
	Modules []Module
	// Train pins the tegel versions generated services require.
	Train Train
	files fs.FS
}

// Load reads the embedded catalog.
func Load() (*Catalog, error) {
	return load(embedded)
}

func load(fsys fs.FS) (*Catalog, error) {
	paths, err := fs.Glob(fsys, "modules/*/module.yaml")
	if err != nil {
		return nil, err
	}
	c := &Catalog{files: fsys}
	for _, p := range paths {
		b, err := fs.ReadFile(fsys, p)
		if err != nil {
			return nil, err
		}
		var m Module
		if err := yaml.Unmarshal(b, &m); err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		if m.ID != path.Base(path.Dir(p)) {
			return nil, fmt.Errorf("%s: id %q must match its directory", p, m.ID)
		}
		c.Modules = append(c.Modules, m)
	}
	slices.SortStableFunc(c.Modules, func(a, b Module) int { return cmp.Compare(a.Order, b.Order) })
	undetected := map[string]string{} // path to the module without Detect
	for _, m := range c.Modules {
		if m.Path == "" || m.Detect != "" {
			continue
		}
		if other, ok := undetected[m.Path]; ok {
			return nil, fmt.Errorf("modules %s and %s share %s: give one of them detect", other, m.ID, m.Path)
		}
		undetected[m.Path] = m.ID
	}
	if b, err := fs.ReadFile(fsys, "train.json"); err == nil {
		if err := json.Unmarshal(b, &c.Train); err != nil {
			return nil, fmt.Errorf("train.json: %w", err)
		}
	}
	return c, nil
}

// Get returns the module with id.
func (c *Catalog) Get(id string) (Module, bool) {
	i := slices.IndexFunc(c.Modules, func(m Module) bool { return m.ID == id })
	if i < 0 {
		return Module{}, false
	}
	return c.Modules[i], true
}

// IDs lists every module id in wiring order.
func (c *Catalog) IDs() []string {
	out := make([]string, len(c.Modules))
	for i, m := range c.Modules {
		out[i] = m.ID
	}
	return out
}

// Resolve validates the selection (ids are trimmed and case-insensitive),
// adds required modules and returns the result in wiring order. An id of
// "group:<name>" asks for any module of that group, its default unless one
// is picked.
func (c *Catalog) Resolve(ids []string) ([]Module, error) {
	selected := map[string]bool{}
	var errs, wantGroups []string
	for _, id := range ids {
		id = strings.ToLower(strings.TrimSpace(id))
		if id == "" {
			continue
		}
		if strings.HasPrefix(id, "group:") {
			wantGroups = append(wantGroups, id)
			continue
		}
		if _, ok := c.Get(id); !ok {
			errs = append(errs, fmt.Sprintf("unknown module %q (available: %s)", id, strings.Join(c.IDs(), ", ")))
			continue
		}
		selected[id] = true
	}
	if len(errs) > 0 {
		return nil, errors.New(strings.Join(errs, "\n"))
	}
	for _, g := range wantGroups {
		id, err := c.satisfy(g, selected)
		if err != nil {
			return nil, err
		}
		selected[id] = true
	}

	for changed := true; changed; {
		changed = false
		for _, m := range c.Modules {
			if !selected[m.ID] {
				continue
			}
			for _, req := range m.Requires {
				id, err := c.satisfy(req, selected)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", m.ID, err)
				}
				if !selected[id] {
					selected[id], changed = true, true
				}
			}
		}
	}

	groups := map[string]string{}
	var out []Module
	for _, m := range c.Modules {
		if !selected[m.ID] {
			continue
		}
		if m.Group != "" {
			if other, dup := groups[m.Group]; dup {
				return nil, fmt.Errorf("%s and %s are both a %s; pick one", other, m.ID, m.Group)
			}
			groups[m.Group] = m.ID
		}
		out = append(out, m)
	}
	return out, nil
}

// satisfy returns the module id that fulfils req given the selection.
func (c *Catalog) satisfy(req string, selected map[string]bool) (string, error) {
	group, isGroup := strings.CutPrefix(req, "group:")
	if !isGroup {
		if _, ok := c.Get(req); !ok {
			return "", fmt.Errorf("requires unknown module %q", req)
		}
		return req, nil
	}
	var def string
	for _, m := range c.Modules {
		if m.Group != group {
			continue
		}
		if selected[m.ID] {
			return m.ID, nil
		}
		if m.Default {
			def = m.ID
		}
	}
	if def == "" {
		return "", fmt.Errorf("requires a %s but the catalog has no default", group)
	}
	return def, nil
}

// Base is the tree of files every service gets.
func (c *Catalog) Base() fs.FS { return sub(c.files, "base") }

// Files is the tree of extra files for module id (empty if it has none).
func (c *Catalog) Files(id string) fs.FS { return sub(c.files, "modules/"+id+"/files") }

func sub(fsys fs.FS, dir string) fs.FS {
	s, err := fs.Sub(fsys, dir)
	if err != nil {
		panic(err) // dir is a constant-shaped valid path
	}
	return s
}
