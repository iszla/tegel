package migrate

import (
	"fmt"
	"io/fs"
	"testing/fstest"
)

// Merge combines the migrations of several sources into one, renumbering
// the versioned ones V1, V2, … in argument order (each source's own order
// kept), the way the tegel CLI copies module migrations into a service.
// Repeatables keep their names. Use it in tests and in runnable examples:
//
//	migrate.New(app, d, migrate.Merge(local.Migrations, audit.Migrations, migrations.FS))
//
// A service's real migrations are files in its own migrations/ folder;
// adding a source in the middle renumbers everything after it.
func Merge(sources ...fs.FS) (fs.FS, error) {
	out := fstest.MapFS{}
	n := 0
	for _, src := range sources {
		scripts, err := loadScripts(src)
		if err != nil {
			return nil, err
		}
		for _, s := range scripts {
			name := s.name
			if !s.repeatable() {
				n++
				name = fmt.Sprintf("V%d__%s.sql", n, versionedRE.FindStringSubmatch(name)[2])
			}
			if _, dup := out[name]; dup {
				return nil, fmt.Errorf("migrate: two sources have %s", name)
			}
			out[name] = &fstest.MapFile{Data: []byte(s.sql)}
		}
	}
	return out, nil
}

// MustMerge is Merge for fixed sources, such as embedded migrations in
// tests: it panics on an error.
func MustMerge(sources ...fs.FS) fs.FS {
	fsys, err := Merge(sources...)
	if err != nil {
		panic(err)
	}
	return fsys
}
