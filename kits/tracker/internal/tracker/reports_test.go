package tracker_test

import (
	"errors"
	"testing"
	"time"

	"github.com/iszla/tegel/kits/tracker/internal/tracker"
)

// reportWorld: a week of work, Mon 4 Jan 2027 on, the clock at noon.
//
//	a (BE, 3)  todo Mon, in progress Tue, done Thu
//	b (BE, 5)  todo Mon, in progress Wed, blocked Fri
//	d (FE, 2)  todo Tue, into the period and done Wed
//	e (BE)     an epic, left out by the report filters below
//	s (SEC, 8) done Tue: anna can't see it
func reportWorld(t *testing.T) (*world, map[string]tracker.Task, tracker.Period) {
	w := newWorld(t)
	at := func(day string, hour int) {
		d, _ := time.Parse("2006-01-02", day)
		w.tr.SetClock(func() time.Time { return d.Add(time.Duration(hour) * time.Hour) })
	}
	set := func(id, status string) {
		_, err := w.tr.Update(w.as("olle"), id, tracker.Patch{StatusID: &status})
		w.must(err)
	}
	at("2027-01-01", 9)
	q, err := w.tr.CreatePeriod(w.as("olle"), tracker.NewPeriod{Name: "January", Start: "2027-01-01", End: "2027-01-31"})
	w.must(err)
	ts := map[string]tracker.Task{}
	at("2027-01-04", 12)
	ts["a"] = w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "A", Estimate: 3, PeriodID: q.ID})
	ts["b"] = w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "B", Estimate: 5, PeriodID: q.ID})
	ts["e"] = w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "epic", Title: "E", Estimate: 13})
	ts["s"] = w.create("olle", tracker.NewTask{ProjectID: w.sec.ID, TypeID: "task", Title: "S", Estimate: 8, PeriodID: q.ID})
	at("2027-01-04", 13)
	_, err = w.tr.RecordPeriodStarts(w.in("acme"), time.Date(2027, 1, 4, 13, 0, 0, 0, time.UTC))
	w.must(err)
	at("2027-01-05", 12)
	set(ts["a"].ID, "in-progress")
	ts["d"] = w.create("olle", tracker.NewTask{ProjectID: w.fe.ID, TypeID: "task", Title: "D", Estimate: 2})
	set(ts["s"].ID, "done")
	at("2027-01-06", 12)
	set(ts["b"].ID, "in-progress")
	_, err = w.tr.Update(w.as("olle"), ts["d"].ID, tracker.Patch{PeriodID: &q.ID})
	w.must(err)
	set(ts["d"].ID, "done")
	at("2027-01-07", 12)
	set(ts["a"].ID, "done")
	at("2027-01-08", 12)
	set(ts["b"].ID, "blocked")
	at("2027-01-09", 12)
	return w, ts, q
}

var noEpics = tracker.Filter{Op: "not", Children: []tracker.Filter{{Field: tracker.FieldType, Values: []string{"epic", "initiative"}}}}

func TestFlow(t *testing.T) {
	w, _, _ := reportWorld(t)
	days, err := w.tr.Flow(w.as("anna"), noEpics, "2027-01-04", "2027-01-12")
	w.must(err)
	type c = map[tracker.Category]int
	want := []c{
		{tracker.ToDo: 2},
		{tracker.ToDo: 2, tracker.InProgress: 1},
		{tracker.InProgress: 2, tracker.Done: 1},
		{tracker.InProgress: 1, tracker.Done: 2},
		{tracker.Blocked: 1, tracker.Done: 2},
		{tracker.Blocked: 1, tracker.Done: 2}, // today: the range stops here
	}
	if len(days) != len(want) {
		t.Fatalf("%d days: %+v", len(days), days)
	}
	for i, d := range days {
		for _, cat := range []tracker.Category{tracker.ToDo, tracker.InProgress, tracker.Blocked, tracker.Done} {
			if d.Count[cat] != want[i][cat] {
				t.Fatalf("%s %s: %d, want %d (%+v)", d.Day, cat, d.Count[cat], want[i][cat], d.Count)
			}
		}
	}
	if days[0].Day != "2027-01-04" || days[3].Points[tracker.Done] != 5 || days[3].Points[tracker.InProgress] != 5 {
		t.Fatalf("points %+v", days[3])
	}
	if _, err := w.tr.Flow(w.as("anna"), noEpics, "2026-01-01", "2027-06-01"); !errors.Is(err, tracker.ErrInvalid) {
		t.Fatalf("over a year: %v", err)
	}
	if _, err := w.tr.Flow(w.as("anna"), tracker.Filter{Field: "field:nope", Values: []string{"x"}}, "2027-01-04", "2027-01-05"); err == nil {
		t.Fatal("a bad filter passes")
	}
}

func TestCompletionsAndAging(t *testing.T) {
	w, ts, _ := reportWorld(t)
	done, err := w.tr.Completions(w.as("anna"), noEpics, "2027-01-01", "2027-01-31")
	w.must(err)
	if len(done) != 2 || done[0].TaskID != ts["d"].ID || done[1].TaskID != ts["a"].ID {
		t.Fatalf("completions %+v", done)
	}
	a := done[1]
	if a.Key != "BE-1" || a.CycleDays != 2 || a.LeadDays != 3 || a.Estimate != 3 {
		t.Fatalf("a %+v", a)
	}
	if d := done[0]; d.CycleDays != 0 || d.LeadDays != 1 {
		t.Fatalf("d, never in progress %+v", d)
	}

	aging, err := w.tr.AgingWork(w.as("anna"), noEpics)
	w.must(err)
	if len(aging) != 1 || aging[0].TaskID != ts["b"].ID || aging[0].Category != tracker.Blocked || aging[0].Days != 3 {
		t.Fatalf("aging %+v", aging)
	}
}

func TestPlannedDelivered(t *testing.T) {
	w, _, q := reportWorld(t)
	res, err := w.tr.PlannedDelivered(w.as("anna"), noEpics)
	w.must(err)
	if len(res) != 1 || res[0].PeriodID != q.ID {
		t.Fatalf("periods %+v", res)
	}
	r := res[0]
	if r.Planned != 2 || r.PlannedPoints != 8 || r.PlannedDone != 1 || r.PlannedDonePoints != 3 || r.Added != 1 || r.AddedDone != 1 || r.Dropped != 0 {
		t.Fatalf("anna's view %+v", r)
	}
	olle, err := w.tr.PlannedDelivered(w.as("olle"), noEpics)
	w.must(err)
	if olle[0].Planned != 3 || olle[0].PlannedDone != 2 {
		t.Fatalf("olle's view %+v", olle[0])
	}
}
