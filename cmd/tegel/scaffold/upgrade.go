package scaffold

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/mod/semver"

	"github.com/iszla/tegel/cmd/tegel/catalog"
	"github.com/iszla/tegel/cmd/tegel/kit"
)

const (
	cliPath   = catalog.TegelRepo + "/cmd/tegel"
	changelog = "https://" + catalog.TegelRepo + "/blob/main/CHANGELOG.md"
)

// Upgrade brings the service in dir to c's release train: the versions in
// go.mod, then what Sync copies. Of f it uses the output options.
//
// If go can't resolve the new versions, go.mod and go.sum are put back. Code
// that no longer compiles is an error too, but the upgrade stays: that is
// for the developer to change.
func Upgrade(ctx context.Context, dir string, c *catalog.Catalog, f FinalizeOptions) error {
	if c.Train.Train == "" {
		return errors.New("this tegel isn't from a release, so it has no versions to upgrade to")
	}
	tg, err := kit.Open(dir)
	if err != nil {
		return err
	}
	sh := shell{ctx: ctx, dir: dir, stdout: f.Stdout, stderr: f.Stderr, verbose: f.Verbose}

	// An installed tegel knows only the versions of its own release.
	if out, err := sh.output("go", "list", "-m", "-f", "{{.Version}}", cliPath+"@latest"); err != nil {
		fmt.Fprintf(f.Stdout, "Couldn't check for a release after %s: %v\n", c.Train.Train, err)
	} else if latest := strings.TrimSpace(string(out)); semver.Compare(latest, c.Train.Modules[cliPath]) > 0 {
		return fmt.Errorf("there is a release after %s, which this tegel is from. Nothing is changed. For the latest, run:\n  go run %s@latest upgrade", c.Train.Train, cliPath)
	}

	before, err := kit.BuiltModules(ctx, dir)
	if err != nil {
		return err
	}
	unused, err := tg.WithoutMigrations(before)
	if err != nil {
		return err
	}

	restore, err := keep(filepath.Join(dir, "go.mod"), filepath.Join(dir, "go.sum"))
	if err != nil {
		return err
	}
	changed, replaced, err := tg.Upgrade(c.Train)
	if err != nil {
		return err
	}
	short := func(path string) string { return strings.TrimPrefix(path, catalog.TegelRepo+"/") }
	for _, path := range replaced {
		fmt.Fprintf(f.Stdout, "%s has a replace in go.mod, so it is left as it is.\n", short(path))
	}
	if len(changed) == 0 {
		fmt.Fprintf(f.Stdout, "The versions are those of tegel %s or later.\n", c.Train.Train)
	} else {
		if err := sh.run("", "go", "mod", "tidy"); err != nil {
			return errors.Join(fmt.Errorf("go mod tidy: %w (go.mod and go.sum are as they were)", err), restore())
		}
		fmt.Fprintf(f.Stdout, "Upgraded to tegel %s:\n", c.Train.Train)
		for _, u := range changed {
			fmt.Fprintf(f.Stdout, "  %s %s → %s\n", short(u.Path), u.From, u.To)
		}
	}
	if err := sync(ctx, dir, f.Stdout, func(*kit.Target, []kit.ModuleSource) ([]string, error) { return unused, nil }); err != nil {
		return err
	}
	if len(changed) == 0 {
		return nil
	}
	// One small check, for vet's compiling of everything, tests included.
	if err := sh.run("", "go", "vet", "-stdversion", "./..."); err != nil {
		return fmt.Errorf("upgraded, but the code doesn't compile with it yet (%w). What changed: %s", err, changelog)
	}
	_, err = fmt.Fprintf(f.Stdout, "The code compiles. Run its tests, and read what changed: %s\n", changelog)
	return err
}

// keep reads files, and returns a function that puts them back.
func keep(names ...string) (restore func() error, err error) {
	was := map[string][]byte{}
	for _, name := range names {
		b, err := os.ReadFile(name) //nolint:gosec // in the service the user named
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		was[name] = b
	}
	return func() error {
		var errs []error
		for name, b := range was {
			errs = append(errs, os.WriteFile(name, b, kit.FileMode(filepath.Base(name))))
		}
		return errors.Join(errs...)
	}, nil
}
