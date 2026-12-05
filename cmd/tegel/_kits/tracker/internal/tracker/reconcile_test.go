package tracker_test

import (
	"math/rand/v2"
	"testing"

	"github.com/iszla/tegel/kits/tracker/internal/tracker"
)

// TestCountersStayConsistent makes random edits and checks that the closure
// table and the counters match what reconcile recomputes from the tasks.
func TestCountersStayConsistent(t *testing.T) {
	w := newWorld(t)
	rng := rand.New(rand.NewPCG(1, 2))
	projects := []string{w.be.ID, w.fe.ID, w.sec.ID}
	statuses := []string{"todo", "in-progress", "blocked", "done"}
	types := []string{"initiative", "epic", "task", "subtask"}
	sizes := []string{"XS", "S", "M", "L", "XL"}
	w.must(w.tr.SetProjectEstimates(w.as("olle"), w.fe.ID, tracker.EstimateSizes)) // moves between schemes refit estimates
	var tasks []tracker.Task
	for i := range 300 {
		ctx := w.as("olle")
		switch op := rng.IntN(8); {
		case op == 0 || len(tasks) < 5:
			nt := tracker.NewTask{ProjectID: projects[rng.IntN(3)], TypeID: types[rng.IntN(4)], Title: "t", Estimate: float64(rng.IntN(5))}
			if nt.ProjectID == w.fe.ID {
				nt.Estimate, nt.Size = 0, sizes[rng.IntN(5)]
			}
			if len(tasks) > 0 && rng.IntN(3) > 0 {
				nt.ParentID = tasks[rng.IntN(len(tasks))].ID
			}
			if task, err := w.tr.CreateTask(ctx, nt); err == nil {
				tasks = append(tasks, task)
			}
		case op == 7:
			w.must(w.tr.PutSize(ctx, tracker.Size{ID: sizes[rng.IntN(5)], Value: float64(rng.IntN(13))}))
		default:
			task := tasks[rng.IntN(len(tasks))]
			var p tracker.Patch
			switch op {
			case 1:
				p.StatusID = new(statuses[rng.IntN(4)])
			case 2:
				p.Estimate = new(float64(rng.IntN(8)))
			case 3:
				parent := ""
				if rng.IntN(4) > 0 {
					parent = tasks[rng.IntN(len(tasks))].ID
				}
				p.ParentID = &parent
			case 4:
				p.ProjectID = new(projects[rng.IntN(3)])
			case 5:
				p.TypeID = new(types[rng.IntN(4)])
			case 6:
				p.Size = new(sizes[rng.IntN(5)])
			}
			_, _ = w.tr.Update(ctx, task.ID, p) // invalid moves are refused; that's part of the test
		}
		if i%100 == 99 {
			fixed, err := w.tr.Reconcile(w.in("acme"))
			w.must(err)
			if fixed != 0 {
				t.Fatalf("after %d edits reconcile fixed %d rows", i+1, fixed)
			}
		}
	}
}

func TestReconcileRepairsDrift(t *testing.T) {
	w := newWorld(t)
	epic := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "epic", Title: "E"})
	w.create("olle", tracker.NewTask{TypeID: "task", Title: "T", ParentID: epic.ID, Estimate: 2})
	w.corrupt(t, `UPDATE tracker_rollups SET count = 7`)
	w.corrupt(t, `DELETE FROM tracker_closure WHERE depth > 0`)
	fixed, err := w.tr.Reconcile(w.in("acme"))
	w.must(err)
	if fixed == 0 {
		t.Fatal("nothing fixed")
	}
	if p := w.get("olle", epic.Key).Progress; p.Total != 1 || p.Points != 2 {
		t.Fatalf("after reconcile %+v", p)
	}
	if fixed, _ := w.tr.Reconcile(w.in("acme")); fixed != 0 {
		t.Fatalf("second run fixed %d", fixed)
	}
}
