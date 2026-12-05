package tracker_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/iszla/tegel/kits/tracker/internal/tracker"
)

func TestWorklogs(t *testing.T) {
	w := newWorld(t)
	epic := w.create("anna", tracker.NewTask{ProjectID: w.be.ID, TypeID: "epic", Title: "Invoices"})
	task := w.create("anna", tracker.NewTask{ParentID: epic.ID, TypeID: "task", Title: "PDF"})
	log := func(user, day, task, project string, minutes int) error {
		return w.tr.LogTime(w.as(user), tracker.WorklogEntry{Day: day, TaskID: task, ProjectID: project, Minutes: minutes})
	}

	if err := log("anna", "2026-11-30", epic.ID, "", 60); !errors.Is(err, tracker.ErrInvalid) {
		t.Fatalf("worklogs off: %v", err)
	}
	if err := w.tr.SetProjectWorklogs(w.as("anna"), w.be.ID, true); !errors.Is(err, tracker.ErrForbidden) {
		t.Fatalf("member switches worklogs on: %v", err)
	}
	w.must(w.tr.SetProjectWorklogs(w.as("olle"), w.be.ID, true))
	if p, _ := w.tr.Project(w.as("bert"), "BE"); !p.Worklogs {
		t.Fatal("worklogs not on")
	}

	for name, err := range map[string]error{
		"not an epic":   log("anna", "2026-11-30", task.ID, "", 60),
		"bad day":       log("anna", "2026-11-31", epic.ID, "", 60),
		"over a day":    log("anna", "2026-11-30", epic.ID, "", 24*60+1),
		"negative":      log("anna", "2026-11-30", epic.ID, "", -5),
		"no epic in FE": log("anna", "2026-11-30", "", w.fe.ID, 30),
		"neither":       log("anna", "2026-11-30", "", "", 30),
	} {
		if !errors.Is(err, tracker.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := log("anna", "2026-11-30", "", w.sec.ID, 30); !errors.Is(err, tracker.ErrNotFound) {
		t.Fatalf("hidden project: %v", err)
	}
	if err := log("bert", "2026-11-30", epic.Key, "", 30); err != nil {
		t.Fatalf("a member logs by key: %v", err)
	}

	w.must(log("anna", "2026-11-30", epic.ID, "", 90))
	w.must(log("anna", "2026-11-30", epic.ID, "", 120)) // one entry per day: replaced
	w.must(log("anna", "2026-12-01", epic.ID, "", 45))
	w.must(log("anna", "2026-12-01", "", w.be.ID, 30))
	w.must(log("anna", "2026-12-08", epic.ID, "", 15)) // next week
	w.must(log("anna", "2026-12-01", epic.ID, "", 0))  // cleared

	mine, err := w.tr.MyWorklogs(w.as("anna"), "2026-11-30", "2026-12-06")
	w.must(err)
	if len(mine) != 2 || mine[0].Minutes != 120 || mine[0].TaskID != epic.ID || mine[1].TaskID != "" || mine[1].ProjectID != w.be.ID || mine[1].Minutes != 30 {
		t.Fatalf("my week %+v", mine)
	}
	if _, err := w.tr.MyWorklogs(w.as("anna"), "2026-01-01", "2027-06-01"); !errors.Is(err, tracker.ErrInvalid) {
		t.Fatalf("over a year: %v", err)
	}

	total, err := w.tr.WorklogTotal(w.as("bert"), epic.Key)
	w.must(err)
	if total != 120+15+30 {
		t.Fatalf("epic total %d", total)
	}

	if _, err := w.tr.WorklogSummary(w.as("anna"), w.be.ID, "2026-11-01", "2026-12-31"); !errors.Is(err, tracker.ErrForbidden) {
		t.Fatalf("member reads the summary: %v", err)
	}
	sum, err := w.tr.WorklogSummary(w.as("olle"), w.be.ID, "2026-11-01", "2026-12-31")
	w.must(err)
	if len(sum) != 4 {
		t.Fatalf("summary %+v", sum)
	}

	// Moving the epic takes its time along to the new project.
	_, err = w.tr.Update(w.as("olle"), epic.ID, tracker.Patch{ProjectID: &w.fe.ID})
	w.must(err)
	fe, err := w.tr.WorklogSummary(w.as("olle"), w.fe.ID, "2026-11-01", "2026-12-31")
	w.must(err)
	if len(fe) != 3 {
		t.Fatalf("after the move %+v", fe)
	}
}

func TestWorklogCSV(t *testing.T) {
	w := newWorld(t)
	w.must(w.tr.SetProjectWorklogs(w.as("olle"), w.be.ID, true))
	epic := w.create("anna", tracker.NewTask{ProjectID: w.be.ID, TypeID: "epic", Title: "=HYPERLINK(1)"})
	w.must(w.tr.LogTime(w.as("anna"), tracker.WorklogEntry{Day: "2026-11-30", TaskID: epic.ID, Minutes: 90}))
	w.must(w.tr.LogTime(w.as("olle"), tracker.WorklogEntry{Day: "2026-11-30", ProjectID: w.be.ID, Minutes: 30}))
	var out strings.Builder
	w.must(w.tr.WriteWorklogCSV(w.as("olle"), &out, "BE", "2026-11-30", "2026-12-06"))
	want := "day,person,epic,epic title,minutes,hours\n2026-11-30,Anna,BE-1,'=HYPERLINK(1),90,1.50\n2026-11-30,Olle,,No epic,30,0.50\n"
	if out.String() != want {
		t.Fatalf("csv:\n%s", out.String())
	}
}
