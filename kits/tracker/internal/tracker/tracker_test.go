package tracker_test

import (
	"context"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/kits/tracker/internal/tracker"
	"github.com/iszla/tegel/kits/tracker/internal/workspace"
	"github.com/iszla/tegel/kits/tracker/locales"
	"github.com/iszla/tegel/kits/tracker/migrations"
	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/i18n"
	"github.com/iszla/tegel/modules/inbox"
	"github.com/iszla/tegel/modules/jobs"
	"github.com/iszla/tegel/modules/keyring"
	"github.com/iszla/tegel/modules/live"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/storage"
	"github.com/iszla/tegel/modules/tenant"
	"github.com/iszla/tegel/modules/webhooks"
	"github.com/iszla/tegel/tegeltest"
)

type env struct {
	srv *tegeltest.Server
	t   testing.TB
	db  *db.DB
	ws  *workspace.Workspace
	tr  *tracker.Tracker
	az  *authz.Authz
	ib  *inbox.Inbox
	// tokens issues app tokens.
	tokens *auth.Tokens
}

// startOption adds to the wiring of a test env.
type startOption func(app *core.App, ws *workspace.Deps, deps *tracker.Deps)

// withHooks wires webhooks (the env needs a keyring key).
func withHooks(opts ...jobs.QueueOption) startOption {
	return func(app *core.App, ws *workspace.Deps, deps *tracker.Deps) {
		deps.Webhooks = webhooks.New(app, ws.DB, jobs.New(app, jobs.WithStore(jobs.NewSQLStore(ws.DB))), keyring.New(app), webhooks.AuthzAccess(ws.Authz, tracker.PermWebhooks), webhooks.WithQueueOptions(opts...))
	}
}

// fakePeople are the service's users, by id.
type fakePeople map[string]string

func (f fakePeople) People(_ context.Context, ids []string) (map[string]auth.Person, error) {
	out := map[string]auth.Person{}
	for _, id := range ids {
		if n, ok := f[id]; ok {
			out[id] = auth.Person{ID: id, Name: n}
		}
	}
	return out, nil
}

// SearchPeople finds everyone whose name contains q: users, not members of
// a company.
func (f fakePeople) SearchPeople(_ context.Context, q string, limit int) ([]auth.Person, error) {
	out := []auth.Person{}
	for _, id := range slices.Sorted(maps.Keys(f)) {
		if len(out) < limit && strings.Contains(strings.ToLower(f[id]), strings.ToLower(q)) {
			out = append(out, auth.Person{ID: id, Name: f[id]})
		}
	}
	return out, nil
}

func (fakePeople) SignInURL() string { return "/auth/login" }

func start(t testing.TB) *env {
	t.Helper()
	dir := t.TempDir()
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_PATH="+filepath.Join(dir, "tracker.db"), "TEGEL_STORAGE_ROOT="+filepath.Join(dir, "data")))
	return startWith(t, app, sqlite.New(app))
}

func startWith(t testing.TB, app *core.App, d *db.DB, opts ...startOption) *env {
	t.Helper()
	migrate.New(app, d, migrations.FS)
	az := authz.New(app, d)
	l := live.New(app, d, live.Grants(az))
	az.OnChange(l.Invalidate)
	ib := inbox.New(app, d, az, inbox.WithLive(l))
	files := storage.New(app).Dir("attachments")
	tokens := auth.NewTokens(app, d)
	parts := workspace.Deps{DB: d, Authz: az, Live: l, Inbox: ib, Tenants: tenant.New(app), Texts: i18n.New(app, locales.FS), People: fakePeople{"olle": "Olle", "anna": "Anna", "bert": "Bert"}}
	deps := tracker.Deps{Attachments: files, Tokens: tokens}
	for _, o := range opts {
		o(app, &parts, &deps)
	}
	deps.Workspace = workspace.New(app, parts)
	tr := tracker.New(app, deps)
	srv := tegeltest.Start(t, app)
	e := &env{srv: srv, t: t, ws: deps.Workspace, tr: tr, az: az, db: d, ib: ib, tokens: tokens}
	// olle owns acme; anna and bert are members.
	e.must(az.AddMember(e.in("acme"), "olle"))
	e.must(az.Grant(e.in("acme"), "user:olle", authz.Owner, authz.All))
	e.must(az.AddMember(e.in("acme"), "anna"))
	e.must(az.AddMember(e.in("acme"), "bert"))
	return e
}

func (e *env) must(err error) {
	e.t.Helper()
	if err != nil {
		e.t.Fatal(err)
	}
}

