//go:build integration

package tracker_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/iszla/tegel/kits/tracker/internal/tracker"
	"github.com/iszla/tegel/modules/db/postgres"
	"github.com/iszla/tegel/tegeltest"
	"github.com/iszla/tegel/tegeltest/containers"
)

// TestPostgres runs the task model's main paths on Postgres: parameter
// types, RETURNING, upserts from INSERT … SELECT.
func TestPostgres(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_URL="+containers.Postgres(t), "TEGEL_STORAGE_ROOT="+t.TempDir()))
	w := newWorldOn(t, startWith(t, app, postgres.New(app)))

	epic := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "epic", Title: "Sending"})
	task := w.create("anna", tracker.NewTask{TypeID: "task", Title: "API", ParentID: epic.ID, Estimate: 3})
	w.create("olle", tracker.NewTask{ProjectID: w.sec.ID, TypeID: "task", Title: "Review", ParentID: epic.ID, Estimate: 8})
	other := w.create("olle", tracker.NewTask{ProjectID: w.fe.ID, TypeID: "epic", Title: "Other"})

	_, err := w.tr.Update(w.as("anna"), task.ID, tracker.Patch{StatusID: new("done"), Estimate: new(5.0)})
	w.must(err)
	if p := w.get("anna", epic.Key).Progress; p.Total != 1 || p.Done != 1 || p.DonePoints != 5 || p.Hidden != 1 {
		t.Fatalf("progress %+v", p)
	}
	_, err = w.tr.Update(w.as("olle"), task.ID, tracker.Patch{ParentID: new(other.ID), ProjectID: new(w.fe.ID)})
	w.must(err)
	if p := w.get("olle", other.Key).Progress; p.Total != 1 || p.Points != 5 {
		t.Fatalf("after move %+v", p)
	}
	if got := w.get("anna", "BE-2"); got.Key != "FE-2" {
		t.Fatalf("old key %+v", got)
	}
	h, err := w.tr.History(w.as("anna"), task.ID)
	w.must(err)
	if len(h) != 5 {
		t.Fatalf("history %+v", h)
	}
	list, err := w.tr.List(w.as("anna"), tracker.ListOptions{Filter: tracker.Filter{Op: "and", Children: []tracker.Filter{
		{Field: tracker.FieldDescendantOf, Values: []string{other.Key}},
		{Field: tracker.FieldText, Values: []string{"ap"}},
		{Field: tracker.FieldCategory, Values: []string{"done"}},
	}}})
	if err != nil || len(list) != 1 || list[0].ID != task.ID || list[0].Progress.ByCategory == nil {
		t.Fatalf("list %+v %v", list, err)
	}
	w.must(w.tr.PutStatus(w.as("olle"), tracker.Status{ID: "done", Name: "Shipped", Category: tracker.InProgress}))
	if fixed, err := w.tr.Reconcile(w.in("acme")); err != nil || fixed != 0 {
		t.Fatalf("reconcile after remap %d %v", fixed, err)
	}
	fg, err := w.tr.PutFieldGroup(w.as("olle"), tracker.FieldGroup{Name: "Finance", Restricted: true})
	w.must(err)
	areas, err := w.tr.CreateField(w.as("olle"), tracker.Field{ProjectID: w.be.ID, GroupID: fg.ID, Name: "Areas", Kind: tracker.KindMultiSelect, Options: []string{"api", "db"}})
	w.must(err)
	ft := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "Fielded", Fields: map[string][]string{areas.ID: {"db", "api"}}})
	if got, err := w.tr.List(w.as("olle"), tracker.ListOptions{Filter: leaf("field:"+areas.ID, "api")}); err != nil || len(got) != 1 || got[0].ID != ft.ID || len(got[0].Fields[areas.ID]) != 2 {
		t.Fatalf("field filter %+v %v", got, err)
	}
	if got, err := w.tr.List(w.as("olle"), tracker.ListOptions{Filter: leaf("field:"+areas.ID, "")}); err != nil || slices.ContainsFunc(got, func(x tracker.Task) bool { return x.ID == ft.ID }) {
		t.Fatalf("empty field filter %v", err)
	}
	w.must(w.tr.SetFieldGroupRole(w.as("olle"), fg.ID, "user:anna", "tracker-field-viewer"))
	blocker := w.create("olle", tracker.NewTask{ProjectID: w.fe.ID, TypeID: "task", Title: "Blocker"})
	w.must(w.tr.Link(w.as("olle"), blocker.ID, tracker.LinkBlocks, ft.ID))
	if l, err := w.tr.Links(w.as("olle"), ft.ID); err != nil || len(l.Links) != 1 || l.Links[0].Kind != tracker.LinkBlockedBy {
		t.Fatalf("links %+v %v", l, err)
	}
	if got, _ := w.tr.Task(w.as("olle"), ft.ID); got.Blockers != 1 {
		t.Fatalf("blockers %d", got.Blockers)
	}
	if h, err := w.tr.History(w.as("olle"), ft.ID); err != nil || h[len(h)-1].Field != "link" {
		t.Fatalf("history %v", err)
	}
	boards, err := w.tr.Boards(w.as("olle"))
	if err != nil || len(boards) == 0 {
		t.Fatalf("boards %v %v", boards, err)
	}
	if v, err := w.tr.BoardView(w.as("olle"), boards[0].ID); err != nil || len(v.Columns) < 4 {
		t.Fatalf("view %+v %v", v, err)
	}
	w.must(w.tr.SetProjectEstimates(w.as("olle"), w.fe.ID, tracker.EstimateSizes))
	sized := w.create("olle", tracker.NewTask{ProjectID: w.fe.ID, ParentID: other.ID, TypeID: "task", Title: "Sized", Size: "M"})
	w.must(w.tr.PutSize(w.as("olle"), tracker.Size{ID: "M", Value: 4}))
	if got := w.get("olle", sized.Key); got.Estimate != 4 {
		t.Fatalf("revalued %+v", got)
	}
	if fixed, err := w.tr.Reconcile(w.in("acme")); err != nil || fixed != 0 {
		t.Fatalf("reconcile after revalue %d %v", fixed, err)
	}
	w.must(w.tr.Archive(w.as("olle"), sized.Key, true))
	w.must(w.tr.Archive(w.as("olle"), other.Key, true))
	w.must(w.tr.Archive(w.as("olle"), other.Key, false))
	if !w.get("olle", sized.Key).Archived {
		t.Fatal("restore took back a task archived on its own")
	}
	period, err := w.tr.CreatePeriod(w.as("olle"), tracker.NewPeriod{Name: "Long", Start: "2020-01-01", End: "2099-12-31"})
	w.must(err)
	if n, err := w.tr.RecordPeriodStarts(w.in("acme"), time.Now()); err != nil || n != 0 {
		t.Fatalf("job recorded a period added after its start: %d %v", n, err)
	}
	if p, err := w.tr.TakePeriodStart(w.as("olle"), period.ID); err != nil || p.Started.IsZero() {
		t.Fatalf("take start %+v %v", p, err)
	}
	w.corrupt(t, `UPDATE tracker_rollups SET count = 9`)
	if fixed, err := w.tr.Reconcile(w.in("acme")); err != nil || fixed == 0 {
		t.Fatalf("reconcile %d %v", fixed, err)
	}
	if fixed, err := w.tr.Reconcile(w.in("acme")); err != nil || fixed != 0 {
		t.Fatalf("second reconcile %d %v", fixed, err)
	}
}

