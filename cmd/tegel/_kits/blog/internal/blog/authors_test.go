package blog

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/tenant"
)

func TestRoleFromPrincipal(t *testing.T) {
	for roles, want := range map[string]Role{
		"admin":       Editor,
		"blog-editor": Editor,
		"blog-writer": Writer,
		"viewer":      NoRole,
		"":            NoRole,
	} {
		p := &auth.Principal{Subject: "usr_1", Roles: []string{roles}}
		if got := roleOf(p); got != want {
			t.Errorf("%q: got %v want %v", roles, got, want)
		}
	}
	if roleOf(nil) != NoRole {
		t.Fatal("anonymous")
	}
}

// members is a fake Members: tenant to user IDs; nil fails every check.
type members map[string][]string

func (m members) IsMember(ctx context.Context, user string) (bool, error) {
	if m == nil {
		return false, errors.New("members unavailable")
	}
	return slices.Contains(m[tenant.From(ctx)], user), nil
}

type tenantList []string

func (l tenantList) All() []string { return l }

func roleIn(a Authors, tenantID string, p *auth.Principal) Role {
	_, role, _ := a.Current(tenant.With(auth.WithPrincipal(context.Background(), p), tenantID))
	return role
}

func TestRolesCountOnlyInTenantsTheUserBelongsTo(t *testing.T) {
	anna := &auth.Principal{Subject: "usr_anna", Roles: []string{"blog-editor"}}
	two := tenantList{"acme", "beta"}
	a := userAuthors{tenants: two, members: members{"acme": {"usr_anna"}}}
	if got := roleIn(a, "acme", anna); got != Editor {
		t.Fatalf("anna in acme: got %v want Editor", got)
	}
	if got := roleIn(a, "beta", anna); got != NoRole {
		t.Fatalf("anna, acme's editor, has role %v in beta", got)
	}
	if got := roleIn(userAuthors{tenants: two, members: members(nil)}, "acme", anna); got != NoRole {
		t.Fatalf("a failing membership check gave role %v", got)
	}
	if got := roleIn(userAuthors{tenants: two}, "acme", anna); got != NoRole {
		t.Fatalf("no membership check with several tenants gave role %v", got)
	}
}

func TestRolesNeedNoMembershipWithOneTenant(t *testing.T) {
	anna := &auth.Principal{Subject: "usr_anna", Roles: []string{"blog-writer"}}
	a := userAuthors{tenants: tenantList{"default"}, members: members{}}
	if got := roleIn(a, "default", anna); got != Writer {
		t.Fatalf("single tenant: got %v want Writer", got)
	}
}

// A signed-in user without a blog role is still signed in: the API answers
// 403, not 401, which the editor would take for "sign in again".
func TestSignedInWithoutRoleIsSignedIn(t *testing.T) {
	viewer := &auth.Principal{Subject: "usr_v", Roles: []string{"viewer"}}
	anna := &auth.Principal{Subject: "usr_anna", Roles: []string{"blog-editor"}}
	two := userAuthors{tenants: tenantList{"acme", "beta"}, members: members{"acme": {"usr_anna"}}}
	for name, c := range map[string]struct {
		a userAuthors
		p *auth.Principal
		t string
	}{
		"no role":    {userAuthors{tenants: tenantList{"default"}}, viewer, "default"},
		"not member": {two, anna, "beta"},
	} {
		got, role, ok := c.a.Current(tenant.With(auth.WithPrincipal(context.Background(), c.p), c.t))
		if !ok || role != NoRole || got.ID != c.p.Subject {
			t.Errorf("%s: got %+v %v ok=%v, want signed in with NoRole", name, got, role, ok)
		}
	}
	if _, _, ok := two.Current(tenant.With(context.Background(), "acme")); ok {
		t.Error("anonymous is signed in")
	}
}

type directory map[string]string

func (d directory) People(_ context.Context, ids []string) (map[string]auth.Person, error) {
	if d == nil {
		return nil, errors.New("users unavailable")
	}
	out := map[string]auth.Person{}
	for _, id := range ids {
		if n, ok := d[id]; ok {
			out[id] = auth.Person{ID: id, Name: n}
		}
	}
	return out, nil
}

func (directory) SearchPeople(context.Context, string, int) ([]auth.Person, error) { return nil, nil }
func (directory) SignInURL() string                                                { return "" }

func TestUserAuthorsNames(t *testing.T) {
	got, err := UserAuthors(directory{"u1": "Anna"}, nil, nil).Get(context.Background(), []string{"u1", "gone"})
	if err != nil || len(got) != 1 || got["u1"] != (Author{ID: "u1", Name: "Anna"}) {
		t.Fatalf("got %+v, %v", got, err)
	}
	if _, err := UserAuthors(directory(nil), nil, nil).Get(context.Background(), []string{"u1"}); err == nil {
		t.Fatal("a failing lookup must be reported")
	}
}