// in is a context in tenant id without a caller.
func (e *env) in(id string) context.Context { return tenant.With(context.Background(), id) }

// as is a context for user in acme.
func (e *env) as(user string) context.Context { return e.asIn("acme", user) }

func (e *env) asIn(tenantID, user string) context.Context {
	return auth.WithPrincipal(e.in(tenantID), &auth.Principal{Subject: user})
}

func TestNewNeedsAWorkspace(t *testing.T) {
	app := tegeltest.New(t)
	tracker.New(app, tracker.Deps{})
	if err := app.Err(); err == nil || !strings.Contains(err.Error(), "Deps.Workspace") {
		t.Fatalf("New without a workspace: %v", err)
	}
}

func TestDefaultsPerTenant(t *testing.T) {
	e := start(t)
	types, err := e.tr.Types(e.as("anna"))
	if err != nil || len(types) != 5 || types[0].ID != "initiative" || types[0].Level != 1 || !types[0].Planning || types[4].Level != 4 {
		t.Fatalf("types %+v %v", types, err)
	}
	statuses, err := e.tr.Statuses(e.as("anna"))
	if err != nil || len(statuses) != 4 || statuses[2].Category != tracker.Blocked {
		t.Fatalf("statuses %+v %v", statuses, err)
	}
	roles, _ := e.az.Roles(e.in("acme"))
	if len(roles) != 4 {
		t.Fatalf("roles %+v", roles)
	}
	if other, _ := e.tr.Types(e.asIn("globex", "anna")); len(other) != 5 {
		t.Fatalf("globex types %+v", other)
	}
}

func TestCreateProject(t *testing.T) {
	e := start(t)
	if _, err := e.tr.CreateProject(e.as("anna"), tracker.NewProject{Key: "BE", Name: "Backend"}); !errors.Is(err, tracker.ErrForbidden) {
		t.Fatalf("member creates project: %v", err)
	}
	for _, key := range []string{"B", "1BE", "TOOLONGKEY1", "B-E"} {
		if _, err := e.tr.CreateProject(e.as("olle"), tracker.NewProject{Key: key, Name: "x"}); !errors.Is(err, tracker.ErrInvalid) {
			t.Fatalf("key %q: %v", key, err)
		}
	}
	be, err := e.tr.CreateProject(e.as("olle"), tracker.NewProject{Key: "be", Name: "Backend"})
	if err != nil || be.Key != "BE" {
		t.Fatalf("%+v %v", be, err)
	}
	if _, err := e.tr.CreateProject(e.as("olle"), tracker.NewProject{Key: "BE", Name: "Again"}); !errors.Is(err, tracker.ErrConflict) {
		t.Fatalf("duplicate key: %v", err)
	}
	// Public: every member can view and edit; the creator leads it.
	if ok, _ := e.az.Can(e.as("anna"), tracker.PermEdit, "project:"+be.ID); !ok {
		t.Fatal("member can't edit a public project")
	}
	if ok, _ := e.az.Can(e.as("olle"), tracker.PermManage, "project:"+be.ID); !ok {
		t.Fatal("creator doesn't lead")
	}
}

// A project whose roles can't be granted isn't created: no orphan only
// the owner sees, and its key stays free.
func TestCreateProjectWithoutItsRolesCreatesNothing(t *testing.T) {
	e := start(t)
	_, err := e.tr.Types(e.as("olle")) // the tenant's default roles
	e.must(err)
	roles, err := e.az.Roles(e.in("acme"))
	e.must(err)
	for _, missing := range []string{"tracker-lead", "tracker-member"} {
		e.must(e.az.DeleteRole(e.in("acme"), missing))
		if _, err := e.tr.CreateProject(e.as("olle"), tracker.NewProject{Key: "OPS", Name: "Ops"}); !errors.Is(err, tracker.ErrInvalid) {
			t.Fatalf("without %s: %v", missing, err)
		}
		if _, err := e.tr.Project(e.as("olle"), "OPS"); !errors.Is(err, tracker.ErrNotFound) {
			t.Fatalf("without %s, the project exists: %v", missing, err)
		}
		for _, r := range roles {
			if r.ID == missing {
				e.must(e.az.PutRole(e.in("acme"), r))
			}
		}
	}
	grants, err := e.az.Grants(e.in("acme"), authz.GrantFilter{})
	e.must(err)
	for _, g := range grants {
		if g.Scope != authz.All {
			t.Fatalf("grant left behind: %+v", g)
		}
	}
	ops, err := e.tr.CreateProject(e.as("olle"), tracker.NewProject{Key: "OPS", Name: "Ops"})
	e.must(err)
	if ok, _ := e.az.Can(e.as("anna"), tracker.PermEdit, "project:"+ops.ID); !ok {
		t.Fatal("public project isn't public")
	}
}

