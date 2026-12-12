package tracker_test

import (
	"net/http"
	"path/filepath"
	"slices"
	"testing"

	"github.com/iszla/tegel/kits/tracker/internal/tracker"
	"github.com/iszla/tegel/kits/tracker/internal/workspace"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/tegeltest"
)

// find searches the workspace as user and lists the hits as "kind: title
// (detail) path".
func (w *world) find(user, q string) []string {
	w.t.Helper()
	groups, err := w.ws.Find(w.as(user), q)
	w.must(err)
	out := []string{}
	for _, g := range groups {
		for _, h := range g.Hits {
			out = append(out, g.Kind+": "+h.Title+" ("+h.Detail+") "+h.Path)
		}
	}
	return out
}

func TestSearchFindsTasksProjectsAndViews(t *testing.T) {
	w := newWorld(t)
	w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "Login page"})
	w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "See BE-1 first"})
	w.create("olle", tracker.NewTask{ProjectID: w.sec.ID, TypeID: "task", Title: "Login audit"})
	_, err := w.tr.SaveView(w.as("olle"), tracker.SavedView{Name: "Late logins", Scope: tracker.ViewTenant, Query: "category=todo"})
	w.must(err)
	for _, c := range []struct {
		user, q string
		want    []string
	}{
		{"anna", "login", []string{"task: Login page (BE-1) tracker/tasks/BE-1", "tracker.view: Late logins () tracker/tasks?category=todo"}},
		{"olle", "login audit", []string{"task: Login audit (SEC-1) tracker/tasks/SEC-1"}},
		// The task with the key first, then those that mention it.
		{"anna", "be-1", []string{"task: Login page (BE-1) tracker/tasks/BE-1", "task: See BE-1 first (BE-2) tracker/tasks/BE-2"}},
		{"anna", "sec-1", []string{}},
		{"anna", "backend", []string{"tracker.project: Backend (BE) tracker/tasks?project=" + w.be.ID}},
		{"anna", "sec", []string{}},
	} {
		if got := w.find(c.user, c.q); !slices.Equal(got, c.want) {
			t.Errorf("%s finds %q for %q", c.user, got, c.q)
		}
	}
}

// Types, statuses and the first board are named in the company's language.
func TestFirstDataIsInTheCompanysLanguage(t *testing.T) {
	e := start(t)
	e.must(e.ws.SetCompany(e.as("olle"), "Acme", "sv"))
	types, err := e.tr.Types(e.as("anna"))
	e.must(err)
	statuses, err := e.tr.Statuses(e.as("anna"))
	e.must(err)
	if types[2].ID != "task" || types[2].Name != "Uppgift" || statuses[0].ID != "todo" || statuses[0].Name != "Att göra" {
		t.Fatalf("%+v %+v", types, statuses)
	}
}

// Staff may start projects; somebody with no role in the company may not.
func TestStaffStartProjects(t *testing.T) {
	e := start(t)
	e.must(e.ws.Enter(e.as("olle")))
	e.must(e.ws.SetMember(e.as("olle"), "anna", workspace.Staff))
	_, err := e.tr.CreateProject(e.as("anna"), tracker.NewProject{Key: "OPS", Name: "Operations"})
	e.must(err)
	if _, err := e.tr.CreateProject(e.as("bert"), tracker.NewProject{Key: "X1", Name: "x"}); err == nil {
		t.Fatal("bert started a project")
	}
}

func TestOldLinksLeadIntoTheWorkspace(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_PATH="+filepath.Join(t.TempDir(), "tracker.db"), "TEGEL_STORAGE_ROOT="+t.TempDir(), "TEGEL_TENANT_MODE=path", "TEGEL_TENANT_TENANTS=acme"))
	e := startWith(t, app, sqlite.New(app))
	e.srv.Client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	for from, to := range map[string]string{
		"/tracker":                           "/app",
		"/tracker/":                          "/app",
		"/tracker?mine=1&category=todo":      "/app/tracker/tasks?mine=1&category=todo",
		"/tracker/tasks/BE-12":               "/app/tracker/tasks/BE-12",
		"/tracker/planning/per_1?task=BE-12": "/app/tracker/planning/per_1?task=BE-12",
		"/tracker/projects/BE/settings":      "/app/tracker/projects/BE/settings",
		"/tracker/inbox":                     "/app",
		"/tracker/me/appearance":             "/app/settings",
		"/tracker/admin":                     "/app/settings",
		"/tracker/admin/apps":                "/app/settings/apps",
	} {
		res := e.srv.Get("/acme" + from)
		if got := res.Header.Get("Location"); res.Status != http.StatusFound || got != "/acme"+to {
			t.Errorf("%s leads to %d %s", from, res.Status, got)
		}
	}
}
