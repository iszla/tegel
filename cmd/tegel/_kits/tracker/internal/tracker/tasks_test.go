package tracker_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/iszla/tegel/kits/tracker/internal/tracker"
	"github.com/iszla/tegel/modules/markdown"
)

// world: olle owns acme; projects BE and FE (public) and SEC (private).
type world struct {
	*env
	be, fe, sec tracker.Project
}

func newWorld(t testing.TB) *world {
	return newWorldOn(t, start(t))
}

func newWorldOn(t testing.TB, e *env) *world {
	t.Helper()
	w := &world{env: e}
	var err error
	w.be, err = e.tr.CreateProject(e.as("olle"), tracker.NewProject{Key: "BE", Name: "Backend"})
	e.must(err)
	w.fe, err = e.tr.CreateProject(e.as("olle"), tracker.NewProject{Key: "FE", Name: "Frontend"})
	e.must(err)
	w.sec, err = e.tr.CreateProject(e.as("olle"), tracker.NewProject{Key: "SEC", Name: "Security", Private: true})
	e.must(err)
	return w
}

func (w *world) create(user string, nt tracker.NewTask) tracker.Task {
	w.t.Helper()
	task, err := w.tr.CreateTask(w.as(user), nt)
	w.must(err)
	return task
}

func (w *world) get(user, key string) tracker.Task {
	w.t.Helper()
	task, err := w.tr.Task(w.as(user), key)
	w.must(err)
	return task
}

func TestCreateTasksWithKeys(t *testing.T) {
	w := newWorld(t)
	a := w.create("anna", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "Login page", Description: "Uses **OIDC**, see @[Bert](user:bert)"})
	b := w.create("anna", tracker.NewTask{ProjectID: w.be.ID, TypeID: "bug", Title: "Crash"})
	c := w.create("anna", tracker.NewTask{ProjectID: w.fe.ID, TypeID: "task", Title: "Button"})
	if a.Key != "BE-1" || b.Key != "BE-2" || c.Key != "FE-1" {
		t.Fatalf("keys %s %s %s", a.Key, b.Key, c.Key)
	}
	if a.StatusID != "todo" || a.Category != tracker.ToDo || a.ReporterID != "anna" || a.Version != 1 {
		t.Fatalf("defaults %+v", a)
	}
	got := w.get("bert", "be-1")
	if got.ID != a.ID || got.Description != "Uses **OIDC**, see @[Bert](user:bert)" || got.Title != "Login page" {
		t.Fatalf("%+v", got)
	}
	if _, err := w.tr.CreateTask(w.as("anna"), tracker.NewTask{ProjectID: w.be.ID, TypeID: "nope", Title: "x"}); !errors.Is(err, tracker.ErrInvalid) {
		t.Fatalf("unknown type: %v", err)
	}
	if _, err := w.tr.CreateTask(w.as("anna"), tracker.NewTask{ProjectID: w.be.ID, TypeID: "task"}); !errors.Is(err, tracker.ErrInvalid) {
		t.Fatalf("empty title: %v", err)
	}
	if _, err := w.tr.CreateTask(w.as("anna"), tracker.NewTask{ProjectID: w.sec.ID, TypeID: "task", Title: "x"}); !errors.Is(err, tracker.ErrNotFound) {
		t.Fatalf("hidden project: %v", err)
	}
}

// The API caps descriptions in characters, markdown renders up to a byte
// limit: a description that couldn't be rendered is refused on write.
func TestDescriptionsMustBeRenderable(t *testing.T) {
	w := newWorld(t)
	long := strings.Repeat("€", markdown.DefaultMaxLength/3+1) // under 100,000 characters
	if _, err := w.tr.CreateTask(w.as("anna"), tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "x", Description: long}); !errors.Is(err, tracker.ErrInvalid) {
		t.Fatalf("create: %v", err)
	}
	task := w.create("anna", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "x"})
	if _, err := w.tr.Update(w.as("anna"), task.Key, tracker.Patch{Description: &long}); !errors.Is(err, tracker.ErrInvalid) {
		t.Fatalf("update: %v", err)
	}
}

