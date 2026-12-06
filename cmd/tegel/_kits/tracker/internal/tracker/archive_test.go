package tracker_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/iszla/tegel/kits/tracker/internal/tracker"
	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/tenant/tenanttest"
)

func TestArchiveSubtree(t *testing.T) {
	w := newWorld(t)
	ini := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "initiative", Title: "I"})
	epic := w.create("olle", tracker.NewTask{TypeID: "epic", Title: "E", ParentID: ini.ID})
	task := w.create("olle", tracker.NewTask{TypeID: "task", Title: "T", ParentID: epic.ID, Estimate: 3})
	w.create("olle", tracker.NewTask{ProjectID: w.fe.ID, TypeID: "task", Title: "Keep", ParentID: ini.ID, Estimate: 1})

	w.must(w.tr.Archive(w.as("anna"), epic.Key, true))
	if p := w.get("olle", ini.Key).Progress; p.Total != 1 || p.Points != 1 {
		t.Fatalf("archived subtree still counted: %+v", p)
	}
	if got := w.get("olle", task.Key); !got.Archived {
		t.Fatalf("descendant not archived: %+v", got)
	}
	if _, err := w.tr.CreateTask(w.as("olle"), tracker.NewTask{TypeID: "task", Title: "x", ParentID: epic.ID}); !errors.Is(err, tracker.ErrInvalid) {
		t.Fatalf("child of archived task: %v", err)
	}
	if fixed, err := w.tr.Reconcile(w.in("acme")); err != nil || fixed != 0 {
		t.Fatalf("reconcile after archive: %d %v", fixed, err)
	}
	w.must(w.tr.Archive(w.as("anna"), epic.Key, false))
	if p := w.get("olle", ini.Key).Progress; p.Total != 3 || p.Points != 4 {
		t.Fatalf("after unarchive: %+v", p)
	}
	if fixed, err := w.tr.Reconcile(w.in("acme")); err != nil || fixed != 0 {
		t.Fatalf("reconcile after unarchive: %d %v", fixed, err)
	}
}

func TestRestoreBringsBackOnlyWhatItsArchiveTook(t *testing.T) {
	w := newWorld(t)
	// One clock tick for everything: archives in the same millisecond
	// must still be told apart.
	now := time.Now()
	w.tr.SetClock(func() time.Time { return now })
	epic := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "epic", Title: "E"})
	obsolete := w.create("olle", tracker.NewTask{TypeID: "task", Title: "Obsolete", ParentID: epic.ID, Estimate: 2})
	live := w.create("olle", tracker.NewTask{TypeID: "task", Title: "Live", ParentID: epic.ID, Estimate: 3})

	w.must(w.tr.Archive(w.as("anna"), obsolete.Key, true))
	w.must(w.tr.Archive(w.as("anna"), epic.Key, true))
	if err := w.tr.Archive(w.as("anna"), live.Key, false); !errors.Is(err, tracker.ErrInvalid) {
		t.Fatalf("restoring a task under an archived parent: %v", err)
	}
	if !w.get("olle", live.Key).Archived {
		t.Fatal("task restored under an archived parent")
	}
	w.must(w.tr.Archive(w.as("anna"), epic.Key, false))
	if !w.get("olle", obsolete.Key).Archived {
		t.Fatal("restoring the epic restored a task archived on its own")
	}
	if w.get("olle", live.Key).Archived {
		t.Fatal("restoring the epic left its archived child archived")
	}
	if p := w.get("olle", epic.Key).Progress; p.Total != 1 || p.Points != 3 {
		t.Fatalf("progress after restore: %+v", p)
	}
	if fixed, err := w.tr.Reconcile(w.in("acme")); err != nil || fixed != 0 {
		t.Fatalf("reconcile after restore: %d %v", fixed, err)
	}
	w.must(w.tr.Archive(w.as("anna"), obsolete.Key, false))
	if w.get("olle", obsolete.Key).Archived {
		t.Fatal("task archived on its own can't be restored")
	}
}

func TestArchiveNeedsEditRightsOnTheWholeSubtree(t *testing.T) {
	w := newWorld(t)
	epic := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "epic", Title: "E"})
	w.create("olle", tracker.NewTask{ProjectID: w.sec.ID, TypeID: "task", Title: "Secret", ParentID: epic.ID})
	if err := w.tr.Archive(w.as("anna"), epic.Key, true); !errors.Is(err, tracker.ErrForbidden) {
		t.Fatalf("archiving others' hidden work: %v", err)
	}
	w.must(w.tr.Archive(w.as("olle"), epic.Key, true))
}

