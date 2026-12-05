package release_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/iszla/tegel/tools/repo/internal/monorepo"
	"github.com/iszla/tegel/tools/repo/internal/release"
)

func TestBumpFromConventionalCommits(t *testing.T) {
	cases := []struct {
		msg  string
		want release.Bump
	}{
		{"feat: add spa module", release.Minor},
		{"feat(spa): dev proxy", release.Minor},
		{"fix: nil pointer", release.Patch},
		{"perf(db): faster pool", release.Patch},
		{"refactor: tidy", release.Patch},
		{"feat!: rename New", release.Major},
		{"fix(core)!: drop option", release.Major},
		{"feat: thing\n\nBREAKING CHANGE: removed X", release.Major},
		{"docs: readme", release.None},
		{"chore: deps", release.None},
		{"test: more", release.None},
		{"random message", release.None},
	}
	for _, c := range cases {
		if got := release.BumpFor(c.msg); got != c.want {
			t.Errorf("BumpFor(%q) = %v, want %v", c.msg, got, c.want)
		}
	}
}

func TestNextVersion(t *testing.T) {
	cases := []struct {
		cur  string
		bump release.Bump
		want string
	}{
		{"", release.Patch, "v0.1.0"},
		{"", release.Major, "v0.1.0"},
		{"v0.1.0", release.Patch, "v0.1.1"},
		{"v0.1.3", release.Minor, "v0.2.0"},
		{"v0.4.2", release.Major, "v0.5.0"}, // pre-1.0: breaking bumps minor
		{"v1.2.3", release.Major, "v2.0.0"},
		{"v1.2.3", release.Minor, "v1.3.0"},
		{"v1.2.3", release.None, "v1.2.3"},
	}
	for _, c := range cases {
		got, err := release.Next(c.cur, c.bump)
		if err != nil {
			t.Fatalf("Next(%q): %v", c.cur, err)
		}
		if got != c.want {
			t.Errorf("Next(%q, %v) = %q, want %q", c.cur, c.bump, got, c.want)
		}
	}
	if _, err := release.Next("garbage", release.Patch); err == nil {
		t.Error("expected error for invalid version")
	}
}

const p = "github.com/iszla/tegel"

func repo() monorepo.Repo {
	return monorepo.Repo{Modules: []monorepo.Module{
		{Dir: "core", Path: p + "/core"},
		{Dir: "examples/todo", Path: p + "/examples/todo", Requires: []string{"modules/spa"}},
		{Dir: "modules/db", Path: p + "/modules/db", Requires: []string{"core"}},
		{Dir: "modules/spa", Path: p + "/modules/spa", Requires: []string{"core"}},
	}}
}

func entry(t *testing.T, plan release.Plan, dir string) release.Entry {
	t.Helper()
	for _, e := range plan.Entries {
		if e.Dir == dir {
			return e
		}
	}
	t.Fatalf("no entry for %s in %+v", dir, plan.Entries)
	return release.Entry{}
}

func TestPlanFirstReleaseOfEverything(t *testing.T) {
	plan, err := release.MakePlan(release.Input{Repo: repo()})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Entries) != 3 {
		t.Fatalf("entries = %+v", plan.Entries)
	}
	if plan.Entries[0].Dir != "core" {
		t.Fatalf("core must be first, got %s", plan.Entries[0].Dir)
	}
	for _, e := range plan.Entries {
		if e.To != "v0.1.0" || e.From != "" {
			t.Errorf("%s: %q -> %q", e.Dir, e.From, e.To)
		}
	}
	if plan.Train != "v0.1.0" {
		t.Errorf("train = %q", plan.Train)
	}
	if plan.BOM[p+"/modules/spa"] != "v0.1.0" {
		t.Errorf("bom = %v", plan.BOM)
	}
	if _, ok := plan.BOM[p+"/examples/todo"]; ok {
		t.Error("examples must not be in the BOM")
	}
}

func TestPlanBumpsChangedModuleAndPatchesDependents(t *testing.T) {
	plan, err := release.MakePlan(release.Input{
		Repo:      repo(),
		Current:   map[string]string{"core": "v0.1.0", "modules/db": "v0.1.0", "modules/spa": "v0.2.0"},
		Commits:   map[string][]string{"core": {"feat: new middleware", "fix: typo"}},
		PrevTrain: "v0.3.0",
	})
	if err != nil {
		t.Fatal(err)
	}
	if e := entry(t, plan, "core"); e.To != "v0.2.0" {
		t.Errorf("core -> %s", e.To)
	}
	if e := entry(t, plan, "modules/db"); e.To != "v0.1.1" || !strings.Contains(e.Reason, "dependency") {
		t.Errorf("db -> %s (%s)", e.To, e.Reason)
	}
	if e := entry(t, plan, "modules/spa"); e.To != "v0.2.1" {
		t.Errorf("spa -> %s", e.To)
	}
	if plan.Train != "v0.4.0" {
		t.Errorf("train = %s", plan.Train)
	}
}

