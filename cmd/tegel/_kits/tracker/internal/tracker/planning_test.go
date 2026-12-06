package tracker_test

import (
	"errors"
	"testing"
	"time"

	"github.com/iszla/tegel/kits/tracker/internal/tracker"
)

func TestPeriods(t *testing.T) {
	w := newWorld(t)
	if _, err := w.tr.CreatePeriod(w.as("anna"), tracker.NewPeriod{Name: "Q1", Start: "2027-01-01", End: "2027-03-31"}); !errors.Is(err, tracker.ErrForbidden) {
		t.Fatalf("member creates a period: %v", err)
	}
	q1, err := w.tr.CreatePeriod(w.as("olle"), tracker.NewPeriod{Name: "Q1 2027", Start: "2027-01-01", End: "2027-03-31"})
	w.must(err)
	if _, err := w.tr.CreatePeriod(w.as("olle"), tracker.NewPeriod{Name: "Gap", Start: "2027-04-02", End: "2027-06-30"}); !errors.Is(err, tracker.ErrInvalid) {
		t.Fatalf("a gap: %v", err)
	}
	if _, err := w.tr.CreatePeriod(w.as("olle"), tracker.NewPeriod{Name: "Overlap", Start: "2027-03-01", End: "2027-06-30"}); !errors.Is(err, tracker.ErrInvalid) {
		t.Fatalf("an overlap: %v", err)
	}
	if _, err := w.tr.CreatePeriod(w.as("olle"), tracker.NewPeriod{Name: "Backwards", Start: "2027-07-01", End: "2027-04-01"}); !errors.Is(err, tracker.ErrInvalid) {
		t.Fatalf("ends before it starts: %v", err)
	}
	q2, err := w.tr.CreatePeriod(w.as("olle"), tracker.NewPeriod{Name: "Q2 2027", Start: "2027-04-01", End: "2027-06-30"})
	w.must(err)
	q4, err := w.tr.CreatePeriod(w.as("olle"), tracker.NewPeriod{Name: "Q4 2026", Start: "2026-10-01", End: "2026-12-31"})
	w.must(err)
	list, err := w.tr.Periods(w.as("bert"))
	w.must(err)
	if len(list) != 3 || list[0].ID != q4.ID || list[1].ID != q1.ID || list[2].ID != q2.ID {
		t.Fatalf("periods %+v", list)
	}
	if _, err := w.tr.RenamePeriod(w.as("olle"), q1.ID, "Winter"); err != nil {
		t.Fatal(err)
	}
	if err := w.tr.DeletePeriod(w.as("olle"), q1.ID); !errors.Is(err, tracker.ErrInvalid) {
		t.Fatalf("delete one in the middle: %v", err)
	}

	task := w.create("anna", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "Invoices", Estimate: 3})
	upd := func(p tracker.Patch) error { _, err := w.tr.Update(w.as("anna"), task.ID, p); return err }
	if err := upd(tracker.Patch{PeriodID: new("nope")}); !errors.Is(err, tracker.ErrInvalid) {
		t.Fatalf("unknown period: %v", err)
	}
	if err := upd(tracker.Patch{Start: new("2027-13-01")}); !errors.Is(err, tracker.ErrInvalid) {
		t.Fatalf("bad date: %v", err)
	}
	if err := upd(tracker.Patch{Start: new("2027-02-10"), Due: new("2027-02-01")}); !errors.Is(err, tracker.ErrInvalid) {
		t.Fatalf("due before start: %v", err)
	}
	w.must(upd(tracker.Patch{PeriodID: &q1.ID, Start: new("2027-02-01"), Due: new("2027-04-10")}))
	got := w.get("bert", task.Key)
	if got.PeriodID != q1.ID || got.Start != "2027-02-01" || got.Due != "2027-04-10" {
		t.Fatalf("planned %+v", got)
	}
	if err := w.tr.DeletePeriod(w.as("olle"), q2.ID); err != nil {
		t.Fatalf("delete the last, unused: %v", err)
	}
	q2, err = w.tr.CreatePeriod(w.as("olle"), tracker.NewPeriod{Name: "Q2 2027", Start: "2027-04-01", End: "2027-06-30"})
	w.must(err)
	if err := w.tr.DeletePeriod(w.as("olle"), q4.ID); err != nil {
		t.Fatalf("delete the first, unused: %v", err)
	}

	in, err := w.tr.List(w.as("bert"), tracker.ListOptions{Filter: leaf(tracker.FieldPeriod, q1.ID)})
	w.must(err)
	none, err := w.tr.List(w.as("bert"), tracker.ListOptions{Filter: leaf(tracker.FieldPeriod, "")})
	w.must(err)
	if len(in) != 1 || len(none) != 0 {
		t.Fatalf("filter by period %d, none %d", len(in), len(none))
	}
	hist, err := w.tr.History(w.as("bert"), task.ID)
	w.must(err)
	var fields []string
	for _, h := range hist {
		fields = append(fields, h.Field)
	}
	if len(hist) != 4 || fields[1] != "period" || fields[2] != "start" || fields[3] != "due" || hist[1].New != q1.ID {
		t.Fatalf("history %v", fields)
	}
}

