package tracker_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/iszla/tegel/kits/tracker/internal/tracker"
)

// fieldWorld adds fields to BE: an open select, a multi-select limited to
// bugs, and a cost field in the restricted Finance group.
type fieldWorld struct {
	*world
	finance               tracker.FieldGroup
	priority, areas, cost tracker.Field
}

func newFieldWorld(t *testing.T) *fieldWorld {
	w := &fieldWorld{world: newWorld(t)}
	var err error
	w.finance, err = w.tr.PutFieldGroup(w.as("olle"), tracker.FieldGroup{Name: "Finance", Restricted: true})
	w.must(err)
	w.priority, err = w.tr.CreateField(w.as("olle"), tracker.Field{ProjectID: w.be.ID, Name: "Priority", Kind: tracker.KindSelect, Options: []string{"low", "high"}})
	w.must(err)
	w.areas, err = w.tr.CreateField(w.as("olle"), tracker.Field{ProjectID: w.be.ID, Name: "Areas", Kind: tracker.KindMultiSelect, Options: []string{"api", "db", "ui"}, TypeIDs: []string{"bug"}})
	w.must(err)
	w.cost, err = w.tr.CreateField(w.as("olle"), tracker.Field{ProjectID: w.be.ID, GroupID: w.finance.ID, Name: "Cost", Kind: tracker.KindNumber})
	w.must(err)
	return w
}

