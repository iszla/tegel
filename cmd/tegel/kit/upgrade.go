package kit

import (
	"os"
	"path/filepath"
	"slices"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/semver"

	"github.com/iszla/tegel/cmd/tegel/catalog"
)

// Upgraded is a tegel module that got another version in go.mod.
type Upgraded struct{ Path, From, To string }

// Upgrade raises the tegel modules in the service's go.mod to the versions
// of train, and writes the file if any changed. Modules that are newer
// already, or that the train doesn't have, stay as they are. So do those
// with a replace, which it returns too: their version means nothing.
//
// It edits go.mod itself, because `go get <module>@<version>` fails for a
// module version that is also the name of a train (v0.8.0): go then tries
// the repo's root as a module, and there is none.
func (t *Target) Upgrade(train catalog.Train) (changed []Upgraded, replaced []string, err error) {
	for _, r := range slices.Clone(t.gomod.Require) {
		path, from, to := r.Mod.Path, r.Mod.Version, train.Modules[r.Mod.Path]
		switch {
		case to == "":
			continue
		case t.replaced(path):
			replaced = append(replaced, path)
			continue
		case semver.Compare(from, to) >= 0:
			continue
		}
		if err := t.gomod.AddRequire(path, to); err != nil {
			return nil, nil, err
		}
		changed = append(changed, Upgraded{Path: path, From: from, To: to})
	}
	if len(changed) == 0 {
		return nil, replaced, nil
	}
	name := filepath.Join(t.Dir, "go.mod")
	return changed, replaced, os.WriteFile(name, modfile.Format(t.gomod.Syntax), FileMode("go.mod")) //nolint:gosec // the service the user named
}

// WithoutMigrations lists those of mods that have migrations of which the
// service has none. A service that works without them builds with the module
// but doesn't use its tables.
func (t *Target) WithoutMigrations(mods []ModuleSource) ([]string, error) {
	have := map[string]bool{}
	for _, m := range t.Migrations {
		have[migrationName(m)] = true
	}
	var out []string
	for _, mod := range mods {
		migs, err := mod.Migrations()
		if err != nil {
			return nil, err
		}
		if len(migs) > 0 && !slices.ContainsFunc(migs, func(m string) bool { return have[migrationName(m)] }) {
			out = append(out, mod.Path)
		}
	}
	return out, nil
}