func TestPlanAndPeriodStart(t *testing.T) {
	w := newWorld(t)
	q1, err := w.tr.CreatePeriod(w.as("olle"), tracker.NewPeriod{Name: "Q1", Start: "2027-01-01", End: "2027-03-31"})
	w.must(err)
	a := w.create("anna", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "A", Estimate: 3, PeriodID: q1.ID, Due: "2027-04-02"})
	w.create("anna", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "B", Estimate: 5, PeriodID: q1.ID})
	w.create("anna", tracker.NewTask{ProjectID: w.fe.ID, TypeID: "task", Title: "C", Estimate: 2, PeriodID: q1.ID})
	w.create("olle", tracker.NewTask{ProjectID: w.sec.ID, TypeID: "task", Title: "S", Estimate: 8, PeriodID: q1.ID})
	w.create("anna", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "Backlog", Estimate: 1})

	plan, err := w.tr.Plan(w.as("anna"), q1.ID)
	w.must(err)
	if len(plan.Tasks) != 3 {
		t.Fatalf("anna's plan has %d tasks", len(plan.Tasks))
	}
	byProject := map[string]tracker.ProjectLoad{}
	for _, l := range plan.Projects {
		byProject[l.ProjectID] = l
	}
	if byProject[w.be.ID].Committed != 8 || byProject[w.fe.ID].Committed != 2 || len(plan.Projects) != 2 {
		t.Fatalf("loads %+v", plan.Projects)
	}
	if !plan.Late[a.ID] {
		t.Fatalf("A is due after the period ends: %+v", plan.Late)
	}

	// Nothing is recorded before the period starts; once, when it has.
	n, err := w.tr.RecordPeriodStarts(w.in("acme"), time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC))
	w.must(err)
	if n != 0 {
		t.Fatalf("recorded early: %d", n)
	}
	n, err = w.tr.RecordPeriodStarts(w.in("acme"), time.Date(2027, 1, 1, 1, 0, 0, 0, time.UTC))
	w.must(err)
	if n != 4 {
		t.Fatalf("recorded %d at the start", n)
	}
	if n, _ := w.tr.RecordPeriodStarts(w.in("acme"), time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)); n != 0 {
		t.Fatalf("recorded twice: %d", n)
	}
	start, err := w.tr.PeriodStart(w.as("anna"), q1.ID)
	w.must(err)
	if len(start) != 3 {
		t.Fatalf("anna sees %d of the start record", len(start))
	}
}

