// Package monorepo discovers the Go modules in the tegel repository and
// answers questions about their dependency graph.
package monorepo

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"

	"golang.org/x/mod/modfile"
)

// Module is one go.mod in the repository.
type Module struct {
	// Dir is the slash-separated directory relative to the repo root.
	Dir string
	// Path is the module path.
	Path string
	// Requires lists the Dirs of intra-repo modules this module requires.
	Requires []string
}

// Releasable reports whether the module is published and tagged.
// Examples, kits (copied into services as source) and repository tooling
// are not.
func (m Module) Releasable() bool {
	for _, top := range []string{"examples/", "kits/", "tools/"} {
		if strings.HasPrefix(m.Dir, top) {
			return false
		}
	}
	return true
}

// Repo is the set of modules in the repository, sorted by Dir.
type Repo struct {
	Modules []Module
}

func skipDir(name string) bool {
	switch name {
	case ".git", "node_modules", "testdata", "vendor":
		return true
	}
	return false
}

// Discover walks fsys and parses every go.mod. If a go.work exists at the
// root, only the modules it uses are included, so pinned tool modules kept
// outside the workspace are ignored. Only requires starting with prefix are
// recorded.
func Discover(fsys fs.FS, prefix string) (Repo, error) {
	used, err := workspaceDirs(fsys)
	if err != nil {
		return Repo{}, err
	}
	type parsed struct {
		dir      string
		path     string
		requires []string
	}
	var found []parsed
	err = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if skipDir(d.Name()) {
				return fs.SkipDir
			}
			return nil
		}
		if d.Name() != "go.mod" || (used != nil && !used[path.Dir(p)]) {
			return nil
		}
		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		f, err := modfile.ParseLax(p, data, nil)
		if err != nil {
			return fmt.Errorf("parse %s: %w", p, err)
		}
		if f.Module == nil {
			return fmt.Errorf("%s: missing module directive", p)
		}
		var reqs []string
		for _, r := range f.Require {
			if strings.HasPrefix(r.Mod.Path, prefix+"/") {
				reqs = append(reqs, r.Mod.Path)
			}
		}
		found = append(found, parsed{dir: path.Dir(p), path: f.Module.Mod.Path, requires: reqs})
		return nil
	})
	if err != nil {
		return Repo{}, err
	}

	dirByPath := make(map[string]string, len(found))
	for _, p := range found {
		dirByPath[p.path] = p.dir
	}
	repo := Repo{Modules: make([]Module, 0, len(found))}
	for _, p := range found {
		m := Module{Dir: p.dir, Path: p.path}
		for _, r := range p.requires {
			dir, ok := dirByPath[r]
			if !ok {
				return Repo{}, fmt.Errorf("%s requires %s, which is not in the repo", p.dir, r)
			}
			m.Requires = append(m.Requires, dir)
		}
		slices.Sort(m.Requires)
		repo.Modules = append(repo.Modules, m)
	}
	slices.SortFunc(repo.Modules, func(a, b Module) int { return strings.Compare(a.Dir, b.Dir) })
	return repo, nil
}

// workspaceDirs returns the dirs listed in go.work, or nil if there is none.
func workspaceDirs(fsys fs.FS) (map[string]bool, error) {
	data, err := fs.ReadFile(fsys, "go.work")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	wf, err := modfile.ParseWork("go.work", data, nil)
	if err != nil {
		return nil, fmt.Errorf("parse go.work: %w", err)
	}
	used := make(map[string]bool, len(wf.Use))
	for _, u := range wf.Use {
		used[path.Clean(u.Path)] = true
	}
	return used, nil
}

// ByDir returns the module rooted at dir.
func (r Repo) ByDir(dir string) (Module, bool) {
	for _, m := range r.Modules {
		if m.Dir == dir {
			return m, true
		}
	}
	return Module{}, false
}

// Releasable returns the modules that are published, sorted by Dir.
func (r Repo) Releasable() []Module {
	var out []Module
	for _, m := range r.Modules {
		if m.Releasable() {
			out = append(out, m)
		}
	}
	return out
}

// TopoOrder returns all modules with dependencies before dependents.
// Ties are broken alphabetically by Dir so the order is deterministic.
func (r Repo) TopoOrder() ([]Module, error) {
	return r.topo(r.Modules)
}

func (r Repo) topo(mods []Module) ([]Module, error) {
	include := make(map[string]bool, len(mods))
	for _, m := range mods {
		include[m.Dir] = true
	}
	done := make(map[string]bool, len(mods))
	out := make([]Module, 0, len(mods))
	for len(out) < len(mods) {
		progressed := false
		for _, m := range mods {
			if done[m.Dir] {
				continue
			}
			ready := true
			for _, dep := range m.Requires {
				if include[dep] && !done[dep] {
					ready = false
					break
				}
			}
			if ready {
				done[m.Dir] = true
				out = append(out, m)
				progressed = true
				break // restart so ties are always broken alphabetically
			}
		}
		if !progressed {
			var stuck []string
			for _, m := range mods {
				if !done[m.Dir] {
					stuck = append(stuck, m.Dir)
				}
			}
			return nil, fmt.Errorf("dependency cycle among modules: %s", strings.Join(stuck, ", "))
		}
	}
	return out, nil
}

// Owner returns the deepest module containing file (a repo-relative path).
func (r Repo) Owner(file string) (Module, bool) {
	var best Module
	found := false
	for _, m := range r.Modules {
		if strings.HasPrefix(file, m.Dir+"/") && (!found || len(m.Dir) > len(best.Dir)) {
			best, found = m, true
		}
	}
	return best, found
}

// Affected returns, in dependency order, the modules touched by the changed
// files plus all their transitive dependents. A changed file outside every
// module (Taskfile, lint config, CI) affects all modules.
func (r Repo) Affected(changed []string) []Module {
	hit := make(map[string]bool)
	for _, f := range changed {
		m, ok := r.Owner(f)
		if !ok {
			order, err := r.TopoOrder()
			if err != nil {
				return r.Modules
			}
			return order
		}
		hit[m.Dir] = true
	}
	for grew := true; grew; {
		grew = false
		for _, m := range r.Modules {
			if hit[m.Dir] {
				continue
			}
			for _, dep := range m.Requires {
				if hit[dep] {
					hit[m.Dir], grew = true, true
					break
				}
			}
		}
	}
	var mods []Module
	for _, m := range r.Modules {
		if hit[m.Dir] {
			mods = append(mods, m)
		}
	}
	order, err := r.topo(mods)
	if err != nil {
		return mods
	}
	return order
}
