package workspace_test

import (
	"context"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/kits/customers/internal/workspace"
	"github.com/iszla/tegel/kits/customers/migrations"
	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/i18n"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/tenant"
	"github.com/iszla/tegel/modules/tenant/tenanttest"
	"github.com/iszla/tegel/tegeltest"
)

// people are the service's users, id → name.
type people map[string]string

func (p people) People(_ context.Context, ids []string) (map[string]auth.Person, error) {
	out := map[string]auth.Person{}
	for _, id := range ids {
		if n, ok := p[id]; ok {
			out[id] = auth.Person{ID: id, Name: n}
		}
	}
	return out, nil
}

func (p people) SearchPeople(_ context.Context, q string, limit int) ([]auth.Person, error) {
	var out []auth.Person
	for _, id := range slices.Sorted(maps.Keys(p)) {
		if len(out) < limit && strings.Contains(strings.ToLower(p[id]), strings.ToLower(q)) {
			out = append(out, auth.Person{ID: id, Name: p[id]})
		}
	}
	return out, nil
}

func (people) SignInURL() string { return "" }

type env struct {
	t  testing.TB
	db *db.DB
	az *authz.Authz
	tr *i18n.I18n
	ws *workspace.Workspace
}

// call enters the company as the API does, then runs fn.
func (e *env) enter(ctx context.Context) {
	e.t.Helper()
	if err := e.ws.Enter(ctx); err != nil {
		e.t.Fatal(err)
	}
}

// as is user in a company.
func as(company, user string) context.Context {
	return auth.WithPrincipal(tenant.With(context.Background(), company), &auth.Principal{Subject: user})
}

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// startOn starts a service with the companies a and b, where olle owns
// both and anna works in a.
func startOn(t testing.TB, app *core.App, d *db.DB, kits ...func(*workspace.Workspace)) *env {
	t.Helper()
	migrate.New(app, d, migrations.FS)
	e := &env{t: t, db: d, az: authz.New(app, d)}
	e.tr = i18n.New(app, fstest.MapFS{"en.yaml": {Data: []byte("hello: Hello")}, "sv.yaml": {Data: []byte("hello: Hej")}})
	e.ws = workspace.New(app, workspace.Deps{
		DB: d, Authz: e.az, Tenants: tenant.New(app), Texts: e.tr,
		People: people{"olle": "Olle", "anna": "Anna", "bert": "Bert Ek"},
	})
	for _, k := range kits {
		k(e.ws)
	}
	tegeltest.Start(t, app)
	for _, company := range []string{tenanttest.TenantA, tenanttest.TenantB} {
		ctx := tenant.With(context.Background(), company)
		must(t, e.az.AddMember(ctx, "olle"))
		must(t, e.az.Grant(ctx, "user:olle", authz.Owner, authz.All))
	}
	e.enter(as(tenanttest.TenantA, "olle"))
	must(t, e.ws.SetMember(as(tenanttest.TenantA, "olle"), "anna", workspace.Staff))
	return e
}

func start(t testing.TB, kits ...func(*workspace.Workspace)) *env {
	t.Helper()
	app := tegeltest.New(t, tegeltest.WithEnv(
		"TEGEL_DB_PATH="+filepath.Join(t.TempDir(), "test.db"),
		"TEGEL_TENANT_MODE=path", "TEGEL_TENANT_TENANTS="+tenanttest.TenantA+","+tenanttest.TenantB))
	return startOn(t, app, sqlite.New(app), kits...)
}

func TestLanguageIsThePersonsThenTheCompanys(t *testing.T) {
	e := start(t)
	olle, anna := as(tenanttest.TenantA, "olle"), as(tenanttest.TenantA, "anna")
	must(t, e.ws.SetCompany(olle, " Lindö Fönster AB ", "sv"))
	if c, err := e.ws.Company(anna); err != nil || c.Name != "Lindö Fönster AB" || c.Language != "sv" {
		t.Fatalf("%+v %v", c, err)
	}
	if got := e.tr.For(anna).T("hello"); got != "Hej" {
		t.Fatalf("the company's language: %s", got)
	}
	must(t, e.ws.SetChoices(anna, workspace.Choices{Language: "en", Theme: "dark"}))
	if got := e.tr.For(anna).T("hello"); got != "Hello" {
		t.Fatalf("her own choice: %s", got)
	}
	if got := e.tr.For(olle).T("hello"); got != "Hej" {
		t.Fatalf("somebody else's choice changed his: %s", got)
	}
	if got := e.tr.For(as(tenanttest.TenantB, "anna")).T("hello"); got != "Hello" {
		t.Fatalf("another company's language: %s", got)
	}
	if got := e.tr.For(context.Background()).T("hello"); got != "Hello" {
		t.Fatalf("without a company: %s", got)
	}
}