func TestPeriodCreatedAfterItsStartWaitsForAnAdminsRecord(t *testing.T) {
	w := newWorld(t)
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	w.tr.SetClock(func() time.Time { return now })
	q4, err := w.tr.CreatePeriod(w.as("olle"), tracker.NewPeriod{Name: "Q4", Start: "2026-10-01", End: "2026-12-31"})
	w.must(err)
	q1, err := w.tr.CreatePeriod(w.as("olle"), tracker.NewPeriod{Name: "Q1", Start: "2027-01-01", End: "2027-03-31"})
	w.must(err)
	w.create("anna", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "A", Estimate: 3, PeriodID: q4.ID})

	// The job leaves a period created after it started alone: whatever
	// targets it so soon after setup isn't its plan.
	if n, err := w.tr.RecordPeriodStarts(w.in("acme"), now.Add(time.Hour)); err != nil || n != 0 {
		t.Fatalf("job recorded a period created after its start: %d %v", n, err)
	}
	if ps, _ := w.tr.Periods(w.as("anna")); !ps[0].Started.IsZero() {
		t.Fatalf("q4 marked started: %+v", ps[0])
	}

	if _, err := w.tr.TakePeriodStart(w.as("anna"), q4.ID); !errors.Is(err, tracker.ErrForbidden) {
		t.Fatalf("member takes the start record: %v", err)
	}
	if _, err := w.tr.TakePeriodStart(w.as("olle"), q1.ID); !errors.Is(err, tracker.ErrInvalid) {
		t.Fatalf("start record of a period not yet started: %v", err)
	}
	p, err := w.tr.TakePeriodStart(w.as("olle"), q4.ID)
	w.must(err)
	if !p.Started.Equal(now) {
		t.Fatalf("started %v", p.Started)
	}
	w.create("anna", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "B", Estimate: 5, PeriodID: q4.ID})
	// Retaking replaces the record.
	_, err = w.tr.TakePeriodStart(w.as("olle"), q4.ID)
	w.must(err)
	start, err := w.tr.PeriodStart(w.as("olle"), q4.ID)
	w.must(err)
	if len(start) != 2 {
		t.Fatalf("retaken record has %d tasks", len(start))
	}
}

func TestCapacityFromThroughput(t *testing.T) {
	w := newWorld(t)
	q1, err := w.tr.CreatePeriod(w.as("olle"), tracker.NewPeriod{Name: "Q1", Start: "2027-01-01", End: "2027-03-31"})
	w.must(err)
	q2, err := w.tr.CreatePeriod(w.as("olle"), tracker.NewPeriod{Name: "Q2", Start: "2027-04-01", End: "2027-06-30"})
	w.must(err)
	at := func(day string) {
		d, _ := time.Parse("2006-01-02", day)
		w.tr.SetClock(func() time.Time { return d.Add(12 * time.Hour) })
	}
	at("2027-01-05")
	a := w.create("anna", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "A", Estimate: 9, PeriodID: q1.ID})
	b := w.create("anna", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "B", Estimate: 4})
	at("2027-02-01")
	_, err = w.tr.Update(w.as("anna"), a.ID, tracker.Patch{StatusID: new("done")})
	w.must(err)
	// Reopened and done again: counted once, when first done.
	_, err = w.tr.Update(w.as("anna"), a.ID, tracker.Patch{StatusID: new("todo")})
	w.must(err)
	_, err = w.tr.Update(w.as("anna"), a.ID, tracker.Patch{StatusID: new("done")})
	w.must(err)
	at("2027-04-02")
	_, err = w.tr.Update(w.as("anna"), b.ID, tracker.Patch{StatusID: new("done")}) // in Q2, not before it
	w.must(err)
	w.create("anna", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "C", Estimate: 2, PeriodID: q2.ID})
	plan, err := w.tr.Plan(w.as("anna"), q2.ID)
	w.must(err)
	// 9 points in Q1's 90 days, times Q2's 91.
	if len(plan.Projects) != 1 || plan.Projects[0].Capacity < 9.09 || plan.Projects[0].Capacity > 9.11 {
		t.Fatalf("capacity %+v", plan.Projects)
	}
}
