package tracker_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/iszla/tegel/kits/tracker/internal/tracker"
)

func keysOf(tasks []tracker.Task) []string {
	out := []string{}
	for _, t := range tasks {
		out = append(out, t.Key)
	}
	slices.Sort(out)
	return out
}

func leaf(field string, values ...string) tracker.Filter {
	return tracker.Filter{Field: field, Values: values}
}

func TestListWithFilters(t *testing.T) {
	w := newWorld(t)
	epic := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "epic", Title: "Email service"})                          // BE-1
	w.create("olle", tracker.NewTask{TypeID: "task", Title: "SMTP relay", ParentID: epic.ID, AssigneeID: "anna"})                  // BE-2
	w.create("olle", tracker.NewTask{ProjectID: w.fe.ID, TypeID: "task", Title: "Compose UI", ParentID: epic.ID})                  // FE-1
	w.create("olle", tracker.NewTask{ProjectID: w.sec.ID, TypeID: "task", Title: "Audit mail", ParentID: epic.ID})                 // SEC-1
	bug := w.create("olle", tracker.NewTask{ProjectID: w.fe.ID, TypeID: "bug", Title: "Crash", Description: "On **Safari** 100%"}) // FE-2
	_, err := w.tr.Update(w.as("olle"), bug.ID, tracker.Patch{StatusID: new("done")})
	w.must(err)
	archived := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "Old"}) // BE-3
	w.must(w.tr.Archive(w.as("olle"), archived.ID, true))

	list := func(user string, f tracker.Filter, opts ...func(*tracker.ListOptions)) []string {
		t.Helper()
		o := tracker.ListOptions{Filter: f}
		for _, fn := range opts {
			fn(&o)
		}
		tasks, err := w.tr.List(w.as(user), o)
		w.must(err)
		return keysOf(tasks)
	}
	eq := func(name string, got []string, want ...string) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Errorf("%s: %v want %v", name, got, want)
		}
	}
	eq("everything anna sees", list("anna", tracker.Filter{}), "BE-1", "BE-2", "FE-1", "FE-2")
	eq("owner sees SEC", list("olle", tracker.Filter{}), "BE-1", "BE-2", "FE-1", "FE-2", "SEC-1")
	eq("with archived", list("olle", leaf("project", w.be.ID), func(o *tracker.ListOptions) { o.Archived = true }), "BE-1", "BE-2", "BE-3")
	eq("project", list("anna", leaf("project", w.fe.ID)), "FE-1", "FE-2")
	eq("category", list("anna", leaf("category", "done")), "FE-2")
	eq("assignee", list("anna", leaf("assignee", "anna")), "BE-2")
	eq("unassigned", list("anna", leaf("assignee", "")), "BE-1", "FE-1", "FE-2")
	eq("descendants across projects", list("anna", leaf("descendant_of", "BE-1")), "BE-2", "FE-1")
	eq("type", list("anna", leaf("type", "bug", "epic")), "BE-1", "FE-2")
	eq("text in title, any case", list("anna", leaf("text", "smtp")), "BE-2")
	eq("text in description", list("anna", leaf("text", "safari")), "FE-2")
	eq("LIKE wildcards are literal", list("anna", leaf("text", "100%")), "FE-2")
	eq("hidden tasks don't match", list("anna", leaf("text", "audit")))
	eq("or", list("anna", tracker.Filter{Op: "or", Children: []tracker.Filter{leaf("category", "done"), leaf("assignee", "anna")}}), "BE-2", "FE-2")
	eq("not", list("anna", tracker.Filter{Op: "not", Children: []tracker.Filter{leaf("project", w.be.ID)}}), "FE-1", "FE-2")
	eq("and", list("anna", tracker.Filter{Op: "and", Children: []tracker.Filter{leaf("project", w.fe.ID), leaf("category", "todo")}}), "FE-1")

	for name, f := range map[string]tracker.Filter{
		"unknown field": leaf("nope", "x"),
		"unknown op":    {Op: "xor"},
		"not with two":  {Op: "not", Children: []tracker.Filter{leaf("type", "x"), leaf("type", "y")}},
		"no values":     leaf("type"),
	} {
		if _, err := w.tr.List(w.as("anna"), tracker.ListOptions{Filter: f}); !errors.Is(err, tracker.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Archived tasks are found by asking for them alone, so they can be restored.
func TestListOnlyArchived(t *testing.T) {
	w := newWorld(t)
	w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "New"})
	old := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "Old"})
	w.must(w.tr.Archive(w.as("olle"), old.ID, true))
	for value, want := range map[string]string{"yes": "BE-2", "no": "BE-1"} {
		tasks, err := w.tr.List(w.as("anna"), tracker.ListOptions{Filter: leaf(tracker.FieldArchived, value), Archived: true})
		w.must(err)
		if got := keysOf(tasks); !slices.Equal(got, []string{want}) {
			t.Errorf("archived %s: %v want %s", value, got, want)
		}
	}
}

func TestListIncludesProgress(t *testing.T) {
	w := newWorld(t)
	epic := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "epic", Title: "E"})
	w.create("olle", tracker.NewTask{TypeID: "task", Title: "T", ParentID: epic.ID, Estimate: 2})
	w.create("olle", tracker.NewTask{ProjectID: w.sec.ID, TypeID: "task", Title: "S", ParentID: epic.ID, Estimate: 5})
	tasks, err := w.tr.List(w.as("anna"), tracker.ListOptions{Filter: leaf("type", "epic")})
	w.must(err)
	if len(tasks) != 1 || tasks[0].Progress.Total != 1 || tasks[0].Progress.Hidden != 1 || tasks[0].Progress.Points != 2 {
		t.Fatalf("%+v", tasks)
	}
}

// A filter tree has a budget as a whole, not only per leaf: every parent
// or descendant_of value costs a lookup and every text word a LIKE.
func TestFilterTreeHasABudget(t *testing.T) {
	w := newWorld(t)
	task := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "Login"})
	values := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = task.Key
		}
		return out
	}
	or := func(children ...tracker.Filter) tracker.Filter { return tracker.Filter{Op: "or", Children: children} }
	many := func(n int, f tracker.Filter) []tracker.Filter {
		out := make([]tracker.Filter, n)
		for i := range out {
			out[i] = f
		}
		return out
	}
	for name, f := range map[string]tracker.Filter{
		"values":          or(many(3, leaf(tracker.FieldParent, values(500)...))...),
		"nodes":           or(many(200, leaf(tracker.FieldProject, w.be.ID))...),
		"empty nodes":     or(many(200, tracker.Filter{Op: "and"})...),
		"words":           leaf(tracker.FieldText, strings.Repeat("a ", 21)),
		"words in leaves": or(many(11, leaf(tracker.FieldText, "a b"))...),
	} {
		if _, err := w.tr.List(w.as("anna"), tracker.ListOptions{Filter: f}); !errors.Is(err, tracker.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	ok := or(leaf(tracker.FieldDescendantOf, values(50)...), leaf(tracker.FieldID, values(500)...), leaf(tracker.FieldID, values(450)...), leaf(tracker.FieldText, "login"))
	if _, err := w.tr.List(w.as("anna"), tracker.ListOptions{Filter: ok}); err != nil {
		t.Fatalf("within budget: %v", err)
	}
}
