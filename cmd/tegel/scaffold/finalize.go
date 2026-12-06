package scaffold

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/mod/modfile"

	"github.com/iszla/tegel/cmd/tegel/catalog"
	"github.com/iszla/tegel/cmd/tegel/kit"
)

// LocalModules lists the library modules of a tegel checkout at root (from
// its go.work), skipping tools/, examples/, kits/ and cmd/.
func LocalModules(root string) ([]string, error) {
	b, err := os.ReadFile(filepath.Join(root, "go.work")) //nolint:gosec // reading the checkout the user named is the point
	if err != nil {
		return nil, fmt.Errorf("%s is not a tegel checkout: %w", root, err)
	}
	wf, err := modfile.ParseWork("go.work", b, nil)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, u := range wf.Use {
		dir := strings.TrimPrefix(filepath.ToSlash(u.Path), "./")
		top, _, _ := strings.Cut(dir, "/")
		if top == "tools" || top == "examples" || top == "kits" || top == "cmd" {
			continue
		}
		out = append(out, dir)
	}
	slices.Sort(out)
	return out, nil
}

// FinalizeOptions controls the steps that need external toolchains.
type FinalizeOptions struct {
	// NPM installs and builds web/ (and generates the typed API client).
	NPM bool
	// GoGet and NPMPackages are extra dependencies (path@version) the
	// service's kits need.
	GoGet       []string
	NPMPackages []string
	Stdout      io.Writer
	Stderr      io.Writer
}

// Finalize runs in a freshly written service: go mod tidy (resolving tegel
// modules), the OpenAPI export for the frontend, and the npm build.
func Finalize(ctx context.Context, dir string, c *catalog.Catalog, o Options, f FinalizeOptions) error {
	mods, err := c.Resolve(o.Modules)
	if err != nil {
		return err
	}
	has := map[string]bool{}
	for _, m := range mods {
		has[m.ID] = true
	}
	sh := shell{ctx: ctx, dir: dir, stdout: f.Stdout, stderr: f.Stderr}

	if len(f.GoGet) > 0 {
		if err := sh.run("", "go", append([]string{"get"}, f.GoGet...)...); err != nil {
			return fmt.Errorf("go get: %w", err)
		}
	}
	if err := sh.run("", "go", "mod", "tidy"); err != nil {
		hint := ""
		if o.Local == "" {
			hint = " (is tegel released? use --local <tegel checkout> to build against a local copy)"
		}
		return fmt.Errorf("go mod tidy: %w%s", err, hint)
	}
	if err := CopyModuleMigrations(ctx, dir, f.Stdout); err != nil {
		return err
	}
	if has["spa"] && has["openapi"] {
		spec, err := sh.output("go", "run", ".", "openapi")
		if err != nil {
			return fmt.Errorf("export openapi spec: %w", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "web", "openapi.json"), spec, 0o600); err != nil {
			return err
		}
	}
	if has["spa"] && f.NPM {
		steps := [][]string{append([]string{"npm", "install"}, f.NPMPackages...)}
		if has["openapi"] {
			steps = append(steps, []string{"npm", "run", "api"})
		}
		steps = append(steps, []string{"npm", "run", "build"})
		for _, s := range steps {
			if err := sh.run("web", s[0], s[1:]...); err != nil {
				return fmt.Errorf("%s: %w", strings.Join(s, " "), err)
			}
		}
	}
	return nil
}

// CopyModuleMigrations copies the migrations of the tegel modules the
// service in dir builds with that it doesn't have yet. Module tables exist
// only through these files: modules check them at start, never create
// them. Run it after go mod tidy, and again after upgrading tegel modules.
func CopyModuleMigrations(ctx context.Context, dir string, stdout io.Writer) error {
	tg, err := kit.Open(dir)
	if err != nil {
		return err
	}
	mods, err := kit.BuiltModules(ctx, dir)
	if err != nil {
		return fmt.Errorf("module migrations: %w", err)
	}
	if !slices.ContainsFunc(mods, func(m kit.ModuleSource) bool { return m.Path == kit.MigratePath }) {
		// Nothing would apply them, and they'd take the version numbers
		// the service's own migrations need once it adds a database.
		var with []string
		for _, m := range mods {
			if migs, err := m.Migrations(); err != nil {
				return fmt.Errorf("module migrations: %s: %w", m.Path, err)
			} else if len(migs) > 0 {
				with = append(with, strings.TrimPrefix(m.Path, catalog.TegelRepo+"/"))
			}
		}
		if len(with) > 0 {
			_, err = fmt.Fprintf(stdout, "Module migrations not copied (%s): the service doesn't use modules/migrate. Run `tegel migrations` after adding it.\n", strings.Join(with, ", "))
		}
		return err
	}
	added, err := tg.AddModuleMigrations(mods)
	for _, name := range added {
		fmt.Fprintf(stdout, "Added migrations/%s\n", name)
	}
	if err != nil {
		return fmt.Errorf("module migrations: %w", err)
	}
	if len(added) == 0 {
		_, err = fmt.Fprintln(stdout, "Module migrations are up to date.")
	}
	return err
}

// AddDependencies installs a kit's dependencies in an existing service:
// go get, go mod tidy, and npm install in web/ when it has npm packages.
func AddDependencies(ctx context.Context, dir string, goGet, npmPackages []string, stdout, stderr io.Writer) error {
	sh := shell{ctx: ctx, dir: dir, stdout: stdout, stderr: stderr}
	if len(goGet) > 0 {
		if err := sh.run("", "go", append([]string{"get"}, goGet...)...); err != nil {
			return fmt.Errorf("go get: %w", err)
		}
	}
	if err := sh.run("", "go", "mod", "tidy"); err != nil {
		return fmt.Errorf("go mod tidy: %w", err)
	}
	if err := CopyModuleMigrations(ctx, dir, stdout); err != nil {
		return err
	}
	if len(npmPackages) > 0 {
		if err := sh.run("web", "npm", append([]string{"install"}, npmPackages...)...); err != nil {
			return fmt.Errorf("npm install: %w", err)
		}
	}
	return nil
}

type shell struct {
	ctx            context.Context
	dir            string
	stdout, stderr io.Writer
}

func (s shell) cmd(sub, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(s.ctx, name, args...) //nolint:gosec // fixed go/npm commands from this package
	cmd.Dir = filepath.Join(s.dir, sub)
	// The new service is its own module, even when created inside a workspace;
	// never hang on a git credential prompt.
	cmd.Env = append(os.Environ(), "GOWORK=off", "GIT_TERMINAL_PROMPT=0")
	cmd.Stderr = s.stderr
	return cmd
}

func (s shell) run(sub, name string, args ...string) error {
	cmd := s.cmd(sub, name, args...)
	cmd.Stdout = s.stdout
	return cmd.Run()
}

func (s shell) output(name string, args ...string) ([]byte, error) {
	out, err := s.cmd("", name, args...).Output()
	if ee, ok := errors.AsType[*exec.ExitError](err); ok {
		return nil, fmt.Errorf("%w: %s", err, ee.Stderr)
	}
	return out, err
}