func TestArchiveProject(t *testing.T) {
	w := newWorld(t)
	if err := w.tr.ArchiveProject(w.as("anna"), w.fe.ID, true); !errors.Is(err, tracker.ErrForbidden) {
		t.Fatalf("member archives: %v", err)
	}
	w.must(w.tr.ArchiveProject(w.as("olle"), w.fe.ID, true))
	list, _ := w.tr.Projects(w.as("anna"), false)
	for _, p := range list {
		if p.ID == w.fe.ID {
			t.Fatal("archived project listed")
		}
	}
	if all, _ := w.tr.Projects(w.as("anna"), true); len(all) != 2 {
		t.Fatalf("with archived: %+v", all)
	}
}

func TestTenantIsolation(t *testing.T) {
	e := start(t)
	tenanttest.Schema(t, e.db, "tracker_tenants", "tracker_types", "tracker_statuses", "tracker_projects", "tracker_project_keys",
		"tracker_tasks", "tracker_task_moves", "tracker_closure", "tracker_rollups", "tracker_history", "tracker_intervals", "tracker_boards", "tracker_field_groups", "tracker_fields", "tracker_field_values", "tracker_view_prefs", "tracker_links", "tracker_sizes",
		"tracker_comments", "tracker_watchers", "tracker_labels", "tracker_attachments", "tracker_saved_views", "tracker_periods", "tracker_period_starts", "tracker_worklogs", "tracker_apps", "tracker_remote_links")
	// The same owner in both tenants, so only tenant filtering can keep them apart.
	for _, ctx := range []context.Context{tenanttest.A(context.Background()), tenanttest.B(context.Background())} {
		e.must(e.az.AddMember(ctx, "olle"))
		e.must(e.az.Grant(ctx, "user:olle", authz.Owner, authz.All))
	}
	as := func(ctx context.Context) context.Context {
		return auth.WithPrincipal(ctx, &auth.Principal{Subject: "olle"})
	}
	tenanttest.Isolation(t, func(ctx context.Context) error {
		p, err := e.tr.CreateProject(as(ctx), tracker.NewProject{Key: "BE", Name: "Backend"})
		if err != nil {
			return err
		}
		g, err := e.tr.PutFieldGroup(as(ctx), tracker.FieldGroup{Name: "Finance", Restricted: true})
		if err != nil {
			return err
		}
		f, err := e.tr.CreateField(as(ctx), tracker.Field{ProjectID: p.ID, GroupID: g.ID, Name: "Cost", Kind: tracker.KindNumber})
		if err != nil {
			return err
		}
		if _, err = e.tr.CreateTask(as(ctx), tracker.NewTask{ProjectID: p.ID, TypeID: "task", Title: "T", Fields: map[string][]string{f.ID: {"5"}}}); err != nil {
			return err
		}
		second, err := e.tr.CreateTask(as(ctx), tracker.NewTask{ProjectID: p.ID, TypeID: "task", Title: "U"})
		if err != nil {
			return err
		}
		if err := e.tr.Link(as(ctx), "BE-1", tracker.LinkBlocks, second.ID); err != nil {
			return err
		}
		if err := e.tr.PutSize(as(ctx), tracker.Size{ID: "XXL", Value: 13}); err != nil {
			return err
		}
		return e.tr.SetViewPrefs(as(ctx), "list", "{}")
	}, map[string]tenanttest.Probe{
		"links": func(ctx context.Context) (bool, error) {
			l, err := e.tr.Links(as(ctx), "BE-1")
			return len(l.Links)+l.Hidden > 0, ignoreNotFound(err)
		},
		"sizes": func(ctx context.Context) (bool, error) {
			s, err := e.tr.Sizes(as(ctx)) // every tenant has the defaults; only the seeded one has XXL
			return slices.ContainsFunc(s, func(x tracker.Size) bool { return x.ID == "XXL" }), err
		},
		"view prefs": func(ctx context.Context) (bool, error) {
			p, err := e.tr.ViewPrefs(as(ctx), "list")
			return p != "", err
		},
		"field groups": func(ctx context.Context) (bool, error) {
			list, err := e.tr.FieldGroups(as(ctx))
			return len(list) > 0, err
		},
		"field values": func(ctx context.Context) (bool, error) {
			task, err := e.tr.Task(as(ctx), "BE-1")
			return len(task.Fields) > 0, ignoreNotFound(err)
		},
		"project by key": func(ctx context.Context) (bool, error) {
			_, err := e.tr.Project(as(ctx), "BE")
			return err == nil, ignoreNotFound(err)
		},
		"projects": func(ctx context.Context) (bool, error) {
			list, err := e.tr.Projects(as(ctx), true)
			return len(list) > 0, err
		},
		"boards": func(ctx context.Context) (bool, error) {
			list, err := e.tr.Boards(as(ctx))
			return len(list) > 0, err
		},
		"task by key": func(ctx context.Context) (bool, error) {
			_, err := e.tr.Task(as(ctx), "BE-1")
			return err == nil, ignoreNotFound(err)
		},
	})
}

func ignoreNotFound(err error) error {
	if errors.Is(err, tracker.ErrNotFound) {
		return nil
	}
	return err
}
