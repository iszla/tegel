package main

import (
	"io/fs"
	"os"
	"path"
	"regexp"
	"strings"
	"testing"
)

var moduleMigrationRE = regexp.MustCompile(`^V\d+__([a-z0-9_]+)\.sql$`)

// TestModuleMigrationNames keeps the migrations tegel copies into services
// recognisable and apart: services know a copied migration by its name
// after the version, so every module's names start with the module
// (modules/auth/local → auth_local_…) and no two modules share one. A
// module with migrations also embeds them for tests (<pkg>.Migrations).
func TestModuleMigrationNames(t *testing.T) {
	root := os.DirFS("../../modules")
	owner := map[string]string{}
	found := 0
	err := fs.WalkDir(root, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() || d.Name() != "migrations" {
			return err
		}
		mod := path.Dir(p)
		prefix := strings.ReplaceAll(mod, "/", "_") + "_"
		entries, err := fs.ReadDir(root, p)
		if err != nil {
			return err
		}
		for _, e := range entries {
			m := moduleMigrationRE.FindStringSubmatch(e.Name())
			switch {
			case m == nil:
				t.Errorf("modules/%s/%s: name it V<n>__%s<what>.sql", p, e.Name(), prefix)
				continue
			case !strings.HasPrefix(m[1], prefix):
				t.Errorf("modules/%s/%s: must start with %s after the version", p, e.Name(), prefix)
			}
			if other, dup := owner[m[1]]; dup {
				t.Errorf("modules/%s/%s: modules/%s has a migration of the same name", p, e.Name(), other)
			}
			owner[m[1]] = mod
			found++
		}
		goFiles, _ := fs.Glob(root, mod+"/*.go")
		embedded := false
		for _, g := range goFiles {
			b, _ := fs.ReadFile(root, g)
			embedded = embedded || strings.Contains(string(b), "//go:embed migrations/*.sql")
		}
		if !embedded {
			t.Errorf("modules/%s: embed migrations/*.sql as Migrations", mod)
		}
		return fs.SkipDir
	})
	if err != nil {
		t.Fatal(err)
	}
	if found == 0 {
		t.Fatal("no module migrations found")
	}
}
