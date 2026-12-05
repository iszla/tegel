package tracker_test

import (
	"errors"
	"testing"

	"github.com/iszla/tegel/kits/tracker/internal/tracker"
)

func TestLinks(t *testing.T) {
	w := newWorld(t)
	a := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "Schema"})
	b := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "API"})
	c := w.create("olle", tracker.NewTask{ProjectID: w.fe.ID, TypeID: "task", Title: "UI"})
	s := w.create("olle", tracker.NewTask{ProjectID: w.sec.ID, TypeID: "task", Title: "Audit"})

	w.must(w.tr.Link(w.as("anna"), a.ID, tracker.LinkBlocks, b.Key))
	w.must(w.tr.Link(w.as("anna"), b.ID, tracker.LinkRelates, c.Key))
	w.must(w.tr.Link(w.as("olle"), s.ID, tracker.LinkBlocks, b.ID)) // from a project anna can't see
	if err := w.tr.Link(w.as("anna"), a.ID, tracker.LinkBlocks, b.ID); !errors.Is(err, tracker.ErrConflict) {
		t.Fatalf("twice: %v", err)
	}
	if err := w.tr.Link(w.as("anna"), a.ID, tracker.LinkBlocks, a.ID); !errors.Is(err, tracker.ErrInvalid) {
		t.Fatalf("self: %v", err)
	}
	if err := w.tr.Link(w.as("anna"), a.ID, "follows", b.ID); !errors.Is(err, tracker.ErrInvalid) {
		t.Fatalf("kind: %v", err)
	}
	if err := w.tr.Link(w.as("anna"), a.ID, tracker.LinkBlocks, s.ID); !errors.Is(err, tracker.ErrNotFound) {
		t.Fatalf("to a hidden task: %v", err)
	}

	links, err := w.tr.Links(w.as("anna"), b.ID)
	w.must(err)
	if len(links.Links) != 2 || links.Hidden != 1 {
		t.Fatalf("anna sees %+v", links)
	}
	got := map[string]string{}
	for _, l := range links.Links {
		got[l.Kind] = l.TaskID
	}
	if got[tracker.LinkBlockedBy] != a.ID || got[tracker.LinkRelates] != c.ID {
		t.Fatalf("links of b %+v", got)
	}
	if l, _ := w.tr.Links(w.as("anna"), c.ID); len(l.Links) != 1 || l.Links[0].Kind != tracker.LinkRelates {
		t.Fatalf("relates goes both ways: %+v", l)
	}

	// Blockers that aren't done, counted whether the caller sees them or not.
	if n := w.get("anna", b.Key).Blockers; n != 2 {
		t.Fatalf("blockers %d", n)
	}
	_, err = w.tr.Update(w.as("olle"), a.ID, tracker.Patch{StatusID: new("done")})
	w.must(err)
	if n := w.get("anna", b.Key).Blockers; n != 1 {
		t.Fatalf("blockers after done %d", n)
	}
	list, err := w.tr.List(w.as("anna"), tracker.ListOptions{Filter: leaf(tracker.FieldID, b.ID)})
	w.must(err)
	if list[0].Blockers != 1 {
		t.Fatalf("list blockers %d", list[0].Blockers)
	}

	if err := w.tr.Unlink(w.as("anna"), b.ID, tracker.LinkBlockedBy, s.ID); !errors.Is(err, tracker.ErrNotFound) {
		t.Fatalf("unlink hidden: %v", err)
	}
	w.must(w.tr.Unlink(w.as("anna"), b.ID, tracker.LinkBlockedBy, a.ID))
	if l, _ := w.tr.Links(w.as("anna"), b.ID); len(l.Links) != 1 {
		t.Fatalf("after unlink %+v", l)
	}
	var fields []string
	history, _ := w.tr.History(w.as("anna"), a.ID)
	for _, h := range history {
		fields = append(fields, h.Field+" "+h.New+h.Old)
	}
	if len(fields) < 3 || fields[1] != "link blocks:"+b.ID {
		t.Fatalf("history %v", fields)
	}
}

func TestBlockersHearOfTheirBlockersStatus(t *testing.T) {
	w := newWorld(t)
	a := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "A"})
	b := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "B"})
	w.must(w.tr.Link(w.as("olle"), a.ID, tracker.LinkBlocks, b.ID))
	before, version := len(w.published(t)), w.get("olle", b.Key).Version
	_, err := w.tr.Update(w.as("olle"), a.ID, tracker.Patch{StatusID: new("done")})
	w.must(err)
	// Its version goes up too, so views that hold it refetch it.
	if v := w.get("olle", b.Key).Version; v <= version {
		t.Fatalf("blocked task's version %d, was %d", v, version)
	}
	found := false
	for _, p := range w.published(t)[before:] {
		found = found || (p.Topic == "task:"+b.ID)
	}
	if !found {
		t.Fatal("the blocked task wasn't told")
	}
}