func TestRefusedSettings(t *testing.T) {
	e := start(t)
	olle, anna := as(tenanttest.TenantA, "olle"), as(tenanttest.TenantA, "anna")
	for name, tc := range map[string]struct{ got, want error }{
		"staff changes the company": {e.ws.SetCompany(anna, "X", ""), workspace.ErrForbidden},
		"staff sets a role":         {e.ws.SetMember(anna, "anna", workspace.Owner), workspace.ErrForbidden},
		"staff removes a member":    {e.ws.RemoveMember(anna, "olle"), workspace.ErrForbidden},
		"empty name":                {e.ws.SetCompany(olle, "  ", ""), workspace.ErrInvalid},
		"unknown language":          {e.ws.SetCompany(olle, "X", "de"), workspace.ErrInvalid},
		"unknown chosen language":   {e.ws.SetChoices(anna, workspace.Choices{Language: "de"}), workspace.ErrInvalid},
		"unknown theme":             {e.ws.SetChoices(anna, workspace.Choices{Theme: "pink"}), workspace.ErrInvalid},
		"unknown role":              {e.ws.SetMember(olle, "anna", "king"), workspace.ErrInvalid},
		"unknown user":              {e.ws.SetMember(olle, "ghost", workspace.Staff), workspace.ErrInvalid},
		"last owner's role":         {e.ws.SetMember(olle, "olle", workspace.Staff), workspace.ErrConflict},
		"last owner leaves":         {e.ws.RemoveMember(olle, "olle"), workspace.ErrConflict},
	} {
		if !errors.Is(tc.got, tc.want) {
			t.Errorf("%s: %v", name, tc.got)
		}
	}
	if _, err := e.ws.FindUsers(anna, "bert"); !errors.Is(err, workspace.ErrForbidden) {
		t.Errorf("staff searches users: %v", err)
	}
	// A refused change of the last owner leaves their roles as they were.
	grants, err := e.az.Grants(olle, authz.GrantFilter{Subject: "user:olle"})
	must(t, err)
	if len(grants) != 1 || grants[0].Role != authz.Owner {
		t.Errorf("olle's roles: %v", grants)
	}
}

func TestMembers(t *testing.T) {
	e := start(t)
	olle := as(tenanttest.TenantA, "olle")
	must(t, e.ws.SetMember(olle, "bert", workspace.Accountant))
	must(t, e.ws.SetMember(olle, "anna", workspace.Owner))
	got, err := e.ws.Members(as(tenanttest.TenantA, "anna"))
	must(t, err)
	want := []workspace.Member{{ID: "anna", Name: "Anna", Role: "owner"}, {ID: "bert", Name: "Bert Ek", Role: "accountant"}, {ID: "olle", Name: "Olle", Role: "owner"}}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v", got)
	}
	must(t, e.ws.RemoveMember(olle, "bert"))
	if err := e.ws.Enter(as(tenanttest.TenantA, "bert")); err == nil {
		t.Fatal("a removed member got in")
	}
}

// One company must not be able to list another's people.
func TestFindUsersNeedsAWholeNameWithSeveralCompanies(t *testing.T) {
	e := start(t)
	olle := as(tenanttest.TenantA, "olle")
	for q, want := range map[string]int{"bert": 0, "bert ek": 1, "Anna": 0 /* a member already */, "": 0} {
		if got, err := e.ws.FindUsers(olle, q); err != nil || len(got) != want {
			t.Errorf("%q: %v %v", q, got, err)
		}
	}
}

func TestCompaniesAreTheCallersOwn(t *testing.T) {
	e := start(t)
	names := func(user string) string {
		cs, err := e.ws.Companies(as(tenanttest.TenantA, user))
		must(t, err)
		var ids []string
		for _, c := range cs {
			ids = append(ids, c.ID)
		}
		return strings.Join(ids, ",")
	}
	if got := names("olle"); got != tenanttest.TenantA+","+tenanttest.TenantB {
		t.Errorf("olle: %s", got)
	}
	if got := names("anna"); got != tenanttest.TenantA {
		t.Errorf("anna: %s", got)
	}
}

func source(kind, perm string, err error) workspace.Source {
	return workspace.Source{Kind: kind, Perm: perm, Find: func(_ context.Context, q string, _ int) ([]workspace.Hit, error) {
		return []workspace.Hit{{Title: q, Path: kind + "/1"}}, err
	}}
}

func TestSearchAsksOnlyWhatTheCallerMaySee(t *testing.T) {
	e := start(t, func(ws *workspace.Workspace) {
		ws.Allow(workspace.Staff, "deals.view", "customers.view")
		ws.Allow(workspace.Accountant, "customers.view")
		ws.Search(source("customer", "customers.view", nil))
		ws.Search(source("broken", "customers.view", errors.New("boom")))
		ws.Search(source("deal", "deals.view", nil))
	})
	must(t, e.ws.SetMember(as(tenanttest.TenantA, "olle"), "bert", workspace.Accountant))
	for user, want := range map[string]string{"olle": "customer,deal", "anna": "customer,deal", "bert": "customer"} {
		groups, err := e.ws.Find(as(tenanttest.TenantA, user), " ab ")
		must(t, err)
		var kinds []string
		for _, g := range groups {
			kinds = append(kinds, g.Kind)
			if g.Hits[0].Title != "ab" {
				t.Errorf("asked for %q", g.Hits[0].Title)
			}
		}
		if got := strings.Join(kinds, ","); got != want {
			t.Errorf("%s: %s", user, got)
		}
	}
	if groups, err := e.ws.Find(as(tenanttest.TenantA, "olle"), "a"); err != nil || groups != nil {
		t.Errorf("one letter: %v %v", groups, err)
	}
}

