package tracker_test

import (
	"errors"
	"testing"

	"github.com/iszla/tegel/kits/tracker/internal/tracker"
	"github.com/iszla/tegel/modules/authz"
)

func TestMembers(t *testing.T) {
	w := newWorld(t)
	if _, err := w.tr.Members(w.as("anna")); !errors.Is(err, tracker.ErrForbidden) {
		t.Fatalf("member lists members: %v", err)
	}
	if err := w.tr.AddMember(w.as("anna"), "cleo"); !errors.Is(err, tracker.ErrForbidden) {
		t.Fatalf("member adds: %v", err)
	}
	w.must(w.tr.AddMember(w.as("olle"), "cleo"))
	members, err := w.tr.Members(w.as("olle"))
	w.must(err)
	if len(members) != 4 || members[0].ID != "anna" || members[0].Name != "Anna" || members[2].ID != "cleo" || members[2].Name != "" {
		t.Fatalf("members %+v", members)
	}
	if err := w.tr.RemoveMember(w.as("olle"), "olle"); !errors.Is(err, tracker.ErrConflict) {
		t.Fatalf("last owner removed: %v", err)
	}
	w.must(w.tr.RemoveMember(w.as("olle"), "cleo"))
}

func TestProjectAccess(t *testing.T) {
	w := newWorld(t)
	// anna can't see SEC until she gets a role on it.
	if _, err := w.tr.Project(w.as("anna"), "SEC"); !errors.Is(err, tracker.ErrNotFound) {
		t.Fatalf("before: %v", err)
	}
	if err := w.tr.SetProjectRole(w.as("anna"), w.sec.ID, "user:anna", "tracker-lead"); !errors.Is(err, tracker.ErrForbidden) {
		t.Fatalf("grants herself: %v", err)
	}
	w.must(w.tr.SetProjectRole(w.as("olle"), w.sec.ID, "user:anna", "tracker-viewer"))
	if _, err := w.tr.Project(w.as("anna"), "SEC"); err != nil {
		t.Fatalf("viewer: %v", err)
	}
	if _, err := w.tr.CreateTask(w.as("anna"), tracker.NewTask{ProjectID: w.sec.ID, TypeID: "task", Title: "x"}); !errors.Is(err, tracker.ErrForbidden) {
		t.Fatalf("viewer creates: %v", err)
	}
	// Setting a role replaces the subject's earlier tracker role there.
	w.must(w.tr.SetProjectRole(w.as("olle"), w.sec.ID, "user:anna", "tracker-member"))
	access, err := w.tr.ProjectAccess(w.as("olle"), w.sec.ID)
	w.must(err)
	want := map[string]string{"user:olle": "tracker-lead", "user:anna": "tracker-member"}
	if len(access) != len(want) {
		t.Fatalf("access %+v", access)
	}
	for _, a := range access {
		if want[a.Subject] != a.Role {
			t.Fatalf("access %+v", access)
		}
	}
	// Leads can't hand out roles beyond the tracker's.
	for _, role := range []string{authz.Owner, "nope"} {
		if err := w.tr.SetProjectRole(w.as("olle"), w.sec.ID, "user:bert", role); !errors.Is(err, tracker.ErrInvalid) {
			t.Fatalf("role %s: %v", role, err)
		}
	}
	w.must(w.tr.SetProjectRole(w.as("olle"), w.sec.ID, "user:anna", ""))
	if _, err := w.tr.Project(w.as("anna"), "SEC"); !errors.Is(err, tracker.ErrNotFound) {
		t.Fatalf("after removal: %v", err)
	}
	// Making a public project private is removing everyone's role.
	w.must(w.tr.SetProjectRole(w.as("olle"), w.fe.ID, authz.Everyone, ""))
	if _, err := w.tr.Project(w.as("bert"), "FE"); !errors.Is(err, tracker.ErrNotFound) {
		t.Fatalf("FE still public: %v", err)
	}
}
