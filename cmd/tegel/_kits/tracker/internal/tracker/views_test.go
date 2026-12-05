package tracker_test

import (
	"errors"
	"testing"

	"github.com/iszla/tegel/kits/tracker/internal/tracker"
)

func TestSavedViews(t *testing.T) {
	w := newWorld(t)
	mine, err := w.tr.SaveView(w.as("anna"), tracker.SavedView{Name: "My bugs", Scope: tracker.ViewPersonal, Query: "type=bug&mine=1"})
	w.must(err)
	if _, err := w.tr.SaveView(w.as("anna"), tracker.SavedView{Name: "BE blocked", Scope: tracker.ViewProject, ProjectID: w.be.ID, Query: "category=blocked"}); !errors.Is(err, tracker.ErrForbidden) {
		t.Fatalf("member shares in a project: %v", err)
	}
	proj, err := w.tr.SaveView(w.as("olle"), tracker.SavedView{Name: "BE blocked", Scope: tracker.ViewProject, ProjectID: w.be.ID, Query: "category=blocked"})
	w.must(err)
	_, err = w.tr.SaveView(w.as("olle"), tracker.SavedView{Name: "Security", Scope: tracker.ViewProject, ProjectID: w.sec.ID, Query: "project=x"})
	w.must(err)
	if _, err := w.tr.SaveView(w.as("anna"), tracker.SavedView{Name: "All", Scope: tracker.ViewTenant, Query: ""}); !errors.Is(err, tracker.ErrForbidden) {
		t.Fatalf("member shares tenant-wide: %v", err)
	}
	_, err = w.tr.SaveView(w.as("olle"), tracker.SavedView{Name: "Everything open", Scope: tracker.ViewTenant, Query: "category=todo"})
	w.must(err)
	if _, err := w.tr.SaveView(w.as("anna"), tracker.SavedView{Name: " ", Scope: tracker.ViewPersonal}); !errors.Is(err, tracker.ErrInvalid) {
		t.Fatalf("no name: %v", err)
	}

	names := func(user string) []string {
		list, err := w.tr.SavedViews(w.as(user))
		w.must(err)
		var out []string
		for _, v := range list {
			out = append(out, v.Name)
		}
		return out
	}
	if got := names("anna"); len(got) != 3 || got[0] != "My bugs" || got[1] != "BE blocked" || got[2] != "Everything open" {
		t.Fatalf("anna sees %v", got) // not the Security one: anna can't see SEC
	}
	if got := names("bert"); len(got) != 2 {
		t.Fatalf("bert sees %v", got)
	}

	if err := w.tr.DeleteView(w.as("anna"), proj.ID); !errors.Is(err, tracker.ErrForbidden) {
		t.Fatalf("member deletes a project view: %v", err)
	}
	if err := w.tr.DeleteView(w.as("bert"), mine.ID); !errors.Is(err, tracker.ErrNotFound) {
		t.Fatalf("someone else's personal view: %v", err)
	}
	w.must(w.tr.DeleteView(w.as("anna"), mine.ID))
	w.must(w.tr.DeleteView(w.as("olle"), proj.ID))
	if got := names("anna"); len(got) != 1 {
		t.Fatalf("after deletes %v", got)
	}
}
