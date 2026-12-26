package authz_test

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/audit"
	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/tenant"
	"github.com/iszla/tegel/tegeltest"
)

// bearer authenticates "Bearer <subject>[:role,role]"; "app-<id>" tokens
// authenticate as an installed app.
type bearer struct{}

func (bearer) Scheme() auth.Scheme {
	return auth.Scheme{Name: "test", Type: "http", HTTPScheme: "bearer", Challenge: "Bearer"}
}

func (bearer) Authenticate(r *http.Request) (*auth.Principal, error) {
	tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return nil, nil
	}
	sub, roles, _ := strings.Cut(tok, ":")
	p := &auth.Principal{Subject: sub}
	if roles != "" {
		p.Roles = strings.Split(roles, ",")
	}
	if id, ok := strings.CutPrefix(sub, "app-"); ok {
		p.Attrs = map[string]string{authz.SubjectAttr: "app:" + id}
	}
	if id, ok := strings.CutPrefix(sub, "guest-"); ok { // a guest of retro:1 in acme (ADR-0029)
		p.Subject, p.Guest = "guest:"+id, &auth.Guest{Tenant: "acme", Resource: "retro:1"}
	}
	return p, nil
}

func tenantFromHeader(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id := r.Header.Get("X-Tenant"); id != "" {
			r = r.WithContext(tenant.With(r.Context(), id))
		}
		next.ServeHTTP(w, r)
	})
}

type change struct {
	tenant string
	users  []string
}

type env struct {
	az  *authz.Authz
	db  *db.DB
	srv *tegeltest.Server

	mu      sync.Mutex
	changes []change
}

func (e *env) changed() []change {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := e.changes
	e.changes = nil
	return out
}

func setup(t *testing.T, envVars ...string) *env {
	t.Helper()
	return setupWith(t, nil, envVars...)
}