func TestPlanLeafChangeLeavesOthersAlone(t *testing.T) {
	plan, err := release.MakePlan(release.Input{
		Repo:      repo(),
		Current:   map[string]string{"core": "v0.1.0", "modules/db": "v0.1.0", "modules/spa": "v0.2.0"},
		Commits:   map[string][]string{"modules/spa": {"fix: cache header"}},
		PrevTrain: "v0.3.0",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Entries) != 1 || plan.Entries[0].To != "v0.2.1" {
		t.Fatalf("entries = %+v", plan.Entries)
	}
	if plan.BOM[p+"/core"] != "v0.1.0" {
		t.Errorf("unchanged modules keep their version in the BOM: %v", plan.BOM)
	}
	if plan.Train != "v0.3.1" {
		t.Errorf("train = %s", plan.Train)
	}
}

func TestPlanIgnoresNonReleasingCommits(t *testing.T) {
	_, err := release.MakePlan(release.Input{
		Repo:      repo(),
		Current:   map[string]string{"core": "v0.1.0", "modules/db": "v0.1.0", "modules/spa": "v0.2.0"},
		Commits:   map[string][]string{"core": {"docs: readme", "test: cover"}},
		PrevTrain: "v0.3.0",
	})
	if err == nil {
		t.Fatal("expected nothing-to-release error")
	}
}

func TestPlanTrainOverride(t *testing.T) {
	plan, err := release.MakePlan(release.Input{Repo: repo(), Train: "v0.9.0"})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Train != "v0.9.0" {
		t.Errorf("train = %s", plan.Train)
	}
}

func TestTagName(t *testing.T) {
	if got := release.TagName("modules/db/postgres", "v0.1.0"); got != "modules/db/postgres/v0.1.0" {
		t.Errorf("got %s", got)
	}
}

func TestSetRequireVersionsKeepsReplaceAndOtherRequires(t *testing.T) {
	in := `module github.com/iszla/tegel/modules/spa

go 1.27

require (
	github.com/go-chi/chi/v5 v5.2.0
	github.com/iszla/tegel/core v0.0.0
)

replace github.com/iszla/tegel/core => ../../core
`
	out, err := release.SetRequireVersions([]byte(in), map[string]string{
		p + "/core":       "v0.2.0",
		p + "/modules/db": "v0.1.0", // not required: must not be added
	})
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, want := range []string{
		"github.com/iszla/tegel/core v0.2.0",
		"github.com/go-chi/chi/v5 v5.2.0",
		"replace github.com/iszla/tegel/core => ../../core",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in:\n%s", want, s)
		}
	}
	if strings.Contains(s, "modules/db") {
		t.Errorf("added unrequired module:\n%s", s)
	}
}

// The module that ships the train (the CLI, which pins generated services
// to it) gets a new version in every train, even without changes of its own.
func TestPlanAlwaysReleasesTheTrainShipper(t *testing.T) {
	r := repo()
	r.Modules = append(r.Modules, monorepo.Module{Dir: "cmd/tegel", Path: p + "/cmd/tegel"})
	plan, err := release.MakePlan(release.Input{
		Repo:        r,
		Current:     map[string]string{"core": "v0.1.0", "modules/db": "v0.1.0", "modules/spa": "v0.2.0", "cmd/tegel": "v0.3.0"},
		Commits:     map[string][]string{"modules/spa": {"fix: cache header"}},
		PrevTrain:   "v0.3.0",
		TrainHolder: "cmd/tegel",
	})
	if err != nil {
		t.Fatal(err)
	}
	if e := entry(t, plan, "cmd/tegel"); e.To != "v0.3.1" || !strings.Contains(e.Reason, "train") {
		t.Errorf("cmd/tegel -> %s (%s)", e.To, e.Reason)
	}
	if plan.BOM[p+"/cmd/tegel"] != "v0.3.1" {
		t.Errorf("bom = %v", plan.BOM)
	}
}

func TestPlanWithOnlyTheTrainHolderIsNothing(t *testing.T) {
	r := repo()
	r.Modules = append(r.Modules, monorepo.Module{Dir: "cmd/tegel", Path: p + "/cmd/tegel"})
	_, err := release.MakePlan(release.Input{
		Repo:        r,
		Current:     map[string]string{"core": "v0.1.0", "modules/db": "v0.1.0", "modules/spa": "v0.2.0", "cmd/tegel": "v0.3.0"},
		PrevTrain:   "v0.3.0",
		TrainHolder: "cmd/tegel",
	})
	if !errors.Is(err, release.ErrNothingToRelease) {
		t.Fatalf("err %v", err)
	}
}