func TestPrivateProjectsAreHidden(t *testing.T) {
	e := start(t)
	sec, err := e.tr.CreateProject(e.as("olle"), tracker.NewProject{Key: "SEC", Name: "Security", Private: true})
	e.must(err)
	_, err = e.tr.CreateProject(e.as("olle"), tracker.NewProject{Key: "PUB", Name: "Public"})
	e.must(err)

	list, err := e.tr.Projects(e.as("anna"), false)
	if err != nil || len(list) != 1 || list[0].Key != "PUB" {
		t.Fatalf("anna sees %+v %v", list, err)
	}
	if _, err := e.tr.Project(e.as("anna"), "SEC"); !errors.Is(err, tracker.ErrNotFound) {
		t.Fatalf("private project by key: %v", err)
	}
	e.must(e.az.Grant(e.in("acme"), "user:anna", "tracker-viewer", "project:"+sec.ID))
	if p, err := e.tr.Project(e.as("anna"), "sec"); err != nil || p.ID != sec.ID || !p.Private {
		t.Fatalf("after grant: %+v %v", p, err)
	}
	if list, _ := e.tr.Projects(e.as("olle"), false); len(list) != 2 {
		t.Fatalf("owner sees %+v", list)
	}
	if list, _ := e.tr.Projects(e.asIn("acme", "stranger"), false); len(list) != 0 {
		t.Fatalf("non-member sees %+v", list)
	}
}

func TestProjectKeysAreReservedForever(t *testing.T) {
	e := start(t)
	be, err := e.tr.CreateProject(e.as("olle"), tracker.NewProject{Key: "BE", Name: "Backend"})
	e.must(err)
	e.must(e.tr.RenameProjectKey(e.as("olle"), be.ID, "API"))
	if p, err := e.tr.Project(e.as("anna"), "BE"); err != nil || p.Key != "API" {
		t.Fatalf("old key: %+v %v", p, err)
	}
	if _, err := e.tr.CreateProject(e.as("olle"), tracker.NewProject{Key: "BE", Name: "New"}); !errors.Is(err, tracker.ErrConflict) {
		t.Fatalf("reusing an old key: %v", err)
	}
	other, err := e.tr.CreateProject(e.as("olle"), tracker.NewProject{Key: "FE", Name: "Frontend"})
	e.must(err)
	if err := e.tr.RenameProjectKey(e.as("olle"), other.ID, "BE"); !errors.Is(err, tracker.ErrConflict) {
		t.Fatalf("taking another project's old key: %v", err)
	}
	e.must(e.tr.RenameProjectKey(e.as("olle"), be.ID, "BE")) // its own old key
	e.must(e.tr.RenameProject(e.as("olle"), be.ID, " The back end "))
	if p, err := e.tr.Project(e.as("anna"), "BE"); err != nil || p.Name != "The back end" {
		t.Fatalf("%+v %v", p, err)
	}
	for _, name := range []string{" ", strings.Repeat("x", 101)} {
		if err := e.tr.RenameProject(e.as("olle"), be.ID, name); !errors.Is(err, tracker.ErrInvalid) {
			t.Fatalf("%q: %v", name, err)
		}
	}
	if err := e.tr.RenameProject(e.as("anna"), be.ID, "Mine"); !errors.Is(err, tracker.ErrForbidden) {
		t.Fatalf("%v", err)
	}
	if err := e.tr.RenameProjectKey(e.as("anna"), be.ID, "X1"); !errors.Is(err, tracker.ErrForbidden) {
		t.Fatalf("member renames: %v", err)
	}
}

// corrupt runs raw SQL, to simulate drift.
func (e *env) corrupt(t testing.TB, query string) {
	t.Helper()
	if _, err := e.db.ExecContext(context.Background(), query); err != nil {
		t.Fatal(err)
	}
}

type published struct{ Topic, Scope, Payload string }

// published returns the live events written so far, oldest first.
func (e *env) published(t *testing.T) []published {
	t.Helper()
	rows, err := e.db.QueryContext(context.Background(), `SELECT topic, scope, payload FROM tegel_live_events ORDER BY tenant_id, seq`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []published
	for rows.Next() {
		var p published
		if err := rows.Scan(&p.Topic, &p.Scope, &p.Payload); err != nil {
			t.Fatal(err)
		}
		out = append(out, p)
	}
	return out
}
