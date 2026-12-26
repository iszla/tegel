package scaffold

import (
	"bytes"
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
	// Verbose shows the tools' own output; otherwise it is shown only
	// for a step that fails.
	Verbose bool
	Stdout  io.Writer
	Stderr  io.Writer
}

// Finalize runs in a freshly written service: go mod tidy (resolving tegel
// modules), the modules' migrations and browser files, the OpenAPI export for the frontend,
// and the npm build. When a step fails, the error lists the steps left to
// run by hand. Without NPM it prints the npm steps instead of running them.
func Finalize(ctx context.Context, dir string, c *catalog.Catalog, o Options, f FinalizeOptions) error {
	mods, err := c.Resolve(o.Modules)
	if err != nil {
		return err
	}
	has := map[string]bool{}
	for _, m := range mods {
		has[m.ID] = true
	}
	sh := shell{ctx: ctx, dir: dir, stdout: f.Stdout, stderr: f.Stderr, verbose: f.Verbose}

	// manual is how the developer runs a step by hand, in the service.
	type step struct {
		manual string
		run    func() error
	}
	var steps []step
	if len(f.GoGet) > 0 {
		args := append([]string{"get"}, f.GoGet...)
		steps = append(steps, step{"go " + strings.Join(args, " "), func() error {
			if err := sh.run("", "go", args...); err != nil {
				return fmt.Errorf("go get: %w", err)
			}
			return nil
		}})
	}
	steps = append(steps, step{"go mod tidy", func() error {
		if err := sh.run("", "go", "mod", "tidy"); err != nil {
			hint := ""
			if o.Local == "" {
				hint = " (is tegel released? use --local <tegel checkout> to build against a local copy)"
			}
			return fmt.Errorf("go mod tidy: %w%s", err, hint)
		}
		return nil
	}}, step{"tegel sync", func() error {
		return Sync(ctx, dir, f.Stdout)
	}})
	if has["spa"] && has["openapi"] {
		steps = append(steps, step{"go run . openapi > web/openapi.json", func() error {
			spec, err := sh.output("go", "run", ".", "openapi")
			if err != nil {
				return fmt.Errorf("export openapi spec: %w", err)
			}
			return os.WriteFile(filepath.Join(dir, "web", "openapi.json"), spec, kit.FileMode("openapi.json"))
		}})
	}
	var npm [][]string
	if has["spa"] {
		npm = append(npm, append([]string{"npm", "install"}, f.NPMPackages...))
		if has["openapi"] {
			npm = append(npm, []string{"npm", "run", "api"})
		}
		npm = append(npm, []string{"npm", "run", "build"})
	}
	npmManual := make([]string, len(npm))
	for i, s := range npm {
		npmManual[i] = strings.Join(s, " ")
	}
	if len(npm) > 0 && f.NPM {
		steps = append(steps, step{"cd web && " + strings.Join(npmManual, " && "), func() error {
			for _, s := range npm {
				if err := sh.run("web", s[0], s[1:]...); err != nil {
					return fmt.Errorf("%s: %w", strings.Join(s, " "), err)
				}
			}
			return nil
		}})
	}

	for i, s := range steps {
		if _, err := fmt.Fprintf(f.Stdout, "Running %s\n", s.manual); err != nil {
			return err
		}
		if err := s.run(); err != nil {
			var left []string
			for _, s := range steps[i:] {
				left = append(left, "  "+s.manual)
			}
			return fmt.Errorf("%w\n\nFix that, then finish in %s:\n%s", err, dir, strings.Join(left, "\n"))
		}
	}
	if len(npm) > 0 && !f.NPM {
		// Without package-lock.json the Dockerfile's build fails too.
		_, err := fmt.Fprintf(f.Stdout, "\nnpm not found: web/ is not built. Install Node.js, then run:\n  cd web && %s\n", strings.Join(npmManual, " && "))
		return err
	}
	return nil
}

// Sync brings the service in dir up to date with the tegel modules it builds
// with: it copies migrations it doesn't have, and adds or updates the files
// for its frontend. Run it after go mod tidy, and again after upgrading
// tegel modules.
func Sync(ctx context.Context, dir string, stdout io.Writer) error {
	return sync(ctx, dir, stdout, nil)
}

