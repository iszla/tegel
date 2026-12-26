// Command tegel scaffolds tegel services: `tegel new shop --with openapi,sqlite`.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"text/tabwriter"

	"golang.org/x/term"

	"github.com/iszla/tegel/cmd/tegel/catalog"
	"github.com/iszla/tegel/cmd/tegel/kit"
	"github.com/iszla/tegel/cmd/tegel/scaffold"
)

const usage = `tegel scaffolds backend services from tegel modules.

Usage:
  tegel new <dir> [flags]   create a service (prompts for anything not given as a flag)
  tegel add kit <ids>       copy kits into an existing service (--dir, default .)
  tegel upgrade             raise the service's tegel modules to the latest
                            release, then sync (--dir, default .; --verbose).
                            An installed tegel only knows its own release, so
                            go run github.com/iszla/tegel/cmd/tegel@latest upgrade
  tegel sync                bring the service up to date with its tegel modules:
                            copy new migrations of those it has some of into
                            migrations/, and add or update the files for its
                            frontend in web/src/tegel/ (--dir, default .); run
                            it after upgrading tegel modules
  tegel migrations [names]  only the migrations; with names, also those of
                            modules it has none of yet, e.g. audit auth/oidc
  tegel modules             list the modules
  tegel kits                list the kits: feature areas copied in as source
  tegel version

Flags for new:
  --module <path>     Go module path, e.g. github.com/acme/shop (required)
  --name <name>       service name (default: directory name)
  --with <ids>        comma-separated modules, e.g. openapi,sqlite,migrate,spa
  --kit <ids>         comma-separated kits; the modules they need are added
  --local <dir>       build against a local tegel checkout (replace directives)
  --skip-install      only write files: no go mod tidy, no npm
  --verbose           show the output of go and npm (else only when they fail)
  --yes               accept that kits are a starting point, not production
                      ready, without being asked (also for add kit)

` + kitNotice + `
`

func main() {
	tty := console{
		interactive: term.IsTerminal(int(os.Stdin.Fd())), //nolint:gosec // fd fits in int
		// Line-based prompts for screen readers (huh's accessible mode).
		accessible: os.Getenv("ACCESSIBLE") != "",
	}
	if err := run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, tty); err != nil {
		fmt.Fprintln(os.Stderr, "tegel:", err)
		os.Exit(1)
	}
}

// console describes the terminal tegel runs in.
type console struct {
	interactive bool // stdin is a terminal: prompt for missing values
	accessible  bool // plain line-based prompts
	kits        fs.FS
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer, tty console) error {
	err := dispatch(args, stdin, stdout, stderr, tty)
	if errors.Is(err, flag.ErrHelp) {
		return nil // `tegel new --help`: the flag set printed the usage
	}
	return err
}

func dispatch(args []string, stdin io.Reader, stdout, stderr io.Writer, tty console) error {
	c, err := catalog.Load()
	if err != nil {
		return err
	}
	if len(args) == 0 {
		_, err := fmt.Fprint(stdout, usage)
		return err
	}
	switch args[0] {
	case "help", "-h", "--help":
		_, err := fmt.Fprint(stdout, usage)
		return err
	case "version":
		v := "devel"
		if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" {
			v = bi.Main.Version
		}
		_, err := fmt.Fprintln(stdout, "tegel", v)
		return err
	case "modules":
		tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		for _, m := range c.Modules {
			fmt.Fprintf(tw, "%s\t%s\t%s\n", m.ID, m.Title, m.Description)
			if len(m.Requires) > 0 {
				fmt.Fprintf(tw, "\t\tneeds: %s\n", needs(m.Requires))
			}
		}
		return tw.Flush()
	case "kits":
		ks, err := loadKits(tty)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "%s Read and test a kit's code before anyone relies on it.\n\n", kitNotice)
		tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		for _, id := range ks.IDs() {
			k, _ := ks.Get(id)
			fmt.Fprintf(tw, "%s\t%s\t%s\n", k.ID, k.Title, k.Description)
			fmt.Fprintf(tw, "\t\tneeds: %s\n", needs(k.Requires.Modules))
		}
		return tw.Flush()
	case "new":
		return runNew(c, args[1:], stdin, stdout, stderr, tty)
	case "sync", "migrations":
		fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
		fs.SetOutput(stderr)
		dir := fs.String("dir", ".", "the service directory")
		// Module names may come before the flags.
		var names []string
		for rest := args[1:]; ; {
			if err := fs.Parse(rest); err != nil {
				return err
			}
			if fs.NArg() == 0 {
				break
			}
			names, rest = append(names, fs.Arg(0)), fs.Args()[1:]
		}
		if args[0] == "sync" {
			if len(names) > 0 {
				return fmt.Errorf("unexpected arguments: %s", strings.Join(names, " "))
			}
			return scaffold.Sync(context.Background(), *dir, stdout)
		}
		return scaffold.CopyModuleMigrations(context.Background(), *dir, stdout, names...)
	case "upgrade":
		fs := flag.NewFlagSet("upgrade", flag.ContinueOnError)
		fs.SetOutput(stderr)
		dir := fs.String("dir", ".", "the service directory")
		verbose := fs.Bool("verbose", false, "show the output of go")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() > 0 {
			return fmt.Errorf("unexpected arguments: %s", strings.Join(fs.Args(), " "))
		}
		return scaffold.Upgrade(context.Background(), *dir, c, scaffold.FinalizeOptions{Verbose: *verbose, Stdout: stdout, Stderr: stderr})
	case "add":
		if len(args) < 2 || args[1] != "kit" {
			return errors.New("usage: tegel add kit <ids> [--dir <service>] [--skip-install]")
		}
		return runAddKit(c, args[2:], stdin, stdout, stderr, tty)
	default:
		return fmt.Errorf("unknown command %q\n\n%s", args[0], usage)
	}
}