// A key whose number doesn't fit a BIGINT is a task that doesn't exist,
// not a query error that breaks every page rendering it.
func TestPostgresKeysBeyondInt64AreNotFound(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_URL="+containers.Postgres(t), "TEGEL_STORAGE_ROOT="+t.TempDir()))
	w := newWorldOn(t, startWith(t, app, postgres.New(app)))
	const huge = "BE-99999999999999999999"
	task := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "Login", Description: "order " + huge})

	if _, err := w.tr.AddComment(w.as("anna"), task.Key, tracker.NewComment{Body: "see ZZ-99999999999999999999 and " + huge}); err != nil {
		t.Fatalf("comment: %v", err)
	}
	if list, err := w.tr.Comments(w.as("bert"), task.Key); err != nil || len(list) != 1 || list[0].HTML == "" {
		t.Fatalf("comments %+v %v", list, err)
	}
	if _, err := w.tr.Task(w.as("bert"), huge); !errors.Is(err, tracker.ErrNotFound) {
		t.Fatalf("lookup: %v", err)
	}
	if got, err := w.tr.List(w.as("bert"), tracker.ListOptions{Filter: leaf(tracker.FieldParent, huge)}); err != nil || len(got) != 0 {
		t.Fatalf("filter %+v %v", got, err)
	}
}

func TestPostgresAutomations(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_URL="+containers.Postgres(t), "TEGEL_STORAGE_ROOT="+t.TempDir()))
	startRuled(t, app, postgres.New(app)).automate()
}