// sync is Sync without the migrations of the modules in unused.
func sync(ctx context.Context, dir string, stdout io.Writer, unused []string) error {
	if err := copyModuleMigrations(ctx, dir, stdout, unused); err != nil {
		return err
	}
	tg, err := kit.Open(dir)
	if err != nil {
		return err
	}
	mods, err := kit.BuiltModules(ctx, dir)
	if err != nil {
		return fmt.Errorf("browser files: %w", err)
	}
	written, edited, err := tg.SyncBrowserFiles(mods)
	for _, name := range written {
		fmt.Fprintf(stdout, "Wrote %s\n", name)
	}
	for _, name := range edited {
		fmt.Fprintf(stdout, "%s was edited, so it is left as it is. Delete it and run `tegel sync` again to get tegel's.\n", name)
	}
	if err != nil {
		return fmt.Errorf("browser files: %w", err)
	}
	if len(written)+len(edited) == 0 {
		_, err = fmt.Fprintln(stdout, "Browser files are up to date.")
	}
	return err
}

// CopyModuleMigrations copies the migrations of the tegel modules the
// service in dir builds with that it doesn't have yet. Module tables exist
// only through these files: modules check them at start, never create
// them. Run it after go mod tidy, and again after upgrading tegel modules.
func CopyModuleMigrations(ctx context.Context, dir string, stdout io.Writer) error {
	return copyModuleMigrations(ctx, dir, stdout, nil)
}

func copyModuleMigrations(ctx context.Context, dir string, stdout io.Writer, unused []string) error {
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
			_, err = fmt.Fprintf(stdout, "Module migrations not copied (%s): the service doesn't use modules/migrate. Run `tegel sync` after adding it.\n", strings.Join(with, ", "))
		}
		return err
	}
	var without []string
	mods = slices.DeleteFunc(mods, func(m kit.ModuleSource) bool {
		if !slices.Contains(unused, m.Path) {
			return false
		}
		without = append(without, strings.TrimPrefix(m.Path, catalog.TegelRepo+"/"))
		return true
	})
	if len(without) > 0 {
		fmt.Fprintf(stdout, "Still without the migrations of %s, which the service had none of. If it uses their tables, run `tegel sync`.\n", strings.Join(without, ", "))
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

// AddDependencies installs a kit's dependencies (f.GoGet, f.NPMPackages)
// in an existing service: go get, go mod tidy, and npm install in web/
// when it has npm packages.
func AddDependencies(ctx context.Context, dir string, f FinalizeOptions) error {
	stdout := f.Stdout
	sh := shell{ctx: ctx, dir: dir, stdout: stdout, stderr: f.Stderr, verbose: f.Verbose}
	goGet, npmPackages := f.GoGet, f.NPMPackages
	if len(goGet) > 0 {
		if err := sh.run("", "go", append([]string{"get"}, goGet...)...); err != nil {
			return fmt.Errorf("go get: %w", err)
		}
	}
	if err := sh.run("", "go", "mod", "tidy"); err != nil {
		return fmt.Errorf("go mod tidy: %w", err)
	}
	if err := Sync(ctx, dir, stdout); err != nil {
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
	verbose        bool // pass the tools' output through, not only on failure
}

func (s shell) cmd(sub, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(s.ctx, name, args...) //nolint:gosec // fixed go/npm commands from this package
	cmd.Dir = filepath.Join(s.dir, sub)
	// The new service is its own module, even when created inside a workspace;
	// never hang on a git credential prompt.
	cmd.Env = append(os.Environ(), "GOWORK=off", "GIT_TERMINAL_PROMPT=0")
	return cmd
}

// run runs a tool. Its output (go's module lookups, npm's progress) is
// shown when the tool fails or the shell is verbose.
func (s shell) run(sub, name string, args ...string) error {
	cmd := s.cmd(sub, name, args...)
	if s.verbose {
		cmd.Stdout, cmd.Stderr = s.stdout, s.stderr
		return cmd.Run()
	}
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	if err != nil {
		_, _ = s.stderr.Write(out.Bytes())
	}
	return err
}

func (s shell) output(name string, args ...string) ([]byte, error) {
	out, err := s.cmd("", name, args...).Output()
	if ee, ok := errors.AsType[*exec.ExitError](err); ok {
		return nil, fmt.Errorf("%w: %s", err, ee.Stderr)
	}
	return out, err
}
