package tracker_test

import (
	"errors"
	"testing"

	"github.com/iszla/tegel/kits/tracker/internal/tracker"
)

func TestPutStatus(t *testing.T) {
	w := newWorld(t)
	review := tracker.Status{ID: "review", Name: "In review", Category: tracker.InProgress}
	if err := w.tr.PutStatus(w.as("anna"), review); !errors.Is(err, tracker.ErrForbidden) {
		t.Fatalf("member: %v", err)
	}
	for name, s := range map[string]tracker.Status{
		"bad category": {ID: "x", Name: "X", Category: "nope"},
		"bad id":       {ID: "No Spaces", Name: "X", Category: tracker.ToDo},
		"no name":      {ID: "x", Category: tracker.ToDo},
	} {
		if err := w.tr.PutStatus(w.as("olle"), s); !errors.Is(err, tracker.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	w.must(w.tr.PutStatus(w.as("olle"), review))
	statuses, err := w.tr.Statuses(w.as("anna"))
	w.must(err)
	// With the others in progress: after "In progress", before "Blocked".
	if len(statuses) != 5 || statuses[1].ID != "in-progress" || statuses[2] != review || statuses[4].Category != tracker.Done {
		t.Fatalf("statuses %+v", statuses)
	}
	review.Name = "Review"
	w.must(w.tr.PutStatus(w.as("olle"), review))
	statuses, _ = w.tr.Statuses(w.as("anna"))
	if statuses[2].Name != "Review" {
		t.Fatalf("renamed %+v", statuses)
	}
}

func TestRemapCategoryRecomputes(t *testing.T) {
	w := newWorld(t)
	review := tracker.Status{ID: "review", Name: "Review", Category: tracker.InProgress}
	w.must(w.tr.PutStatus(w.as("olle"), review))
	epic := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "epic", Title: "E"})
	task := w.create("olle", tracker.NewTask{TypeID: "task", Title: "T", ParentID: epic.ID, Estimate: 2})
	_, err := w.tr.Update(w.as("olle"), task.ID, tracker.Patch{StatusID: new("review")})
	w.must(err)
	historyBefore, _ := w.tr.History(w.as("olle"), task.ID)

	review.Category = tracker.Done
	w.must(w.tr.PutStatus(w.as("olle"), review))
	if got := w.get("olle", task.Key); got.Category != tracker.Done {
		t.Fatalf("task category %s", got.Category)
	}
	if p := w.get("olle", epic.Key).Progress; p.Done != 1 || p.DonePoints != 2 || p.ByCategory[tracker.InProgress] != 0 {
		t.Fatalf("epic progress %+v", p)
	}
	if h, _ := w.tr.History(w.as("olle"), task.ID); len(h) != len(historyBefore) {
		t.Fatalf("remap wrote history: %+v", h)
	}
	iv, err := w.tr.Intervals(w.as("olle"), task.ID)
	w.must(err)
	last := iv[len(iv)-1]
	if last.Category != tracker.Done || !last.To.IsZero() || iv[len(iv)-2].Category != tracker.InProgress || iv[len(iv)-2].To.IsZero() {
		t.Fatalf("intervals %+v", iv)
	}
	if fixed, err := w.tr.Reconcile(w.in("acme")); err != nil || fixed != 0 {
		t.Fatalf("reconcile %d %v", fixed, err)
	}
}

func TestDeleteStatus(t *testing.T) {
	w := newWorld(t)
	w.must(w.tr.PutStatus(w.as("olle"), tracker.Status{ID: "review", Name: "Review", Category: tracker.InProgress}))
	task := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "T", StatusID: "review"})
	if err := w.tr.DeleteStatus(w.as("olle"), "review"); !errors.Is(err, tracker.ErrConflict) {
		t.Fatalf("in use: %v", err)
	}
	_, err := w.tr.Update(w.as("olle"), task.ID, tracker.Patch{StatusID: new("todo")})
	w.must(err)
	w.must(w.tr.DeleteStatus(w.as("olle"), "review"))
	if err := w.tr.DeleteStatus(w.as("olle"), "review"); !errors.Is(err, tracker.ErrNotFound) {
		t.Fatalf("again: %v", err)
	}
	w.must(w.tr.DeleteStatus(w.as("olle"), "blocked"))
	_, err = w.tr.Update(w.as("olle"), task.ID, tracker.Patch{StatusID: new("done")})
	w.must(err)
	if err := w.tr.DeleteStatus(w.as("olle"), "todo"); !errors.Is(err, tracker.ErrConflict) {
		t.Fatalf("last to-do status: %v", err)
	}
}