// Adding a kit gives existing companies its permissions, and never gives
// back one that an owner has taken away.
func TestKitsAddedLaterGiveTheirPermissionsOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	run := func(perms ...string) (*env, []string) {
		app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_PATH="+path, "TEGEL_TENANT_MODE=path", "TEGEL_TENANT_TENANTS="+tenanttest.TenantA+","+tenanttest.TenantB))
		e := startOn(t, app, sqlite.New(app), func(ws *workspace.Workspace) { ws.Allow(workspace.Staff, perms...) })
		roles, err := e.az.Roles(as(tenanttest.TenantA, "olle"))
		must(t, err)
		i := slices.IndexFunc(roles, func(r authz.Role) bool { return r.ID == workspace.Staff })
		return e, slices.Sorted(slices.Values(roles[i].Permissions))
	}
	e, got := run("a.view", "a.edit")
	if !slices.Equal(got, []string{"a.edit", "a.view"}) {
		t.Fatalf("got %v", got)
	}
	must(t, e.az.PutRole(as(tenanttest.TenantA, "olle"), authz.Role{ID: workspace.Staff, Name: "Crew", Permissions: []string{"a.view"}}))
	if _, got = run("a.view", "a.edit", "b.view"); !slices.Equal(got, []string{"a.view", "b.view"}) {
		t.Fatalf("after adding a kit: %v", got)
	}
}

func TestTenantIsolation(t *testing.T) {
	e := start(t)
	tenanttest.Schema(t, e.db, "workspace_companies", "workspace_people", "workspace_role_permissions")
	tenanttest.Isolation(t, func(ctx context.Context) error {
		ctx = auth.WithPrincipal(ctx, &auth.Principal{Subject: "olle"})
		return errors.Join(e.ws.SetCompany(ctx, "A", "sv"), e.ws.SetChoices(ctx, workspace.Choices{Language: "sv", Theme: "dark"}))
	}, map[string]tenanttest.Probe{
		"company": func(ctx context.Context) (bool, error) {
			c, err := e.ws.Company(ctx)
			return c.Name != "", err
		},
		"choices": func(ctx context.Context) (bool, error) {
			c, err := e.ws.Choices(auth.WithPrincipal(ctx, &auth.Principal{Subject: "olle"}))
			return c.Theme != "", err
		},
	})
}

// What only owners may do is still told to their screens, and changes
// nothing about the owner role.
func TestOwnersOnlyPermission(t *testing.T) {
	e := start(t, func(ws *workspace.Workspace) {
		ws.Allow(workspace.Owner, "a.erase")
		ws.Allow(workspace.Staff, "a.view")
	})
	olle, anna := as(tenanttest.TenantA, "olle"), as(tenanttest.TenantA, "anna")
	for user, want := range map[context.Context][]string{olle: {"a.erase", "a.view", workspace.PermAdmin}, anna: {"a.view"}} {
		if got, err := e.ws.Permissions(user); err != nil || !slices.Equal(got, want) {
			t.Errorf("%v, want %v (%v)", got, want, err)
		}
	}
	roles, err := e.az.Roles(olle)
	must(t, err)
	for _, r := range roles {
		if r.ID == workspace.Owner && slices.Contains(r.Permissions, "a.erase") {
			t.Errorf("the owner role was written: %+v", r)
		}
	}
}

// What is made while somebody is away, such as a reminder, is in their
// language and goes to the address they gave.
func TestPerson(t *testing.T) {
	e := start(t)
	anna := as(tenanttest.TenantA, "anna")
	must(t, e.ws.SetChoices(anna, workspace.Choices{Language: "sv", Email: "anna@a.example"}))
	p, err := e.ws.Person(as(tenanttest.TenantA, "olle"), "anna")
	if err != nil || p.Name != "Anna" || p.Email != "anna@a.example" || p.Texts.T("hello") != "Hej" {
		t.Fatalf("%+v %v", p, err)
	}
	if p, err := e.ws.Person(as(tenanttest.TenantB, "olle"), "anna"); err != nil || p.Email != "" {
		t.Fatalf("another company's address: %+v %v", p, err)
	}
	if err := e.ws.SetChoices(anna, workspace.Choices{Email: "Anna <a@b.example>"}); !errors.Is(err, workspace.ErrInvalid) {
		t.Fatal(err)
	}
}
