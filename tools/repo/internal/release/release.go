// Package release plans a release train: which modules get new versions,
// what those versions are, and the BOM of the resulting train.
package release

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/semver"

	"github.com/iszla/tegel/tools/repo/internal/monorepo"
)

// Bump is the size of a version increment.
type Bump int

// Bump sizes, ordered so that max() picks the largest.
const (
	None Bump = iota
	Patch
	Minor
	Major
)

func (b Bump) String() string {
	return [...]string{"none", "patch", "minor", "major"}[b]
}

// FirstVersion is the version of a module's first release.
const FirstVersion = "v0.1.0"

var subjectRE = regexp.MustCompile(`^(\w+)(\([^)]*\))?(!)?:`)

// BumpFor maps a conventional commit message to a bump.
func BumpFor(msg string) Bump {
	subject, body, _ := strings.Cut(msg, "\n")
	m := subjectRE.FindStringSubmatch(subject)
	if m == nil {
		return None
	}
	if m[3] == "!" || strings.Contains(body, "BREAKING CHANGE:") || strings.Contains(body, "BREAKING-CHANGE:") {
		return Major
	}
	switch m[1] {
	case "feat":
		return Minor
	case "fix", "perf", "refactor":
		return Patch
	default:
		return None
	}
}

// Next returns the version after cur. An empty cur means the module was
// never released and yields FirstVersion. Before v1, a major bump only
// bumps the minor version.
func Next(cur string, b Bump) (string, error) {
	if cur == "" {
		return FirstVersion, nil
	}
	if !semver.IsValid(cur) || semver.Prerelease(cur) != "" || semver.Build(cur) != "" {
		return "", fmt.Errorf("invalid release version %q", cur)
	}
	parts := strings.Split(strings.TrimPrefix(semver.Canonical(cur), "v"), ".")
	var n [3]int
	for i, s := range parts {
		v, err := strconv.Atoi(s)
		if err != nil {
			return "", fmt.Errorf("invalid release version %q: %w", cur, err)
		}
		n[i] = v
	}
	if b == Major && n[0] == 0 {
		b = Minor
	}
	switch b {
	case Major:
		n = [3]int{n[0] + 1, 0, 0}
	case Minor:
		n = [3]int{n[0], n[1] + 1, 0}
	case Patch:
		n[2]++
	case None:
	}
	return fmt.Sprintf("v%d.%d.%d", n[0], n[1], n[2]), nil
}

// TagName is the git tag for a module version, e.g. "modules/spa/v0.1.0".
func TagName(dir, version string) string {
	return dir + "/" + version
}

// Input describes the repository state to plan a release from.
type Input struct {
	Repo monorepo.Repo
	// Current maps module Dir to its latest released version; missing means never released.
	Current map[string]string
	// Commits maps module Dir to the commit messages touching it since its latest release.
	Commits map[string][]string
	// PrevTrain is the latest release train version; empty for the first train.
	PrevTrain string
	// Train overrides the computed train version when non-empty.
	Train string
	// TrainHolder is the Dir of the module that ships the train's BOM (the
	// CLI pins generated services to it). It is released in every train,
	// so the latest version always carries the latest train.
	TrainHolder string
}

// Entry is one module getting a new version.
type Entry struct {
	Dir, Path, From, To, Reason string
	bump                        Bump
}

// Plan is a release train.
type Plan struct {
	Train string
	// Entries are in dependency order.
	Entries []Entry
	// BOM maps module path to version for every releasable module in the train.
	BOM map[string]string
}

// ErrNothingToRelease is returned when no module needs a new version.
var ErrNothingToRelease = errors.New("nothing to release")

// MakePlan computes the release plan.
func MakePlan(in Input) (Plan, error) {
	order, err := in.Repo.TopoOrder()
	if err != nil {
		return Plan{}, err
	}
	plan := Plan{BOM: map[string]string{}}
	bumped := map[string]bool{}
	trainBump := None

	for _, m := range order {
		if !m.Releasable() {
			continue
		}
		cur := in.Current[m.Dir]
		e := Entry{Dir: m.Dir, Path: m.Path, From: cur}
		if cur == "" {
			e.bump, e.Reason = Minor, "first release"
		} else {
			for _, msg := range in.Commits[m.Dir] {
				e.bump = max(e.bump, BumpFor(msg))
			}
			if e.bump > None {
				e.Reason = e.bump.String() + " changes"
			} else {
				for _, dep := range m.Requires {
					if bumped[dep] {
						e.bump, e.Reason = Patch, "dependency "+dep+" updated"
						break
					}
				}
			}
		}
		if e.bump == None {
			plan.BOM[m.Path] = cur
			continue
		}
		if e.To, err = Next(cur, e.bump); err != nil {
			return Plan{}, fmt.Errorf("%s: %w", m.Dir, err)
		}
		bumped[m.Dir] = true
		trainBump = max(trainBump, e.bump)
		plan.BOM[m.Path] = e.To
		plan.Entries = append(plan.Entries, e)
	}

	if len(plan.Entries) == 0 {
		return Plan{}, ErrNothingToRelease
	}
	if err := plan.releaseHolder(in); err != nil {
		return Plan{}, err
	}
	plan.Train = in.Train
	if plan.Train == "" {
		if plan.Train, err = Next(in.PrevTrain, trainBump); err != nil {
			return Plan{}, fmt.Errorf("train: %w", err)
		}
	}
	return plan, nil
}

// releaseHolder adds a patch release of the train holder when the train
// releases other modules but not it.
func (plan *Plan) releaseHolder(in Input) error {
	if in.TrainHolder == "" || slices.ContainsFunc(plan.Entries, func(e Entry) bool { return e.Dir == in.TrainHolder }) {
		return nil
	}
	for _, m := range in.Repo.Modules {
		if m.Dir != in.TrainHolder || !m.Releasable() {
			continue
		}
		cur := in.Current[m.Dir]
		to, err := Next(cur, Patch)
		if err != nil {
			return fmt.Errorf("%s: %w", m.Dir, err)
		}
		plan.Entries = append(plan.Entries, Entry{Dir: m.Dir, Path: m.Path, From: cur, To: to, Reason: "ships the new train", bump: Patch})
		plan.BOM[m.Path] = to
	}
	return nil
}

// SetRequireVersions rewrites the versions of already-required modules
// listed in versions. Other requires and replace directives are untouched.
func SetRequireVersions(gomod []byte, versions map[string]string) ([]byte, error) {
	f, err := modfile.Parse("go.mod", gomod, nil)
	if err != nil {
		return nil, err
	}
	for _, r := range f.Require {
		if v, ok := versions[r.Mod.Path]; ok && v != "" {
			if err := f.AddRequire(r.Mod.Path, v); err != nil {
				return nil, err
			}
		}
	}
	f.Cleanup()
	return f.Format()
}