func TestLevelsAndCrossProjectChildren(t *testing.T) {
	w := newWorld(t)
	ini := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "initiative", Title: "Email service"})
	epic := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "epic", Title: "Sending", ParentID: ini.ID})
	sub := w.create("anna", tracker.NewTask{ProjectID: w.be.ID, TypeID: "subtask", Title: "Wire it", ParentID: epic.ID})
	if _, err := w.tr.CreateTask(w.as("olle"), tracker.NewTask{TypeID: "epic", Title: "x", ParentID: sub.ID}); !errors.Is(err, tracker.ErrInvalid) {
		t.Fatalf("epic under sub-task: %v", err)
	}
	same := w.create("olle", tracker.NewTask{TypeID: "epic", Title: "Nested epic", ParentID: epic.ID})
	if same.ProjectID != w.be.ID {
		t.Fatalf("child defaults to parent's project: %+v", same)
	}
	ux := w.create("olle", tracker.NewTask{ProjectID: w.fe.ID, TypeID: "task", Title: "UX", ParentID: epic.ID})
	if ux.ProjectID != w.fe.ID || ux.ParentID != epic.ID || ux.Key != "FE-1" {
		t.Fatalf("cross-project child %+v", ux)
	}
}

func TestProgressRollsUpAcrossProjects(t *testing.T) {
	w := newWorld(t)
	epic := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "epic", Title: "Sending"})
	t1 := w.create("olle", tracker.NewTask{TypeID: "task", Title: "API", ParentID: epic.ID, Estimate: 3})
	w.create("olle", tracker.NewTask{TypeID: "subtask", Title: "Tests", ParentID: t1.ID, Estimate: 1})
	w.create("olle", tracker.NewTask{ProjectID: w.fe.ID, TypeID: "task", Title: "UI", ParentID: epic.ID, Estimate: 5})
	w.create("olle", tracker.NewTask{ProjectID: w.sec.ID, TypeID: "task", Title: "Review", ParentID: epic.ID, Estimate: 8})

	p := w.get("olle", epic.Key).Progress
	if p.Total != 4 || p.Done != 0 || p.Points != 17 || p.Hidden != 0 {
		t.Fatalf("owner progress %+v", p)
	}
	_, err := w.tr.Update(w.as("olle"), t1.ID, tracker.Patch{StatusID: new("done")})
	w.must(err)
	p = w.get("olle", epic.Key).Progress
	if p.Done != 1 || p.DonePoints != 3 || p.ByCategory[tracker.ToDo] != 3 {
		t.Fatalf("after done %+v", p)
	}
	// anna can't see SEC: its task counts as hidden, without points.
	p = w.get("anna", epic.Key).Progress
	if p.Total != 3 || p.Hidden != 1 || p.Points != 9 {
		t.Fatalf("anna's progress %+v", p)
	}
}

func TestReparentMovesTheSubtree(t *testing.T) {
	w := newWorld(t)
	a := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "epic", Title: "A"})
	b := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "epic", Title: "B"})
	x := w.create("olle", tracker.NewTask{TypeID: "task", Title: "X", ParentID: a.ID, Estimate: 2})
	w.create("olle", tracker.NewTask{TypeID: "subtask", Title: "Y", ParentID: x.ID, Estimate: 1})

	_, err := w.tr.Update(w.as("olle"), x.ID, tracker.Patch{ParentID: new(b.ID)})
	w.must(err)
	if p := w.get("olle", a.Key).Progress; p.Total != 0 || p.Points != 0 {
		t.Fatalf("old parent %+v", p)
	}
	if p := w.get("olle", b.Key).Progress; p.Total != 2 || p.Points != 3 {
		t.Fatalf("new parent %+v", p)
	}
	if _, err := w.tr.Update(w.as("olle"), b.ID, tracker.Patch{ParentID: new(x.ID)}); !errors.Is(err, tracker.ErrInvalid) {
		t.Fatalf("cycle: %v", err)
	}
	_, err = w.tr.Update(w.as("olle"), x.ID, tracker.Patch{ParentID: new("")})
	w.must(err)
	if got := w.get("olle", x.Key); got.ParentID != "" {
		t.Fatalf("to root %+v", got)
	}
	if p := w.get("olle", b.Key).Progress; p.Total != 0 {
		t.Fatalf("after moving to root %+v", p)
	}
}

