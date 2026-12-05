package tracker_test

import (
	"errors"
	"testing"

	"github.com/iszla/tegel/kits/tracker/internal/tracker"
)

func TestEstimateSchemes(t *testing.T) {
	w := newWorld(t)
	if p, _ := w.tr.Project(w.as("olle"), "BE"); p.Estimates != tracker.EstimatePoints {
		t.Fatalf("default scheme %q", p.Estimates)
	}
	if err := w.tr.SetProjectEstimates(w.as("anna"), w.fe.ID, tracker.EstimateSizes); !errors.Is(err, tracker.ErrForbidden) {
		t.Fatalf("member sets scheme: %v", err)
	}
	if err := w.tr.SetProjectEstimates(w.as("olle"), w.fe.ID, "hours"); !errors.Is(err, tracker.ErrInvalid) {
		t.Fatalf("bad scheme: %v", err)
	}
	w.must(w.tr.SetProjectEstimates(w.as("olle"), w.fe.ID, tracker.EstimateSizes))
	w.must(w.tr.SetProjectEstimates(w.as("olle"), w.sec.ID, tracker.EstimateNone))

	sizes, err := w.tr.Sizes(w.as("anna"))
	w.must(err)
	if len(sizes) != 5 || sizes[2].ID != "M" || sizes[2].Value != 3 {
		t.Fatalf("default sizes %+v", sizes)
	}

	epic := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "epic", Title: "Epic"})
	pts := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, ParentID: epic.ID, TypeID: "task", Title: "Points", Estimate: 5})
	sized := w.create("olle", tracker.NewTask{ProjectID: w.fe.ID, ParentID: epic.ID, TypeID: "task", Title: "Sized", Size: "L"})
	if sized.Estimate != 5 || sized.Size != "L" {
		t.Fatalf("sized task %+v", sized)
	}
	for name, c := range map[string]tracker.NewTask{
		"points in a sizes project": {ProjectID: w.fe.ID, TypeID: "task", Title: "x", Estimate: 3},
		"size in a points project":  {ProjectID: w.be.ID, TypeID: "task", Title: "x", Size: "M"},
		"unknown size":              {ProjectID: w.fe.ID, TypeID: "task", Title: "x", Size: "XXL"},
		"estimate without scheme":   {ProjectID: w.sec.ID, TypeID: "task", Title: "x", Estimate: 1},
	} {
		if _, err := w.tr.CreateTask(w.as("olle"), c); !errors.Is(err, tracker.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if p := w.get("olle", epic.Key).Progress; p.Points != 10 {
		t.Fatalf("points across schemes %v", p.Points)
	}

	// Changing a size's value changes its tasks' estimates, and the rollups.
	if err := w.tr.PutSize(w.as("anna"), tracker.Size{ID: "L", Value: 8}); !errors.Is(err, tracker.ErrForbidden) {
		t.Fatalf("member changes sizes: %v", err)
	}
	w.must(w.tr.PutSize(w.as("olle"), tracker.Size{ID: "L", Value: 8}))
	if got := w.get("olle", sized.Key); got.Estimate != 8 {
		t.Fatalf("estimate after size change %v", got.Estimate)
	}
	if p := w.get("olle", epic.Key).Progress; p.Points != 13 {
		t.Fatalf("points after size change %v", p.Points)
	}
	if err := w.tr.DeleteSize(w.as("olle"), "L"); !errors.Is(err, tracker.ErrConflict) {
		t.Fatalf("delete used size: %v", err)
	}
	w.must(w.tr.DeleteSize(w.as("olle"), "XS"))

	// Patching follows the scheme too.
	if _, err := w.tr.Update(w.as("olle"), sized.ID, tracker.Patch{Estimate: new(2.0)}); !errors.Is(err, tracker.ErrInvalid) {
		t.Fatalf("points on a sized task: %v", err)
	}
	got, err := w.tr.Update(w.as("olle"), sized.ID, tracker.Patch{Size: new("S")})
	w.must(err)
	if got.Estimate != 2 || got.Size != "S" {
		t.Fatalf("resized %+v", got)
	}

	// Moving to a points project keeps the number, drops the size; to a
	// project without estimates drops both.
	got, err = w.tr.Update(w.as("olle"), sized.ID, tracker.Patch{ProjectID: &w.be.ID})
	w.must(err)
	if got.Estimate != 2 || got.Size != "" {
		t.Fatalf("moved to points %+v", got)
	}
	got, err = w.tr.Update(w.as("olle"), pts.ID, tracker.Patch{ProjectID: &w.sec.ID})
	w.must(err)
	if got.Estimate != 0 {
		t.Fatalf("moved to none %+v", got)
	}
	if p := w.get("olle", epic.Key).Progress; p.Points != 2 {
		t.Fatalf("points after moves %v", p.Points)
	}
}
