package tracker_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/iszla/tegel/kits/tracker/internal/tracker"
	"github.com/iszla/tegel/modules/inbox"
)

// inboxOf lists a user's inbox entries as "kind ref".
func (e *env) inboxOf(user string) []string {
	e.t.Helper()
	page, err := e.ib.List(e.as(user), inbox.ListOptions{})
	e.must(err)
	var out []string
	for _, en := range page.Entries {
		out = append(out, en.Kind+" "+en.Item.Title)
	}
	return out
}

func TestComments(t *testing.T) {
	w := newWorld(t)
	task := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "Login"})

	c1, err := w.tr.AddComment(w.as("anna"), task.Key, tracker.NewComment{Body: "Looks **good**"})
	w.must(err)
	reply, err := w.tr.AddComment(w.as("bert"), task.ID, tracker.NewComment{ParentID: c1.ID, Body: "Agreed"})
	w.must(err)
	if _, err := w.tr.AddComment(w.as("olle"), task.ID, tracker.NewComment{ParentID: reply.ID, Body: "Too deep"}); !errors.Is(err, tracker.ErrInvalid) {
		t.Fatalf("reply to a reply: %v", err)
	}
	if _, err := w.tr.AddComment(w.as("olle"), task.ID, tracker.NewComment{Body: "  "}); !errors.Is(err, tracker.ErrInvalid) {
		t.Fatalf("empty: %v", err)
	}
	if _, err := w.tr.EditComment(w.as("bert"), c1.ID, "Mine now"); !errors.Is(err, tracker.ErrForbidden) {
		t.Fatalf("edit someone else's: %v", err)
	}
	edited, err := w.tr.EditComment(w.as("anna"), c1.ID, "Looks great")
	w.must(err)
	if edited.Body != "Looks great" || edited.Edited.IsZero() {
		t.Fatalf("edited %+v", edited)
	}
	w.must(w.tr.DeleteComment(w.as("anna"), c1.ID))

	list, err := w.tr.Comments(w.as("bert"), task.Key)
	w.must(err)
	if len(list) != 2 || !list[0].Deleted || list[0].Body != "" || list[1].ParentID != c1.ID || list[1].Author != "bert" {
		t.Fatalf("comments %+v", list)
	}
	if list[1].HTML == "" {
		t.Fatal("no rendered html")
	}

	secret := w.create("olle", tracker.NewTask{ProjectID: w.sec.ID, TypeID: "task", Title: "Audit"})
	if _, err := w.tr.Comments(w.as("anna"), secret.ID); !errors.Is(err, tracker.ErrNotFound) {
		t.Fatalf("hidden task: %v", err)
	}
	if _, err := w.tr.AddComment(w.as("anna"), secret.ID, tracker.NewComment{Body: "hi"}); !errors.Is(err, tracker.ErrNotFound) {
		t.Fatalf("comment on a hidden task: %v", err)
	}
}

func TestWatchersAndNotifications(t *testing.T) {
	w := newWorld(t)
	task := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "Login", Description: "For @[Anna](user:anna)"})
	if got := w.inboxOf("anna"); !slices.Equal(got, []string{"tracker.mention BE-1 Login"}) {
		t.Fatalf("anna after mention %v", got)
	}

	// Reporters watch what they create; assignees watch what they get.
	_, err := w.tr.Update(w.as("olle"), task.ID, tracker.Patch{AssigneeID: new("bert")})
	w.must(err)
	watchers, err := w.tr.Watchers(w.as("anna"), task.ID)
	w.must(err)
	if !slices.Equal(watchers, []string{"bert", "olle"}) {
		t.Fatalf("watchers %v", watchers)
	}
	if got := w.inboxOf("bert"); !slices.Equal(got, []string{"tracker.assigned BE-1 Login"}) {
		t.Fatalf("bert after assignment %v", got)
	}

	// Commenting watches the task and tells the other watchers.
	_, err = w.tr.AddComment(w.as("anna"), task.ID, tracker.NewComment{Body: "On it"})
	w.must(err)
	if got := w.inboxOf("olle"); !slices.Equal(got, []string{"tracker.comment BE-1 Login"}) {
		t.Fatalf("olle after comment %v", got)
	}
	if got := w.inboxOf("anna"); len(got) != 1 {
		t.Fatalf("anna isn't told about her own comment %v", got)
	}
	w.must(w.tr.Unwatch(w.as("olle"), task.ID))
	w.must(w.tr.Watch(w.as("anna"), task.ID))
	if watchers, _ := w.tr.Watchers(w.as("anna"), task.ID); !slices.Equal(watchers, []string{"anna", "bert"}) {
		t.Fatalf("watchers %v", watchers)
	}
	if on, _ := w.tr.Watching(w.as("olle"), task.ID); on {
		t.Fatal("olle still watching")
	}

	// A mention in a project the recipient can't see is dropped.
	secret := w.create("olle", tracker.NewTask{ProjectID: w.sec.ID, TypeID: "task", Title: "Audit"})
	_, err = w.tr.AddComment(w.as("olle"), secret.ID, tracker.NewComment{Body: "cc @[Bert](user:bert)"})
	w.must(err)
	if got := w.inboxOf("bert"); len(got) != 1 {
		t.Fatalf("bert got a hidden mention %v", got)
	}
	if err := w.tr.Watch(w.as("anna"), secret.ID); !errors.Is(err, tracker.ErrNotFound) {
		t.Fatalf("watch a hidden task: %v", err)
	}
}

func TestLabels(t *testing.T) {
	w := newWorld(t)
	a := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "A"})
	b := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "B"})
	s := w.create("olle", tracker.NewTask{ProjectID: w.sec.ID, TypeID: "task", Title: "S"})
	w.must(w.tr.SetLabels(w.as("anna"), a.ID, []string{"backend", " Urgent ", "backend"}))
	w.must(w.tr.SetLabels(w.as("anna"), b.ID, []string{"backend"}))
	w.must(w.tr.SetLabels(w.as("olle"), s.ID, []string{"secret-thing"}))
	if got := w.get("anna", a.Key).Labels; !slices.Equal(got, []string{"backend", "urgent"}) {
		t.Fatalf("labels %v", got)
	}
	if err := w.tr.SetLabels(w.as("anna"), a.ID, []string{"has space"}); !errors.Is(err, tracker.ErrInvalid) {
		t.Fatalf("label with a space: %v", err)
	}
	list, err := w.tr.List(w.as("anna"), tracker.ListOptions{Filter: leaf(tracker.FieldLabel, "urgent")})
	w.must(err)
	if len(list) != 1 || list[0].ID != a.ID {
		t.Fatalf("filter %+v", list)
	}
	labels, err := w.tr.Labels(w.as("anna"))
	w.must(err)
	if !slices.Equal(labels, []tracker.LabelCount{{Label: "backend", Count: 2}, {Label: "urgent", Count: 1}}) {
		t.Fatalf("anna's labels %+v", labels)
	}
	w.must(w.tr.SetLabels(w.as("anna"), a.ID, nil))
	if got := w.get("anna", a.Key).Labels; len(got) != 0 {
		t.Fatalf("cleared %v", got)
	}
}