func TestTypeChangesKeepLevels(t *testing.T) {
	w := newWorld(t)
	epic := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "epic", Title: "E"})
	task := w.create("olle", tracker.NewTask{TypeID: "task", Title: "T", ParentID: epic.ID})
	if _, err := w.tr.Update(w.as("olle"), task.ID, tracker.Patch{TypeID: new("initiative")}); !errors.Is(err, tracker.ErrInvalid) {
		t.Fatalf("child above parent: %v", err)
	}
	if _, err := w.tr.Update(w.as("olle"), epic.ID, tracker.Patch{TypeID: new("subtask")}); !errors.Is(err, tracker.ErrInvalid) {
		t.Fatalf("parent below child: %v", err)
	}
	_, err := w.tr.Update(w.as("olle"), task.ID, tracker.Patch{TypeID: new("bug")})
	w.must(err)
}

func TestMoveToAnotherProject(t *testing.T) {
	w := newWorld(t)
	parent := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "P"})
	child := w.create("olle", tracker.NewTask{TypeID: "subtask", Title: "C", ParentID: parent.ID})
	moved, err := w.tr.Update(w.as("olle"), parent.ID, tracker.Patch{ProjectID: new(w.fe.ID)})
	w.must(err)
	if moved.Key != "FE-1" || moved.ProjectID != w.fe.ID {
		t.Fatalf("%+v", moved)
	}
	if got := w.get("olle", "BE-1"); got.ID != parent.ID || got.Key != "FE-1" {
		t.Fatalf("old key resolves to %+v", got)
	}
	if got := w.get("olle", child.Key); got.ProjectID != w.be.ID {
		t.Fatalf("children keep their project: %+v", got)
	}
	// Moving back gets a new number.
	back, err := w.tr.Update(w.as("olle"), parent.ID, tracker.Patch{ProjectID: new(w.be.ID)})
	w.must(err)
	if back.Key != "BE-3" {
		t.Fatalf("moved back: %s", back.Key)
	}
	if got := w.get("olle", "FE-1"); got.ID != parent.ID {
		t.Fatalf("FE-1 resolves to %+v", got)
	}
	// Moving needs edit rights on both projects.
	if _, err := w.tr.Update(w.as("anna"), parent.ID, tracker.Patch{ProjectID: new(w.sec.ID)}); !errors.Is(err, tracker.ErrNotFound) {
		t.Fatalf("into a hidden project: %v", err)
	}
}

func TestHistoryAndIntervals(t *testing.T) {
	w := newWorld(t)
	task := w.create("anna", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "T"})
	_, err := w.tr.Update(w.as("bert"), task.ID, tracker.Patch{StatusID: new("in-progress"), Title: new("T2")})
	w.must(err)
	_, err = w.tr.Update(w.as("bert"), task.ID, tracker.Patch{StatusID: new("done")})
	w.must(err)
	h, err := w.tr.History(w.as("anna"), task.ID)
	w.must(err)
	var fields []string
	for _, c := range h {
		fields = append(fields, c.Field+":"+c.Old+">"+c.New+"@"+string(c.Category))
	}
	want := []string{"created:>@todo", "status:todo>in-progress@in_progress", "title:T>T2@in_progress", "status:in-progress>done@done"}
	if len(fields) != len(want) {
		t.Fatalf("history %v", fields)
	}
	for i := range want {
		if fields[i] != want[i] {
			t.Fatalf("history %v want %v", fields, want)
		}
	}
	if h[1].Actor != "bert" || h[1].Seq <= h[0].Seq {
		t.Fatalf("%+v", h[1])
	}
	iv, err := w.tr.Intervals(w.as("anna"), task.ID)
	w.must(err)
	if len(iv) != 3 || iv[0].Category != tracker.ToDo || iv[0].To.IsZero() || iv[2].Category != tracker.Done || !iv[2].To.IsZero() {
		t.Fatalf("intervals %+v", iv)
	}
}