func setupWith(t *testing.T, opts []authz.Option, envVars ...string) *env {
	t.Helper()
	e := &env{}
	app := tegeltest.New(t, tegeltest.WithEnv(envVars...))
	app.Use(tenantFromHeader)
	database := sqlite.New(app, sqlite.WithPath(t.TempDir()+"/a.db"))
	migrate.New(app, database, migrate.MustMerge(authz.Migrations))
	a := auth.New(app, bearer{})
	e.az = authz.New(app, database, opts...)
	e.db = database
	e.az.OnChange(func(_ context.Context, tenant string, users []string) {
		e.mu.Lock()
		defer e.mu.Unlock()
		e.changes = append(e.changes, change{tenant, users})
	})
	app.Routes(func(r chi.Router) {
		project := func(r *http.Request) string { return "project:" + chi.URLParam(r, "id") }
		r.With(a.Require(), e.az.Require("task.edit", project)).Post("/projects/{id}/tasks", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		})
		// A handler that checks inside its own write transaction, as kits do.
		r.With(a.Require()).Get("/can-in-tx", func(w http.ResponseWriter, r *http.Request) {
			var ok bool
			ctx := r.Context()
			err := database.Tx(ctx, func(tx *sql.Tx) error {
				if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS scratch (n INTEGER)`); err != nil {
					return err
				}
				var err error
				ok, err = e.az.Can(ctx, r.URL.Query().Get("perm"), r.URL.Query().Get("scope"))
				return err
			})
			switch {
			case err != nil:
				http.Error(w, err.Error(), http.StatusInternalServerError)
			case ok:
				_, _ = w.Write([]byte("yes"))
			default:
				_, _ = w.Write([]byte("no"))
			}
		})
		r.With(a.Require()).Get("/can", func(w http.ResponseWriter, r *http.Request) {
			ok, err := e.az.Can(r.Context(), r.URL.Query().Get("perm"), r.URL.Query().Get("scope"))
			switch {
			case err != nil:
				http.Error(w, err.Error(), http.StatusInternalServerError)
			case ok:
				_, _ = w.Write([]byte("yes"))
			default:
				_, _ = w.Write([]byte("no"))
			}
		})
	})
	e.srv = tegeltest.Start(t, app)
	return e
}

func (e *env) can(t *testing.T, tenantID, token, perm, scope string) string {
	t.Helper()
	req := e.srv.NewRequest(http.MethodGet, "/can?perm="+perm+"&scope="+scope, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Tenant", tenantID)
	return e.srv.Do(req).Body
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

var (
	acme   = tenant.With(context.Background(), "acme")
	globex = tenant.With(context.Background(), "globex")
	dev    = authz.Role{ID: "developer", Name: "Developer", Permissions: []string{"task.view", "task.edit"}}
	viewer = authz.Role{ID: "viewer", Name: "Viewer", Permissions: []string{"task.view"}}
)

func TestGrantsOnScopes(t *testing.T) {
	e := setup(t)
	must(t, e.az.PutRole(acme, dev))
	must(t, e.az.PutRole(acme, viewer))
	must(t, e.az.AddMember(acme, "anna"))
	must(t, e.az.Grant(acme, "user:anna", "developer", "project:be"))
	must(t, e.az.Grant(acme, "user:anna", "viewer", "project:infra"))

	for _, c := range []struct{ perm, scope, want string }{
		{"task.edit", "project:be", "yes"},
		{"task.view", "project:infra", "yes"},
		{"task.edit", "project:infra", "no"},
		{"task.view", "project:design", "no"},
	} {
		if got := e.can(t, "acme", "anna", c.perm, c.scope); got != c.want {
			t.Errorf("%s on %s: %q want %q", c.perm, c.scope, got, c.want)
		}
	}

	scopes, all, err := e.az.For("acme", "user:anna").Scopes(context.Background(), "task.view")
	slices.Sort(scopes)
	if err != nil || all || !slices.Equal(scopes, []string{"project:be", "project:infra"}) {
		t.Fatalf("scopes %v all=%v %v", scopes, all, err)
	}
}

func TestWholeTenantGrantAndOwner(t *testing.T) {
	e := setup(t)
	must(t, e.az.PutRole(acme, viewer))
	must(t, e.az.AddMember(acme, "anna"))
	must(t, e.az.AddMember(acme, "olle"))
	must(t, e.az.Grant(acme, "user:anna", "viewer", authz.All))
	must(t, e.az.Grant(acme, "user:olle", authz.Owner, authz.All))

	if got := e.can(t, "acme", "anna", "task.view", "project:anything"); got != "yes" {
		t.Fatalf("grant on * : %q", got)
	}
	if got := e.can(t, "acme", "olle", "project.delete", "project:be"); got != "yes" {
		t.Fatalf("owner: %q", got)
	}
	if _, all, _ := e.az.For("acme", "user:anna").Scopes(context.Background(), "task.view"); !all {
		t.Fatal("grant on * should report all")
	}
}

// authz never interprets permission strings: a role's "*" is a permission
// named "*", not every permission as for the owner.
func TestStarPermissionIsJustAName(t *testing.T) {
	e := setup(t)
	must(t, e.az.AddMember(acme, "anna"))
	must(t, e.az.PutRole(acme, authz.Role{ID: "star", Name: "Star", Permissions: []string{"*"}}))
	must(t, e.az.Grant(acme, "user:anna", "star", "project:x"))
	if got := e.can(t, "acme", "anna", "tenant.delete", "project:x"); got != "no" {
		t.Fatalf("role with permission \"*\" grants tenant.delete: %q", got)
	}
	if scopes, all, err := e.az.For("acme", "user:anna").Scopes(context.Background(), "tenant.delete"); err != nil || all || len(scopes) != 0 {
		t.Fatalf("scopes %v all=%v err=%v", scopes, all, err)
	}
	if got := e.can(t, "acme", "anna", "*", "project:x"); got != "yes" {
		t.Fatalf("permission \"*\" itself: %q", got)
	}
}

func TestMembershipIsRequired(t *testing.T) {
	e := setup(t)
	must(t, e.az.PutRole(acme, viewer))
	must(t, e.az.Grant(acme, "user:anna", "viewer", authz.All))
	if got := e.can(t, "acme", "anna", "task.view", "project:be"); got != "no" {
		t.Fatalf("non-member: %q", got)
	}
	must(t, e.az.AddMember(acme, "anna"))
	if got := e.can(t, "acme", "anna", "task.view", "project:be"); got != "yes" {
		t.Fatalf("member: %q", got)
	}
	must(t, e.az.RemoveMember(acme, "anna"))
	if got := e.can(t, "acme", "anna", "task.view", "project:be"); got != "no" {
		t.Fatalf("removed member: %q", got)
	}
}

func TestTenantsAreIsolated(t *testing.T) {
	e := setup(t)
	must(t, e.az.PutRole(acme, viewer))
	must(t, e.az.AddMember(acme, "anna"))
	must(t, e.az.Grant(acme, "user:anna", "viewer", authz.All))
	must(t, e.az.AddMember(globex, "anna"))
	if got := e.can(t, "globex", "anna", "task.view", "project:be"); got != "no" {
		t.Fatalf("acme's grant used in globex: %q", got)
	}
	if roles, _ := e.az.Roles(globex); len(roles) != 0 {
		t.Fatalf("acme's roles visible in globex: %+v", roles)
	}
}

func TestGroupsAndEveryone(t *testing.T) {
	e := setup(t)
	must(t, e.az.PutRole(acme, dev))
	must(t, e.az.PutRole(acme, viewer))
	for _, u := range []string{"anna", "bert", "cleo"} {
		must(t, e.az.AddMember(acme, u))
	}
	g, err := e.az.CreateGroup(acme, "Frontend team")
	must(t, err)
	must(t, e.az.AddToGroup(acme, g.ID, "bert"))
	must(t, e.az.Grant(acme, "group:"+g.ID, "developer", "project:design"))
	must(t, e.az.Grant(acme, authz.Everyone, "viewer", "project:public"))

	if got := e.can(t, "acme", "bert", "task.edit", "project:design"); got != "yes" {
		t.Fatalf("group grant: %q", got)
	}
	if got := e.can(t, "acme", "anna", "task.edit", "project:design"); got != "no" {
		t.Fatalf("outside group: %q", got)
	}
	if got := e.can(t, "acme", "cleo", "task.view", "project:public"); got != "yes" {
		t.Fatalf("everyone: %q", got)
	}
	if got := e.can(t, "acme", "dora", "task.view", "project:public"); got != "no" {
		t.Fatalf("non-member is not everyone: %q", got)
	}
	members, err := e.az.GroupMembers(acme, g.ID)
	if err != nil || !slices.Equal(members, []string{"bert"}) {
		t.Fatalf("members %v %v", members, err)
	}
	if err := e.az.AddToGroup(acme, g.ID, "dora"); !errors.Is(err, authz.ErrNotMember) {
		t.Fatalf("adding a non-member to a group: %v", err)
	}
	must(t, e.az.RemoveFromGroup(acme, g.ID, "bert"))
	if got := e.can(t, "acme", "bert", "task.edit", "project:design"); got != "no" {
		t.Fatalf("after leaving group: %q", got)
	}
}

func TestRenameGroup(t *testing.T) {
	e := setup(t)
	g, err := e.az.CreateGroup(acme, "Frontend")
	must(t, err)
	must(t, e.az.RenameGroup(acme, g.ID, "Backend"))
	if gs, err := e.az.Groups(acme); err != nil || len(gs) != 1 || gs[0].Name != "Backend" {
		t.Fatalf("after rename: %+v %v", gs, err)
	}
	if err := e.az.RenameGroup(acme, "grp_missing", "x"); !errors.Is(err, authz.ErrUnknownGroup) {
		t.Fatalf("renaming a missing group: %v", err)
	}
}

func TestRenameGroupStaysInTheTenant(t *testing.T) {
	e := setup(t)
	g, err := e.az.CreateGroup(globex, "Globex team")
	must(t, err)
	// With misbound placeholders, the tenant id and group id swap places.
	if err := e.az.RenameGroup(acme, "globex", g.ID); !errors.Is(err, authz.ErrUnknownGroup) {
		t.Fatalf("renaming another tenant's group: %v", err)
	}
	if err := e.az.RenameGroup(acme, g.ID, "Mine now"); !errors.Is(err, authz.ErrUnknownGroup) {
		t.Fatalf("renaming another tenant's group: %v", err)
	}
	if gs, _ := e.az.Groups(globex); len(gs) != 1 || gs[0].Name != "Globex team" {
		t.Fatalf("globex's group changed: %+v", gs)
	}
}

func TestApps(t *testing.T) {
	e := setup(t)
	must(t, e.az.PutRole(acme, viewer))
	must(t, e.az.Grant(acme, authz.Everyone, "viewer", authz.All))
	if got := e.can(t, "acme", "app-github", "task.view", "project:be"); got != "no" {
		t.Fatalf("apps are not in everyone: %q", got)
	}
	must(t, e.az.Grant(acme, "app:github", "viewer", "project:be"))
	if got := e.can(t, "acme", "app-github", "task.view", "project:be"); got != "yes" {
		t.Fatalf("app grant: %q", got)
	}
}

func TestRolesChangeAndDelete(t *testing.T) {
	e := setup(t)
	must(t, e.az.PutRole(acme, viewer))
	must(t, e.az.AddMember(acme, "anna"))
	must(t, e.az.Grant(acme, "user:anna", "viewer", "project:be"))
	if got := e.can(t, "acme", "anna", "task.edit", "project:be"); got != "no" {
		t.Fatalf("%q", got)
	}
	must(t, e.az.PutRole(acme, authz.Role{ID: "viewer", Name: "Viewer+", Permissions: []string{"task.view", "task.edit"}}))
	if got := e.can(t, "acme", "anna", "task.edit", "project:be"); got != "yes" {
		t.Fatalf("after adding permission: %q", got)
	}
	must(t, e.az.DeleteRole(acme, "viewer"))
	if got := e.can(t, "acme", "anna", "task.view", "project:be"); got != "no" {
		t.Fatalf("after deleting the role: %q", got)
	}
	if grants, _ := e.az.Grants(acme, authz.GrantFilter{Subject: "user:anna"}); len(grants) != 0 {
		t.Fatalf("grants of a deleted role remain: %+v", grants)
	}
}

func TestValidation(t *testing.T) {
	e := setup(t)
	for name, err := range map[string]error{
		"owner is built in": e.az.PutRole(acme, authz.Role{ID: authz.Owner, Permissions: []string{"x"}}),
		"bad role id":       e.az.PutRole(acme, authz.Role{ID: "Has Spaces", Permissions: []string{"x"}}),
		"empty permission":  e.az.PutRole(acme, authz.Role{ID: "r", Permissions: []string{""}}),
		"unknown role":      e.az.Grant(acme, "user:anna", "nope", authz.All),
		"bad subject":       e.az.Grant(acme, "anna", authz.Owner, authz.All),
		"empty scope":       e.az.Grant(acme, "user:anna", authz.Owner, ""),
		"delete built-in":   e.az.DeleteRole(acme, authz.Owner),
		"unknown group":     e.az.AddToGroup(acme, "grp_missing", "anna"),
	} {
		if err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestLastOwnerCannotBeRemoved(t *testing.T) {
	e := setup(t)
	must(t, e.az.AddMember(acme, "olle"))
	must(t, e.az.Grant(acme, "user:olle", authz.Owner, authz.All))
	if err := e.az.Revoke(acme, "user:olle", authz.Owner, authz.All); !errors.Is(err, authz.ErrLastOwner) {
		t.Fatalf("revoke last owner: %v", err)
	}
	if err := e.az.RemoveMember(acme, "olle"); !errors.Is(err, authz.ErrLastOwner) {
		t.Fatalf("remove last owner: %v", err)
	}
	must(t, e.az.AddMember(acme, "anna"))
	must(t, e.az.Grant(acme, "user:anna", authz.Owner, authz.All))
	must(t, e.az.RemoveMember(acme, "olle"))
	if grants, _ := e.az.Grants(acme, authz.GrantFilter{Subject: "user:olle"}); len(grants) != 0 {
		t.Fatalf("removed member keeps grants: %+v", grants)
	}
}

func TestOwnerGrantsToNonMembersDontKeepATenantOwned(t *testing.T) {
	e := setup(t)
	must(t, e.az.AddMember(acme, "olle"))
	must(t, e.az.Grant(acme, "user:olle", authz.Owner, authz.All))
	must(t, e.az.Grant(acme, "user:ghost", authz.Owner, authz.All))
	if err := e.az.Revoke(acme, "user:olle", authz.Owner, authz.All); !errors.Is(err, authz.ErrLastOwner) {
		t.Fatalf("revoke the only member owner: %v", err)
	}
	if err := e.az.RemoveMember(acme, "olle"); !errors.Is(err, authz.ErrLastOwner) {
		t.Fatalf("remove the only member owner: %v", err)
	}
	// An app is never an owner a person can act as.
	must(t, e.az.Grant(acme, "app:ci", authz.Owner, authz.All))
	if err := e.az.Revoke(acme, "user:olle", authz.Owner, authz.All); !errors.Is(err, authz.ErrLastOwner) {
		t.Fatalf("revoke the only member owner with an app owner: %v", err)
	}
}

func TestLastOwnerThroughAGroup(t *testing.T) {
	e := setup(t)
	must(t, e.az.AddMember(acme, "olle"))
	must(t, e.az.AddMember(acme, "anna"))
	g, err := e.az.CreateGroup(acme, "Admins")
	must(t, err)
	must(t, e.az.AddToGroup(acme, g.ID, "olle"))
	must(t, e.az.Grant(acme, "group:"+g.ID, authz.Owner, authz.All))

	if err := e.az.RemoveFromGroup(acme, g.ID, "olle"); !errors.Is(err, authz.ErrLastOwner) {
		t.Fatalf("remove the last member of the owner group: %v", err)
	}
	if err := e.az.RemoveMember(acme, "olle"); !errors.Is(err, authz.ErrLastOwner) {
		t.Fatalf("remove the owner group's only member from the tenant: %v", err)
	}
	if err := e.az.DeleteGroup(acme, g.ID); !errors.Is(err, authz.ErrLastOwner) {
		t.Fatalf("delete the owner group: %v", err)
	}
	if got := e.can(t, "acme", "olle", "anything", "*"); got != "yes" {
		t.Fatalf("olle after refused removals: %q", got)
	}
	// With another owner, the group may go.
	must(t, e.az.AddToGroup(acme, g.ID, "anna"))
	must(t, e.az.RemoveFromGroup(acme, g.ID, "olle"))
	must(t, e.az.RemoveMember(acme, "olle"))
}

func TestLastOwnerThroughEveryone(t *testing.T) {
	e := setup(t)
	must(t, e.az.AddMember(acme, "olle"))
	must(t, e.az.Grant(acme, authz.Everyone, authz.Owner, authz.All))
	if err := e.az.RemoveMember(acme, "olle"); !errors.Is(err, authz.ErrLastOwner) {
		t.Fatalf("remove the only member when everyone owns: %v", err)
	}
	if err := e.az.Revoke(acme, authz.Everyone, authz.Owner, authz.All); !errors.Is(err, authz.ErrLastOwner) {
		t.Fatalf("revoke everyone's ownership: %v", err)
	}
}

func TestTenantsWithoutOwnerCanStillChange(t *testing.T) {
	e := setup(t)
	must(t, e.az.AddMember(acme, "anna"))
	g, err := e.az.CreateGroup(acme, "Team")
	must(t, err)
	must(t, e.az.AddToGroup(acme, g.ID, "anna"))
	must(t, e.az.RemoveFromGroup(acme, g.ID, "anna"))
	must(t, e.az.DeleteGroup(acme, g.ID))
	must(t, e.az.RemoveMember(acme, "anna"))
}

func TestBootstrapOwnerOncePerTenant(t *testing.T) {
	e := setup(t, "TEGEL_AUTHZ_BOOTSTRAP_ROLE=admin", "TEGEL_AUTHZ_BOOTSTRAP_TENANTS=acme,globex,initech")
	if got := e.can(t, "acme", "root:admin", "anything", "project:be"); got != "yes" {
		t.Fatalf("first admin in acme: %q", got)
	}
	if got := e.can(t, "acme", "sam:admin", "anything", "project:be"); got != "no" {
		t.Fatalf("second admin in acme: %q", got)
	}
	if got := e.can(t, "globex", "sam:admin", "anything", "project:be"); got != "yes" {
		t.Fatalf("first admin in globex: %q", got)
	}
	if got := e.can(t, "initech", "dora", "anything", "project:be"); got != "no" {
		t.Fatalf("non-admin: %q", got)
	}
	if ok, _ := e.az.IsMember(acme, "root"); !ok {
		t.Fatal("bootstrapped owner is not a member")
	}
}

// The bootstrap writes, so it runs as the request starts: a first check
// inside the handler's own transaction must not wait for itself (SQLite
// allows one writer).
func TestBootstrapBeforeTheHandlersTransaction(t *testing.T) {
	e := setup(t, "TEGEL_AUTHZ_BOOTSTRAP_ROLE=admin", "TEGEL_AUTHZ_BOOTSTRAP_TENANTS=acme")
	req := e.srv.NewRequest(http.MethodGet, "/can-in-tx?perm=anything&scope=project:be", nil)
	req.Header.Set("Authorization", "Bearer root:admin")
	req.Header.Set("X-Tenant", "acme")
	start := time.Now()
	if res := e.srv.Do(req); res.Body != "yes" || time.Since(start) > time.Second {
		t.Fatalf("%d %q after %s", res.Status, res.Body, time.Since(start))
	}
}

func TestBootstrapRoleOption(t *testing.T) {
	e := setupWith(t, []authz.Option{authz.WithBootstrapRole("admin")}, "TEGEL_AUTHZ_BOOTSTRAP_TENANTS=acme")
	if got := e.can(t, "acme", "root:admin", "anything", "project:be"); got != "yes" {
		t.Fatalf("option: %q", got)
	}
	e = setupWith(t, []authz.Option{authz.WithBootstrapRole("admin")}, "TEGEL_AUTHZ_BOOTSTRAP_ROLE=boss")
	if got := e.can(t, "acme", "root:admin", "anything", "project:be"); got != "no" {
		t.Fatalf("env doesn't override the option: %q", got)
	}
}

// An admin of one tenant must not become the owner of the next tenant
// they visit: only listed tenants bootstrap, by default the single-mode
// tenant "default".
func TestBootstrapOnlyInListedTenants(t *testing.T) {
	e := setup(t, "TEGEL_AUTHZ_BOOTSTRAP_ROLE=admin")
	if got := e.can(t, "acme", "root:admin", "anything", "project:be"); got != "no" {
		t.Fatalf("unlisted tenant: %q", got)
	}
	if got := e.can(t, "default", "root:admin", "anything", "project:be"); got != "yes" {
		t.Fatalf("default tenant: %q", got)
	}
}

func TestGrantOwnerCommand(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) error {
		app := tegeltest.New(t, tegeltest.WithCoreOptions(core.WithArgs(args)))
		d := sqlite.New(app, sqlite.WithPath(dir+"/a.db"))
		migrate.New(app, d, migrate.MustMerge(authz.Migrations))
		authz.New(app, d)
		return app.RunContext(context.Background())
	}
	if err := run("authz", "grant-owner", "acme"); err == nil {
		t.Fatal("missing user must fail")
	}
	if err := run("authz", "grant-owner", "acme", "usr_1"); err != nil {
		t.Fatal(err)
	}
	app := tegeltest.New(t)
	d := sqlite.New(app, sqlite.WithPath(dir+"/a.db"))
	migrate.New(app, d, migrate.MustMerge(authz.Migrations))
	az := authz.New(app, d)
	tegeltest.Start(t, app)
	ctx := tenant.With(context.Background(), "acme")
	if ok, _ := az.IsMember(ctx, "usr_1"); !ok {
		t.Fatal("owner is not a member")
	}
	grants, err := az.Grants(ctx, authz.GrantFilter{Subject: "user:usr_1"})
	if err != nil || len(grants) != 1 || grants[0].Role != authz.Owner || grants[0].Scope != "*" {
		t.Fatalf("grants %+v %v", grants, err)
	}
}

// A typo in grant-owner's tenant must fail, not write rows for a tenant no
// request resolves to.
func TestGrantOwnerCommandRejectsUnknownTenants(t *testing.T) {
	dir := t.TempDir()
	run := func(env []string, withTenants bool, args ...string) error {
		app := tegeltest.New(t, tegeltest.WithEnv(env...), tegeltest.WithCoreOptions(core.WithArgs(args)))
		d := sqlite.New(app, sqlite.WithPath(dir+"/a.db"))
		migrate.New(app, d, migrate.MustMerge(authz.Migrations))
		var opts []authz.Option
		if withTenants {
			opts = append(opts, authz.WithTenants(tenant.New(app)))
		}
		authz.New(app, d, opts...)
		return app.RunContext(context.Background())
	}
	if err := run(nil, false, "authz", "grant-owner", "Acme Corp!", "anna"); err == nil || !strings.Contains(err.Error(), "Acme Corp!") {
		t.Fatalf("invalid tenant id: %v", err)
	}
	pathMode := []string{"TEGEL_TENANT_MODE=path", "TEGEL_TENANT_TENANTS=acme,beta"}
	if err := run(pathMode, true, "authz", "grant-owner", "acme-corp", "anna"); err == nil || !strings.Contains(err.Error(), "acme, beta") {
		t.Fatalf("unknown tenant: %v", err)
	}
	if err := run(pathMode, true, "authz", "grant-owner", "beta", "anna"); err != nil {
		t.Fatalf("configured tenant: %v", err)
	}
}

func TestNoBootstrapWithoutConfig(t *testing.T) {
	e := setup(t)
	if got := e.can(t, "acme", "root:admin", "anything", "project:be"); got != "no" {
		t.Fatalf("%q", got)
	}
}

func TestRequireMiddleware(t *testing.T) {
	e := setup(t)
	must(t, e.az.PutRole(acme, dev))
	must(t, e.az.AddMember(acme, "anna"))
	must(t, e.az.Grant(acme, "user:anna", "developer", "project:be"))
	post := func(tenantID, token, project string) int {
		req := e.srv.NewRequest(http.MethodPost, "/projects/"+project+"/tasks", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		if tenantID != "" {
			req.Header.Set("X-Tenant", tenantID)
		}
		return e.srv.Do(req).Status
	}
	if s := post("acme", "anna", "be"); s != http.StatusNoContent {
		t.Fatalf("allowed: %d", s)
	}
	if s := post("acme", "anna", "infra"); s != http.StatusForbidden {
		t.Fatalf("denied: %d", s)
	}
	if s := post("", "anna", "be"); s != http.StatusInternalServerError {
		t.Fatalf("no tenant must fail closed: %d", s)
	}
}

func TestChecksWithoutTenantFailClosed(t *testing.T) {
	e := setup(t)
	ctx := auth.WithPrincipal(context.Background(), &auth.Principal{Subject: "anna"})
	if ok, err := e.az.Can(ctx, "task.view", "project:be"); ok || !errors.Is(err, authz.ErrNoTenant) {
		t.Fatalf("%v %v", ok, err)
	}
	if ok, err := e.az.Can(tenant.With(context.Background(), "acme"), "task.view", "project:be"); ok || err != nil {
		t.Fatalf("anonymous: %v %v", ok, err)
	}
}

func TestOnChange(t *testing.T) {
	e := setup(t)
	must(t, e.az.PutRole(acme, viewer))
	e.changed()
	must(t, e.az.AddMember(acme, "anna"))
	must(t, e.az.Grant(acme, "user:anna", "viewer", "project:be"))
	g, _ := e.az.CreateGroup(acme, "Ops")
	must(t, e.az.AddToGroup(acme, g.ID, "anna"))
	must(t, e.az.Grant(acme, "group:"+g.ID, "viewer", "project:ops"))
	must(t, e.az.Grant(acme, authz.Everyone, "viewer", "project:pub"))
	must(t, e.az.PutRole(acme, viewer))
	got := e.changed()
	want := []change{
		{"acme", []string{"anna"}}, // member added
		{"acme", []string{"anna"}}, // user grant
		{"acme", []string{"anna"}}, // joined group
		{"acme", []string{"anna"}}, // group grant: its members
		{"acme", nil},              // everyone: all users
		{"acme", nil},              // role changed: all users
	}
	if len(got) != len(want) {
		t.Fatalf("changes %+v", got)
	}
	for i := range want {
		if got[i].tenant != want[i].tenant || !slices.Equal(got[i].users, want[i].users) {
			t.Fatalf("change %d: %+v want %+v", i, got[i], want[i])
		}
	}
	// A failed change reports nothing.
	_ = e.az.Grant(acme, "user:anna", "missing", authz.All)
	if c := e.changed(); len(c) != 0 {
		t.Fatalf("failed change reported: %+v", c)
	}
}

func TestChangesAreAudited(t *testing.T) {
	app := tegeltest.New(t)
	database := sqlite.New(app, sqlite.WithPath(t.TempDir()+"/a.db"))
	migrate.New(app, database, migrate.MustMerge(audit.Migrations, authz.Migrations))
	log := audit.New(app, database)
	az := authz.New(app, database, authz.WithAudit(log))
	tegeltest.Start(t, app)
	must(t, az.AddMember(acme, "anna"))
	must(t, az.Grant(acme, "user:anna", authz.Owner, authz.All))
	p, err := log.List(context.Background(), audit.Filter{Tenant: "acme"})
	if err != nil || len(p.Events) != 2 || p.Events[0].Action != "authz.granted" || p.Events[0].Target != "user:anna" ||
		p.Events[0].Data["role"] != authz.Owner || p.Events[1].Action != "authz.member.added" {
		t.Fatalf("%+v %v", p.Events, err)
	}
}

func TestAuditRecordsTheActor(t *testing.T) {
	app := tegeltest.New(t)
	database := sqlite.New(app, sqlite.WithPath(t.TempDir()+"/a.db"))
	migrate.New(app, database, migrate.MustMerge(audit.Migrations, authz.Migrations))
	log := audit.New(app, database) // no WithActor, as services wire it
	az := authz.New(app, database, authz.WithAudit(log))
	tegeltest.Start(t, app)

	must(t, az.AddMember(acme, "anna")) // a command or job: no principal
	olle := auth.WithPrincipal(acme, &auth.Principal{Subject: "olle"})
	must(t, az.Grant(olle, "user:anna", authz.Owner, authz.All))
	ci := auth.WithPrincipal(acme, &auth.Principal{Subject: "x", Attrs: map[string]string{authz.SubjectAttr: "app:ci"}})
	must(t, az.Revoke(ci, "user:anna", authz.Owner, authz.All+"x"))

	p, err := log.List(context.Background(), audit.Filter{Tenant: "acme"})
	if err != nil || len(p.Events) != 3 {
		t.Fatalf("%+v %v", p.Events, err)
	}
	for i, want := range []string{"app:ci", "user:olle", "system"} {
		if got := p.Events[i].Actor; got != want {
			t.Errorf("%s: actor %q, want %q", p.Events[i].Action, got, want)
		}
	}
	if byOlle, _ := log.List(context.Background(), audit.Filter{Tenant: "acme", Actor: "user:olle"}); len(byOlle.Events) != 1 {
		t.Fatalf("changes by olle: %+v", byOlle.Events)
	}
}

// With auto_join_tenants, whoever signs in becomes an ordinary member the
// first time they use a listed tenant.
func TestAutoJoinOnce(t *testing.T) {
	e := setup(t, "TEGEL_AUTHZ_AUTO_JOIN_TENANTS=acme")
	must(t, e.az.PutRole(acme, viewer))
	must(t, e.az.Grant(acme, authz.Everyone, "viewer", "project:public"))
	e.changed()

	if got := e.can(t, "acme", "anna", "task.view", "project:public"); got != "yes" {
		t.Fatalf("first request: %q", got)
	}
	if got := e.changed(); len(got) != 1 || got[0].tenant != "acme" || !slices.Equal(got[0].users, []string{"anna"}) {
		t.Fatalf("changes: %+v", got)
	}
	if got := e.can(t, "acme", "anna", "task.edit", "project:public"); got != "no" {
		t.Fatalf("joined with more than membership: %q", got)
	}
	if got := e.changed(); got != nil {
		t.Fatalf("joined twice: %+v", got)
	}

	// Removing a member sticks: only the first visit joins.
	must(t, e.az.RemoveMember(acme, "anna"))
	if got := e.can(t, "acme", "anna", "task.view", "project:public"); got != "no" {
		t.Fatalf("removed member joined again: %q", got)
	}

	if got := e.can(t, "globex", "anna", "task.view", "project:public"); got != "no" {
		t.Fatalf("a tenant not listed: %q", got)
	}
	if ok, _ := e.az.IsMember(globex, "anna"); ok {
		t.Fatal("joined a tenant that isn't listed")
	}
	// Installed apps aren't users.
	e.can(t, "acme", "app-ci", "task.view", "project:public")
	if members, _ := e.az.Members(acme); len(members) != 0 {
		t.Fatalf("members: %v", members)
	}
}

// Checking someone's permissions must not make them a member.
func TestAutoJoinNeedsTheUsersOwnRequest(t *testing.T) {
	e := setup(t, "TEGEL_AUTHZ_AUTO_JOIN_TENANTS=acme")
	if _, err := e.az.For("acme", "user:bert").Can(context.Background(), "task.view", "project:x"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := e.az.IsMember(acme, "bert"); ok {
		t.Fatal("bert joined without signing in")
	}
}

func TestNoAutoJoinByDefault(t *testing.T) {
	e := setup(t)
	e.can(t, "default", "anna", "task.view", "project:x")
	if ok, _ := e.az.IsMember(tenant.With(context.Background(), "default"), "anna"); ok {
		t.Fatal("joined without auto_join_tenants")
	}
}

// A guest is nobody in authz: never a member, never the owner, no grants,
// not even those given to everyone (ADR-0029).
func TestGuestsGetNothing(t *testing.T) {
	e := setup(t, "TEGEL_AUTHZ_BOOTSTRAP_ROLE=admin", "TEGEL_AUTHZ_BOOTSTRAP_TENANTS=acme", "TEGEL_AUTHZ_AUTO_JOIN_TENANTS=acme")
	must(t, e.az.PutRole(acme, viewer))
	must(t, e.az.Grant(acme, authz.Everyone, "viewer", "project:public"))
	// The request reaches authz's middleware (where joining and the owner
	// bootstrap happen) and is then refused by auth.
	if got := e.can(t, "acme", "guest-v:admin", "task.view", "project:public"); got == "yes" {
		t.Fatalf("guest: %q", got)
	}
	if members, _ := e.az.Members(acme); len(members) != 0 {
		t.Fatalf("a guest joined or was made the owner: %v", members)
	}
	if got := e.can(t, "acme", "root:admin", "anything", "project:be"); got != "yes" {
		t.Fatalf("the first member is still the owner: %q", got)
	}
	g := auth.NewGuest("acme", "retro:1", "Viktor", time.Hour)
	if got := authz.SubjectOf(g); got != g.Subject || !strings.HasPrefix(got, "guest:") {
		t.Fatalf("SubjectOf(guest) = %q", got)
	}
	if ok, err := e.az.For("acme", authz.SubjectOf(g)).Can(context.Background(), "task.view", "project:public"); err != nil || ok {
		t.Fatalf("a guest got a grant to everyone: %v %v", ok, err)
	}
	if err := e.az.Grant(acme, g.Subject, "viewer", "project:public"); !errors.Is(err, authz.ErrInvalid) {
		t.Fatalf("granting a guest: %v", err)
	}
}

// live asks for the principal of a stream, whatever ctx has.
func TestScopesOfAnotherPrincipal(t *testing.T) {
	e := setup(t)
	acme := tenant.With(t.Context(), "acme")
	if err := e.az.PutRole(acme, authz.Role{ID: "viewer", Name: "Viewer", Permissions: []string{"task.view"}}); err != nil {
		t.Fatal(err)
	}
	if err := e.az.AddMember(acme, "anna"); err != nil {
		t.Fatal(err)
	}
	for subject, scope := range map[string]string{"user:anna": "project:a", "app:ci": authz.All} {
		if err := e.az.Grant(acme, subject, "viewer", scope); err != nil {
			t.Fatal(err)
		}
	}
	scopes, all, err := e.az.ScopesOf(acme, &auth.Principal{Subject: "anna"}, "task.view")
	if err != nil || all || !slices.Equal(scopes, []string{"project:a"}) {
		t.Errorf("anna: %v %v %v", scopes, all, err)
	}
	ci := &auth.Principal{Subject: "x", Attrs: map[string]string{auth.SubjectAttr: "app:ci"}}
	if _, all, err := e.az.ScopesOf(acme, ci, "task.view"); err != nil || !all {
		t.Errorf("ci: %v %v", all, err)
	}
}