func TestFieldDefinitions(t *testing.T) {
	w := newFieldWorld(t)
	if _, err := w.tr.CreateField(w.as("anna"), tracker.Field{ProjectID: w.be.ID, Name: "X", Kind: tracker.KindText}); !errors.Is(err, tracker.ErrForbidden) {
		t.Fatalf("member defines field: %v", err)
	}
	for name, bad := range map[string]tracker.Field{
		"no name":         {ProjectID: w.be.ID, Kind: tracker.KindText},
		"bad kind":        {ProjectID: w.be.ID, Name: "x", Kind: "colour"},
		"select, no opts": {ProjectID: w.be.ID, Name: "x", Kind: tracker.KindSelect},
		"dup option":      {ProjectID: w.be.ID, Name: "x", Kind: tracker.KindSelect, Options: []string{"a", "a"}},
		"unknown type":    {ProjectID: w.be.ID, Name: "x", Kind: tracker.KindText, TypeIDs: []string{"nope"}},
		"unknown group":   {ProjectID: w.be.ID, Name: "x", Kind: tracker.KindText, GroupID: "nope"},
	} {
		if _, err := w.tr.CreateField(w.as("olle"), bad); !errors.Is(err, tracker.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	names := func(user string) []string {
		fs, err := w.tr.Fields(w.as(user), w.be.ID)
		w.must(err)
		var out []string
		for _, f := range fs {
			out = append(out, f.Name)
		}
		return out
	}
	if got := names("olle"); !slices.Equal(got, []string{"Priority", "Areas", "Cost"}) {
		t.Fatalf("owner sees %v", got)
	}
	if got := names("anna"); !slices.Equal(got, []string{"Priority", "Areas"}) {
		t.Fatalf("member sees %v", got)
	}
	w.must(w.tr.SetFieldGroupRole(w.as("olle"), w.finance.ID, "user:anna", "tracker-field-viewer"))
	if got := names("anna"); !slices.Equal(got, []string{"Priority", "Areas", "Cost"}) {
		t.Fatalf("granted member sees %v", got)
	}
	if err := w.tr.SetFieldGroupRole(w.as("olle"), w.finance.ID, "user:anna", "owner"); !errors.Is(err, tracker.ErrInvalid) {
		t.Fatalf("non-tracker role: %v", err)
	}
	if _, err := w.tr.Fields(w.as("anna"), w.sec.ID); !errors.Is(err, tracker.ErrNotFound) {
		t.Fatalf("hidden project's fields: %v", err)
	}
	upd := w.priority
	upd.Options = []string{"low", "medium", "high"}
	w.must(w.tr.UpdateField(w.as("olle"), upd))
	w.must(w.tr.ArchiveField(w.as("olle"), w.areas.ID))
	if got := names("olle"); !slices.Equal(got, []string{"Priority", "Cost"}) {
		t.Fatalf("after archive %v", got)
	}
	if err := w.tr.DeleteFieldGroup(w.as("olle"), w.finance.ID); !errors.Is(err, tracker.ErrConflict) {
		t.Fatalf("delete used group: %v", err)
	}
}

func TestFieldValues(t *testing.T) {
	w := newFieldWorld(t)
	bug := w.create("olle", tracker.NewTask{
		ProjectID: w.be.ID, TypeID: "bug", Title: "Crash",
		Fields: map[string][]string{w.priority.ID: {"high"}, w.cost.ID: {"1200"}},
	})
	task := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "Plain"})

	set := func(user, id string, fields map[string][]string) error {
		_, err := w.tr.Update(w.as(user), id, tracker.Patch{Fields: fields})
		return err
	}
	for name, bad := range map[string]map[string][]string{
		"not an option":    {w.priority.ID: {"urgent"}},
		"two in a select":  {w.priority.ID: {"low", "high"}},
		"not a number":     {w.cost.ID: {"lots"}},
		"type not allowed": {w.areas.ID: {"api"}},
		"unknown field":    {"fld_nope": {"x"}},
	} {
		if err := set("olle", task.ID, bad); !errors.Is(err, tracker.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	w.must(set("olle", bug.ID, map[string][]string{w.areas.ID: {"db", "api", "db"}}))
	got := w.get("olle", bug.Key).Fields
	if !slices.Equal(got[w.areas.ID], []string{"api", "db"}) || got[w.cost.ID][0] != "1200" || got[w.priority.ID][0] != "high" {
		t.Fatalf("owner fields %v", got)
	}

	// Anna can't see Cost: not on the task, not settable, not filterable,
	// not in history.
	seen := w.get("anna", bug.Key).Fields
	if _, ok := seen[w.cost.ID]; ok || seen[w.priority.ID][0] != "high" {
		t.Fatalf("member fields %v", seen)
	}
	if err := set("anna", bug.ID, map[string][]string{w.cost.ID: {"1"}}); !errors.Is(err, tracker.ErrInvalid) {
		t.Fatalf("member sets hidden field: %v", err)
	}
	if _, err := w.tr.List(w.as("anna"), tracker.ListOptions{Filter: leaf("field:"+w.cost.ID, "1200")}); !errors.Is(err, tracker.ErrInvalid) {
		t.Fatalf("member filters on hidden field: %v", err)
	}
	w.must(set("olle", bug.ID, map[string][]string{w.cost.ID: {"900"}, w.priority.ID: {"low"}}))
	history, err := w.tr.History(w.as("anna"), bug.ID)
	w.must(err)
	var fields []string
	for _, c := range history {
		fields = append(fields, c.Field)
	}
	if slices.Contains(fields, "field:"+w.cost.ID) || !slices.Contains(fields, "field:"+w.priority.ID) {
		t.Fatalf("member history %v", fields)
	}

	// Filters: a value, and "" for empty.
	keys := func(f tracker.Filter) []string {
		tasks, err := w.tr.List(w.as("olle"), tracker.ListOptions{Filter: f})
		w.must(err)
		var out []string
		for _, task := range tasks {
			out = append(out, task.Key)
		}
		return out
	}
	if got := keys(leaf("field:"+w.areas.ID, "api")); !slices.Equal(got, []string{bug.Key}) {
		t.Fatalf("areas=api %v", got)
	}
	if got := keys(leaf("field:"+w.priority.ID, "")); !slices.Equal(got, []string{task.Key}) {
		t.Fatalf("priority empty %v", got)
	}

	// Clearing a field, then moving the task: the target project doesn't
	// have BE's fields, so the values go (history keeps them).
	w.must(set("olle", bug.ID, map[string][]string{w.areas.ID: nil}))
	if _, ok := w.get("olle", bug.Key).Fields[w.areas.ID]; ok {
		t.Fatal("cleared field still set")
	}
	_, err = w.tr.Update(w.as("olle"), bug.ID, tracker.Patch{ProjectID: &w.fe.ID})
	w.must(err)
	if f := w.get("olle", bug.ID).Fields; len(f) != 0 {
		t.Fatalf("fields after move %v", f)
	}
}