func TestHiddenParentsIdIsNeverShown(t *testing.T) {
	w := newWorld(t)
	secret := w.create("olle", tracker.NewTask{ProjectID: w.sec.ID, TypeID: "epic", Title: "Secret epic"})
	open := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "epic", Title: "Open epic"})
	child := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "Child", ParentID: secret.ID})
	hidden := func(what string, task tracker.Task) {
		t.Helper()
		if task.ParentID != "" || !task.ParentHidden {
			t.Errorf("%s: parent %q hidden %v", what, task.ParentID, task.ParentHidden)
		}
	}

	if got := w.get("olle", child.Key); got.ParentID != secret.ID || got.ParentHidden {
		t.Fatalf("olle sees parent %q hidden %v", got.ParentID, got.ParentHidden)
	}
	hidden("Task", w.get("anna", child.Key))
	list, err := w.tr.List(w.as("anna"), tracker.ListOptions{Filter: leaf(tracker.FieldID, child.ID)})
	w.must(err)
	if len(list) != 1 {
		t.Fatalf("list %+v", list)
	}
	hidden("List", list[0])
	updated, err := w.tr.Update(w.as("anna"), child.Key, tracker.Patch{Title: new("Child, renamed")})
	w.must(err)
	hidden("Update", updated)
	unchanged, err := w.tr.Update(w.as("anna"), child.Key, tracker.Patch{Title: new("Child, renamed")})
	w.must(err)
	hidden("Update without changes", unchanged)

	_, err = w.tr.Update(w.as("olle"), child.Key, tracker.Patch{ParentID: new(open.ID)})
	w.must(err)
	hist, err := w.tr.History(w.as("anna"), child.Key)
	w.must(err)
	for _, h := range hist {
		if h.Old == secret.ID || h.New == secret.ID {
			t.Fatalf("history shows the hidden parent: %+v", h)
		}
	}
	if hist, _ := w.tr.History(w.as("olle"), child.Key); hist[len(hist)-1].Old != secret.ID {
		t.Fatalf("olle's history %+v", hist[len(hist)-1])
	}
}

func TestUpdateNeedsEditRights(t *testing.T) {
	w := newWorld(t)
	task := w.create("olle", tracker.NewTask{ProjectID: w.sec.ID, TypeID: "task", Title: "Secret"})
	if _, err := w.tr.Update(w.as("anna"), task.ID, tracker.Patch{Title: new("x")}); !errors.Is(err, tracker.ErrNotFound) {
		t.Fatalf("hidden: %v", err)
	}
	w.must(w.az.Grant(w.in("acme"), "user:anna", "tracker-viewer", "project:"+w.sec.ID))
	if _, err := w.tr.Update(w.as("anna"), task.ID, tracker.Patch{Title: new("x")}); !errors.Is(err, tracker.ErrForbidden) {
		t.Fatalf("viewer: %v", err)
	}
}

func TestCreateWithParentKey(t *testing.T) {
	w := newWorld(t)
	epic := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "epic", Title: "E"})
	child := w.create("olle", tracker.NewTask{TypeID: "task", Title: "T", ParentID: epic.Key})
	if child.ParentID != epic.ID || w.get("olle", child.Key).ParentID != epic.ID {
		t.Fatalf("parent stored as %q", child.ParentID)
	}
	if p := w.get("olle", epic.Key).Progress; p.Total != 1 {
		t.Fatalf("progress %+v", p)
	}
}