func runNew(c *catalog.Catalog, args []string, stdin io.Reader, stdout, stderr io.Writer, tty console) error {
	fs := flag.NewFlagSet("new", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var o scaffold.Options
	var with, kitIDs string
	var skipInstall bool
	fs.StringVar(&o.Module, "module", "", "Go module path")
	fs.StringVar(&o.Name, "name", "", "service name")
	fs.StringVar(&with, "with", "", "comma-separated module ids")
	fs.StringVar(&kitIDs, "kit", "", "comma-separated kit ids")
	fs.StringVar(&o.Local, "local", "", "local tegel checkout")
	fs.BoolVar(&skipInstall, "skip-install", false, "only write files")
	verbose := fs.Bool("verbose", false, "show the output of go and npm")
	yes := fs.Bool("yes", false, "accept that kits are a starting point, not production ready")

	// Allow the directory anywhere among the flags, but nothing else:
	// a stray argument would silently drop the flags after it.
	var dir string
	for {
		if err := fs.Parse(args); err != nil {
			return err
		}
		args = fs.Args()
		if len(args) == 0 {
			break
		}
		if dir != "" {
			return fmt.Errorf("unexpected arguments: %s (one directory only; separate --with and --kit ids with commas, no spaces)", strings.Join(args, " "))
		}
		dir, args = args[0], args[1:]
	}
	withSet := false
	fs.Visit(func(f *flag.Flag) { withSet = withSet || f.Name == "with" })
	if with != "" {
		o.Modules = strings.Split(with, ",")
	}

	if tty.interactive && (dir == "" || o.Module == "" || !withSet) {
		if err := prompt(c, &dir, &o, withSet, stdin, stdout, tty.accessible); err != nil {
			return err
		}
	}
	if dir == "" {
		return errors.New("missing directory: tegel new <dir> --module <path>")
	}
	if o.Name == "" {
		o.Name = dirName(dir)
	}
	if o.Module == "" {
		return errors.New("--module is required (e.g. --module github.com/acme/" + o.Name + ")")
	}
	if o.Local != "" {
		abs, err := filepath.Abs(o.Local)
		if err != nil {
			return err
		}
		o.Local = abs
		if o.LocalModules, err = scaffold.LocalModules(abs); err != nil {
			return err
		}
	}

	var kits []*kit.Kit
	if kitIDs != "" {
		ks, err := loadKits(tty)
		if err != nil {
			return err
		}
		if kits, err = ks.Resolve(strings.Split(kitIDs, ",")); err != nil {
			return err
		}
		for _, k := range kits {
			o.Modules = append(o.Modules, k.Requires.Modules...)
			imports, err := k.RenderImports(o.Module)
			if err != nil {
				return err
			}
			wire, err := k.RenderWire(o.Module)
			if err != nil {
				return err
			}
			o.Kits = append(o.Kits, scaffold.KitWire{Imports: imports, Wire: wire, Web: k.Web, Area: k.Area})
		}
		if err := acceptKits(kits, *yes, stdin, stdout, stderr, tty); err != nil {
			return err
		}
	}

	files, err := scaffold.Render(c, o)
	if err != nil {
		return err
	}
	mods, _ := c.Resolve(o.Modules) // validated by Render
	if err := scaffold.Write(dir, files); err != nil {
		return err
	}
	var goGet, npmPkgs []string
	if len(kits) > 0 {
		tg, err := kit.Open(dir)
		if err != nil {
			return err
		}
		if err := tg.Add(trainName(c), kits...); err != nil {
			return err
		}
		for _, k := range kits {
			goGet, npmPkgs = append(goGet, tg.GoGet(k)...), append(npmPkgs, k.NPM...)
		}
	}
	if !skipInstall {
		_, npmErr := exec.LookPath("npm")
		err := scaffold.Finalize(context.Background(), dir, c, o, scaffold.FinalizeOptions{
			NPM: npmErr == nil, GoGet: goGet, NPMPackages: npmPkgs, Verbose: *verbose, Stdout: stdout, Stderr: stderr,
		})
		if err != nil {
			return fmt.Errorf("files are written to %s, but setup failed: %w", dir, err)
		}
	} else if _, err := fmt.Fprintln(stdout, "\nAfter go mod tidy, run `tegel sync` to copy what the modules bring."); err != nil {
		return err
	}

	ids := make([]string, len(mods))
	for i, m := range mods {
		ids[i] = m.ID
	}
	modList := "core only"
	if len(ids) > 0 {
		modList = strings.Join(ids, ", ")
	}
	for _, k := range kits {
		ids = append(ids, "kit "+k.ID)
	}
	if len(kits) > 0 {
		modList = strings.Join(ids, ", ")
	}
	created := dir
	if o.Name != dirName(dir) {
		created = o.Name + " in " + dir
	}
	_, err = fmt.Fprintf(stdout, "\nCreated %s (%s).\n\nNext (README.md has the rest):\n  cd %s\n  task run\n", created, modList, dir)
	if o.Local != "" && err == nil {
		_, err = fmt.Fprintf(stdout, "\nBuilt against the tegel checkout at %s: go.mod replaces tegel modules with local paths, so task verify, task ci and the pre-push hook from task hooks fail until it requires released versions instead.\n", o.Local)
	}
	return err
}

// dirName is the default service name: the directory's own name, also
// for `tegel new .`.
func dirName(dir string) string {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	return filepath.Base(dir)
}

func loadKits(tty console) (*kit.Set, error) {
	fsys := tty.kits
	if fsys == nil {
		fsys = kitsFS()
	}
	return kit.Load(fsys)
}

func trainName(c *catalog.Catalog) string {
	if c.Train.Train == "" {
		return "unreleased"
	}
	return c.Train.Train
}

func runAddKit(c *catalog.Catalog, args []string, stdin io.Reader, stdout, stderr io.Writer, tty console) error {
	fs := flag.NewFlagSet("add kit", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("dir", ".", "the service directory")
	skipInstall := fs.Bool("skip-install", false, "only copy files: no go get, go mod tidy or npm")
	verbose := fs.Bool("verbose", false, "show the output of go and npm")
	yes := fs.Bool("yes", false, "accept that kits are a starting point, not production ready")
	var ids []string
	for len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		ids, args = append(ids, strings.Split(args[0], ",")...), args[1:]
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	ids = append(ids, fs.Args()...)
	if len(ids) == 0 {
		return errors.New("usage: tegel add kit <ids> [--dir <service>] [--yes]")
	}
	ks, err := loadKits(tty)
	if err != nil {
		return err
	}
	resolved, err := ks.Resolve(ids)
	if err != nil {
		return err
	}
	tg, err := kit.Open(*dir)
	if err != nil {
		return err
	}
	var todo []*kit.Kit
	var errs []error
	for _, k := range resolved {
		if tg.Has(k.ID) && !slices.Contains(ids, k.ID) {
			continue // a required kit the service already has
		}
		if err := tg.Check(k, c); err != nil {
			errs = append(errs, err)
		}
		todo = append(todo, k)
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	if err := acceptKits(todo, *yes, stdin, stdout, stderr, tty); err != nil {
		return err
	}
	if err := tg.Add(trainName(c), todo...); err != nil {
		return err
	}
	var goGet, npmPkgs []string
	for _, k := range todo {
		goGet, npmPkgs = append(goGet, tg.GoGet(k)...), append(npmPkgs, k.NPM...)
		fmt.Fprintf(stdout, "Copied kit %s into %s (recorded in %s).\n", k.ID, *dir, kit.RecordPath)
	}
	if !*skipInstall {
		err := scaffold.AddDependencies(context.Background(), *dir, scaffold.FinalizeOptions{
			GoGet: goGet, NPMPackages: npmPkgs, Verbose: *verbose, Stdout: stdout, Stderr: stderr,
		})
		if err != nil {
			return fmt.Errorf("the kit files are copied, but installing dependencies failed: %w", err)
		}
	} else {
		fmt.Fprintln(stdout, "\nAfter go mod tidy, run `tegel sync` to copy what the modules bring.")
	}
	for _, k := range todo {
		w, err := k.Wiring(tg.Module)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "\n%s", w)
	}
	return nil
}

// needs lists module requirements for people. --with and --kit add them; a
// group is its default (sqlite, auth-local) unless another one is chosen.
func needs(requires []string) string {
	return strings.NewReplacer("group:database", "a database", "group:users", "users (auth-local or auth-oidc)").Replace(strings.Join(requires, ","))
}
