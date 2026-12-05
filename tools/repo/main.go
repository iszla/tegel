// Command repo is the tegel monorepo tool: it lists modules, computes the
// modules affected by a change, and plans and applies release trains.
//
//	repo modules [--releasable] [--json]
//	repo affected --base <ref> [--json]
//	repo release plan|apply [--train vX.Y.Z]
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/iszla/tegel/tools/repo/internal/gitx"
	"github.com/iszla/tegel/tools/repo/internal/monorepo"
	"github.com/iszla/tegel/tools/repo/internal/release"
)

const modulePrefix = "github.com/iszla/tegel"

func main() {
	dir, err := repoRoot()
	if err == nil {
		err = run(os.Args[1:], os.Stdout, dir)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "repo:", err)
		os.Exit(1)
	}
}

func repoRoot() (string, error) {
	out, err := gitx.New(".").Output("rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

func run(args []string, out io.Writer, dir string) error {
	if len(args) == 0 {
		return errors.New("usage: repo modules|affected|release")
	}
	repo, err := monorepo.Discover(os.DirFS(dir), modulePrefix)
	if err != nil {
		return err
	}
	g := gitx.New(dir)
	switch args[0] {
	case "modules":
		return cmdModules(args[1:], out, repo)
	case "affected":
		return cmdAffected(args[1:], out, repo, g)
	case "release":
		return cmdRelease(args[1:], out, dir, repo, g)
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func cmdModules(args []string, out io.Writer, repo monorepo.Repo) error {
	fs := flag.NewFlagSet("modules", flag.ContinueOnError)
	releasable := fs.Bool("releasable", false, "only list published modules")
	asJSON := fs.Bool("json", false, "print a JSON array")
	if err := fs.Parse(args); err != nil {
		return err
	}
	order, err := repo.TopoOrder()
	if err != nil {
		return err
	}
	var mods []monorepo.Module
	for _, m := range order {
		if !*releasable || m.Releasable() {
			mods = append(mods, m)
		}
	}
	return printDirs(out, mods, *asJSON)
}

func printDirs(out io.Writer, mods []monorepo.Module, asJSON bool) error {
	dirs := make([]string, len(mods))
	for i, m := range mods {
		dirs[i] = m.Dir
	}
	if asJSON {
		return json.NewEncoder(out).Encode(dirs)
	}
	for _, d := range dirs {
		if _, err := fmt.Fprintln(out, d); err != nil {
			return err
		}
	}
	return nil
}

func cmdAffected(args []string, out io.Writer, repo monorepo.Repo, g gitx.Git) error {
	fs := flag.NewFlagSet("affected", flag.ContinueOnError)
	base := fs.String("base", "origin/main", "git ref to compare HEAD against")
	asJSON := fs.Bool("json", false, "print a JSON array")
	if err := fs.Parse(args); err != nil {
		return err
	}
	changed, err := g.ChangedFiles(*base)
	if err != nil {
		return err
	}
	return printDirs(out, repo.Affected(changed), *asJSON)
}

func cmdRelease(args []string, out io.Writer, dir string, repo monorepo.Repo, g gitx.Git) error {
	if len(args) == 0 || (args[0] != "plan" && args[0] != "apply") {
		return errors.New("usage: repo release plan|apply [--train vX.Y.Z]")
	}
	mode := args[0]
	fs := flag.NewFlagSet("release "+mode, flag.ContinueOnError)
	train := fs.String("train", "", "override the computed train version")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}

	plan, err := makePlan(repo, g, *train)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "train %s\n", plan.Train)
	for _, e := range plan.Entries {
		from := e.From
		if from == "" {
			from = "-"
		}
		fmt.Fprintf(out, "  %-28s %-8s -> %-8s (%s)\n", e.Dir, from, e.To, e.Reason)
	}
	if mode == "plan" {
		return nil
	}

	clean, err := g.IsClean()
	if err != nil {
		return err
	}
	if !clean {
		return errors.New("working tree must be clean before release apply")
	}
	return apply(dir, repo, g, plan)
}

func makePlan(repo monorepo.Repo, g gitx.Git, train string) (release.Plan, error) {
	in := release.Input{
		Repo:    repo,
		Current: map[string]string{},
		Commits: map[string][]string{},
		Train:   train,
		// The CLI ships the train (catalog/train.json), so it is in every one.
		TrainHolder: "cmd/tegel",
	}
	var err error
	if in.PrevTrain, err = g.LatestTag(""); err != nil {
		return release.Plan{}, err
	}
	for _, m := range repo.Releasable() {
		cur, err := g.LatestTag(m.Dir + "/")
		if err != nil {
			return release.Plan{}, err
		}
		in.Current[m.Dir] = cur
		if cur == "" {
			continue
		}
		msgs, err := g.CommitsSince(release.TagName(m.Dir, cur), m.Dir, nestedModules(repo, m))
		if err != nil {
			return release.Plan{}, err
		}
		in.Commits[m.Dir] = msgs
	}
	return release.MakePlan(in)
}

// nestedModules returns the dirs of modules living inside m's directory.
func nestedModules(repo monorepo.Repo, m monorepo.Module) []string {
	var out []string
	for _, o := range repo.Modules {
		if strings.HasPrefix(o.Dir, m.Dir+"/") {
			out = append(out, o.Dir)
		}
	}
	return out
}

// catalogTrainFile is the copy of the BOM embedded in the tegel CLI.
const catalogTrainFile = "cmd/tegel/catalog/train.json"

type bomFile struct {
	Train   string            `json:"train"`
	Modules map[string]string `json:"modules"`
}

func apply(dir string, repo monorepo.Repo, g gitx.Git, plan release.Plan) error {
	for _, m := range repo.Modules {
		p := filepath.Join(dir, m.Dir, "go.mod")
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		updated, err := release.SetRequireVersions(data, plan.BOM)
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		if err := os.WriteFile(p, updated, 0o644); err != nil {
			return err
		}
	}

	bom, err := json.MarshalIndent(bomFile{Train: plan.Train, Modules: plan.BOM}, "", "  ")
	if err != nil {
		return err
	}
	bomPath := filepath.Join(dir, "release", "trains", plan.Train+".json")
	if err := os.MkdirAll(filepath.Dir(bomPath), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(bomPath, append(bom, '\n'), 0o644); err != nil {
		return err
	}
	// `tegel new` pins generated services to the train it ships with.
	catalogTrain := filepath.Join(dir, catalogTrainFile)
	if _, err := os.Stat(filepath.Dir(catalogTrain)); err == nil {
		if err := os.WriteFile(catalogTrain, append(bom, '\n'), 0o644); err != nil {
			return err
		}
	}

	if err := g.Run("add", "-A"); err != nil {
		return err
	}
	if err := g.Run("commit", "-q", "-m", "chore(release): "+plan.Train); err != nil {
		return err
	}
	for _, e := range plan.Entries {
		if err := g.Tag(release.TagName(e.Dir, e.To)); err != nil {
			return err
		}
	}
	return g.Tag(plan.Train)
}
