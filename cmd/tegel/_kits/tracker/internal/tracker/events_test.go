package tracker_test

import (
	"strings"
	"testing"

	"github.com/iszla/tegel/kits/tracker/internal/tracker"
)

func TestWritesPublishLiveEvents(t *testing.T) {
	w := newWorld(t)
	epic := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "epic", Title: "E"})
	before := len(w.published(t))
	task := w.create("olle", tracker.NewTask{TypeID: "task", Title: "T", ParentID: epic.ID})
	got := w.published(t)[before:]
	// The new task, and its parent whose progress changed, each on the
	// tenant-wide topic and on their own.
	want := map[string]string{
		"tasks|" + task.ID: "project:" + w.be.ID, "task:" + task.ID + "|" + task.ID: "project:" + w.be.ID,
		"tasks|" + epic.ID: "project:" + w.be.ID, "task:" + epic.ID + "|" + epic.ID: "project:" + w.be.ID,
	}
	check(t, got, want)

	before = len(w.published(t))
	_, err := w.tr.Update(w.as("olle"), task.ID, tracker.Patch{ProjectID: new(w.sec.ID)})
	w.must(err)
	got = w.published(t)[before:]
	// Moving to another project tells the viewers of both.
	scopes := map[string]bool{}
	for _, p := range got {
		if p.Topic == "tasks" && strings.Contains(p.Payload, task.ID) {
			scopes[p.Scope] = true
		}
	}
	if !scopes["project:"+w.be.ID] || !scopes["project:"+w.sec.ID] {
		t.Fatalf("move scopes %v", scopes)
	}

	before = len(w.published(t))
	w.must(w.tr.Archive(w.as("olle"), epic.ID, true))
	if n := len(w.published(t)) - before; n < 4 {
		t.Fatalf("archive published %d events", n)
	}
}

func check(t *testing.T, got []published, want map[string]string) {
	t.Helper()
	seen := map[string]string{}
	for _, p := range got {
		for id := range want {
			topic, task, _ := strings.Cut(id, "|")
			if p.Topic == topic && strings.Contains(p.Payload, `"id":"`+task+`"`) && strings.Contains(p.Payload, `"type":"task.changed"`) {
				seen[id] = p.Scope
			}
		}
	}
	for id, scope := range want {
		if seen[id] != scope {
			t.Errorf("%s: scope %q want %q (all: %+v)", id, seen[id], scope, got)
		}
	}
}
