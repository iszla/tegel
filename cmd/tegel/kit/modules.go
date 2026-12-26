package kit

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// tegelPrefix starts the path of every tegel module.
const tegelPrefix = "github.com/iszla/tegel/"

// MigratePath is the module that applies a service's migrations.
const MigratePath = tegelPrefix + "modules/migrate"

// ModuleSource is a tegel module the service is built with, and where its
// files are (the module cache, or a local checkout through replace).
type ModuleSource struct {
	Path string
	Dir  string
	// Version is empty for a local checkout.
	Version string
}

// BuiltModules lists the tegel modules whose packages the service in dir
// compiles (not their test dependencies), dependencies first, at the
// versions in its go.mod, which it never changes. The modules must be
// downloaded: run it after go mod tidy.
func BuiltModules(ctx context.Context, dir string) ([]ModuleSource, error) {
	cmd := exec.CommandContext(ctx, "go", "list", "-deps", "-f", "{{with .Module}}{{.Path}}\t{{.Dir}}\t{{if not .Replace}}{{.Version}}{{end}}{{end}}", "./...")
	cmd.Dir = dir
	// Keep the developer's GOFLAGS (build tags); the last -mod wins.
	goflags := strings.TrimSpace(os.Getenv("GOFLAGS") + " -mod=readonly")
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS="+goflags)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list in %s (run go mod tidy first): %w: %s", dir, err, strings.TrimSpace(stderr.String()))
	}
	var mods []ModuleSource
	seen := map[string]bool{}
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		path, rest, _ := strings.Cut(sc.Text(), "\t")
		modDir, version, _ := strings.Cut(rest, "\t")
		if !strings.HasPrefix(path, tegelPrefix) || seen[path] {
			continue
		}
		seen[path] = true
		if modDir == "" {
			return nil, fmt.Errorf("module %s is not downloaded: run go mod download", path)
		}
		mods = append(mods, ModuleSource{Path: path, Dir: modDir, Version: version})
	}
	return mods, sc.Err()
}

// Migrations lists the module's versioned migrations, in version order.
func (m ModuleSource) Migrations() ([]string, error) {
	return moduleMigrations(os.DirFS(m.Dir))
}

// AddModuleMigrations copies the versioned migrations of mods that the
// service doesn't have yet into its migrations/, numbered after its
// highest version, in module order and each module's version order. A
// migration counts as present when a service file has the same name after
// its version (V7__audit_init.sql is audit's V1__audit_init.sql), so
// re-running after an upgrade copies only new ones. It returns the names
// written.
func (t *Target) AddModuleMigrations(mods []ModuleSource) ([]string, error) {
	next, err := nextVersion(t.Migrations)
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for _, m := range t.Migrations {
		if name := migrationName(m); name != "" {
			have[name] = true
		}
	}
	var added []string
	for _, mod := range mods {
		migs, err := moduleMigrations(os.DirFS(mod.Dir))
		if err != nil {
			return added, fmt.Errorf("%s: %w", mod.Path, err)
		}
		for _, m := range migs {
			name := migrationRE.FindStringSubmatch(m)[2]
			if have[name] {
				continue
			}
			b, err := os.ReadFile(filepath.Join(mod.Dir, "migrations", m)) //nolint:gosec // a tegel module's own file
			if err != nil {
				return added, err
			}
			out := fmt.Sprintf("V%d__%s", next, name)
			if out != filepath.Base(out) {
				return added, fmt.Errorf("%s: migration %s: a file name must not contain a path", mod.Path, m)
			}
			if err := os.MkdirAll(filepath.Join(t.Dir, "migrations"), DirMode); err != nil {
				return added, err
			}
			if err := os.WriteFile(filepath.Join(t.Dir, "migrations", out), b, FileMode(out)); err != nil { //nolint:gosec // out is a bare file name (checked above) in the service's migrations/
				return added, err
			}
			t.Migrations = append(t.Migrations, out)
			have[name] = true
			added = append(added, out)
			next++
		}
	}
	return added, nil
}

// moduleMigrations lists migrations/V<n>__*.sql of a module, in version
// order.
func moduleMigrations(fsys fs.FS) ([]string, error) {
	entries, err := fs.ReadDir(fsys, "migrations")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() && migrationRE.MatchString(e.Name()) {
			out = append(out, e.Name())
		}
	}
	slices.SortFunc(out, func(a, b string) int { return version(a) - version(b) })
	return out, nil
}
