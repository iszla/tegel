package tracker_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/iszla/tegel/kits/tracker/internal/tracker"
)

func TestProjectsGetADefaultBoard(t *testing.T) {
	w := newWorld(t)
	boards, err := w.tr.Boards(w.as("anna"))
	w.must(err)
	if len(boards) != 2 { // BE and FE; SEC is hidden
		t.Fatalf("boards %+v", boards)
	}
	b := boards[0]
	if b.ProjectID != w.be.ID || len(b.Columns) != 4 || b.Columns[0].Statuses[0] != "todo" || b.Filter.Field != tracker.FieldProject {
		t.Fatalf("default board %+v", b)
	}
}

func TestBoardRules(t *testing.T) {
	w := newWorld(t)
	nb := tracker.NewBoard{ProjectID: w.be.ID, Name: "Team", Columns: []tracker.Column{{Name: "Open", Statuses: []string{"todo", "in-progress"}}, {Name: "Done", Statuses: []string{"done"}}}}
	if _, err := w.tr.CreateBoard(w.as("anna"), nb); !errors.Is(err, tracker.ErrForbidden) {
		t.Fatalf("member creates board: %v", err)
	}
	for name, bad := range map[string]tracker.NewBoard{
		"no name":         {ProjectID: w.be.ID, Columns: nb.Columns},
		"no columns":      {ProjectID: w.be.ID, Name: "x"},
		"unknown status":  {ProjectID: w.be.ID, Name: "x", Columns: []tracker.Column{{Name: "A", Statuses: []string{"nope"}}}},
		"status twice":    {ProjectID: w.be.ID, Name: "x", Columns: []tracker.Column{{Name: "A", Statuses: []string{"todo"}}, {Name: "B", Statuses: []string{"todo"}}}},
		"empty column":    {ProjectID: w.be.ID, Name: "x", Columns: []tracker.Column{{Name: "A"}}},
		"bad filter":      {ProjectID: w.be.ID, Name: "x", Columns: nb.Columns, Filter: tracker.Filter{Field: "nope", Values: []string{"x"}}},
		"bad group":       {ProjectID: w.be.ID, Name: "x", Columns: nb.Columns, GroupBy: "mood"},
		"negative window": {ProjectID: w.be.ID, Name: "x", Columns: nb.Columns, DoneDays: -1},
	} {
		if _, err := w.tr.CreateBoard(w.as("olle"), bad); !errors.Is(err, tracker.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	b, err := w.tr.CreateBoard(w.as("olle"), nb)
	w.must(err)
	b.Name = "Renamed"
	b.GroupBy = tracker.GroupAssignee
	w.must(w.tr.UpdateBoard(w.as("olle"), b))
	got, err := w.tr.Board(w.as("anna"), b.ID)
	w.must(err)
	if got.Name != "Renamed" || got.GroupBy != tracker.GroupAssignee || got.DoneDays != 14 {
		t.Fatalf("%+v", got)
	}
	if err := w.tr.DeleteBoard(w.as("anna"), b.ID); !errors.Is(err, tracker.ErrForbidden) {
		t.Fatalf("member deletes: %v", err)
	}
	w.must(w.tr.DeleteBoard(w.as("olle"), b.ID))
	if _, err := w.tr.Board(w.as("olle"), b.ID); !errors.Is(err, tracker.ErrNotFound) {
		t.Fatalf("deleted: %v", err)
	}
	// Boards of hidden projects don't exist for the caller.
	secBoards, _ := w.tr.Boards(w.as("olle"))
	for _, sb := range secBoards {
		if sb.ProjectID == w.sec.ID {
			if _, err := w.tr.Board(w.as("anna"), sb.ID); !errors.Is(err, tracker.ErrNotFound) {
				t.Fatalf("hidden board: %v", err)
			}
		}
	}
}

func TestBoardView(t *testing.T) {
	w := newWorld(t)
	w.must(w.tr.PutStatus(w.as("olle"), tracker.Status{ID: "review", Name: "Review", Category: tracker.InProgress}))
	b, err := w.tr.CreateBoard(w.as("olle"), tracker.NewBoard{
		ProjectID: w.be.ID, Name: "Both",
		Filter:  tracker.Filter{Field: tracker.FieldProject, Values: []string{w.be.ID, w.fe.ID, w.sec.ID}},
		Columns: []tracker.Column{{Name: "To do", Statuses: []string{"todo"}}, {Name: "Doing", Statuses: []string{"in-progress"}}, {Name: "Done", Statuses: []string{"done"}}},
	})
	w.must(err)
	a := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "A"})
	f := w.create("olle", tracker.NewTask{ProjectID: w.fe.ID, TypeID: "task", Title: "F", StatusID: "review"})
	w.create("olle", tracker.NewTask{ProjectID: w.sec.ID, TypeID: "task", Title: "Secret"})
	old := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "Old", StatusID: "done"})
	recent := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "Recent", StatusID: "done"})
	w.tr.SetClock(func() time.Time { return time.Now().Add(15 * 24 * time.Hour) })
	_, err = w.tr.Update(w.as("olle"), recent.ID, tracker.Patch{Title: new("Recent!")})
	w.must(err)

	v, err := w.tr.BoardView(w.as("anna"), b.ID)
	w.must(err)
	if v.Seq == 0 {
		t.Fatal("no live sequence")
	}
	cards := map[string][]string{}
	for _, c := range v.Columns {
		for _, task := range c.Cards {
			cards[c.Name] = append(cards[c.Name], task.Key)
		}
	}
	// "review" isn't on the board: F falls back to an in-progress column.
	// Done tasks older than DoneDays are left out; SEC is hidden.
	want := map[string][]string{"To do": {a.Key}, "Done": {"BE-3"}, "In progress (not on the board)": {f.Key}}
	for name, keys := range want {
		if !slices.Equal(cards[name], keys) {
			t.Errorf("%s: %v want %v (all %v)", name, cards[name], keys, cards)
		}
	}
	if len(v.Columns) != 4 || !v.Columns[3].Fallback {
		t.Fatalf("columns %+v", v.Columns)
	}
	_ = old
}

func TestListByID(t *testing.T) {
	w := newWorld(t)
	a := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "A"})
	w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "B"})
	s := w.create("olle", tracker.NewTask{ProjectID: w.sec.ID, TypeID: "task", Title: "S"})
	tasks, err := w.tr.List(w.as("anna"), tracker.ListOptions{Filter: leaf(tracker.FieldID, a.ID, s.ID)})
	w.must(err)
	if len(tasks) != 1 || tasks[0].ID != a.ID {
		t.Fatalf("%+v", tasks)
	}
}
