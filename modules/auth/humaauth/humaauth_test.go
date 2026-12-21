package humaauth_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/auth/humaauth"
	"github.com/iszla/tegel/modules/openapi"
	"github.com/iszla/tegel/tegeltest"
)

type out struct {
	Body struct {
		Name string `json:"name"`
	}
}

func handler(ctx context.Context, _ *struct{}) (*out, error) {
	o := &out{}
	if p, ok := auth.From(ctx); ok {
		o.Body.Name = p.Name
	}
	return o, nil
}

func setup(t *testing.T) (*tegeltest.Server, *openapi.API) {
	t.Helper()
	app := tegeltest.New(t)
	a := auth.New(app,
		auth.Bearer("bearer", func(_ context.Context, tok string) (*auth.Principal, error) {
			switch tok {
			case "admin":
				return &auth.Principal{Subject: "1", Name: "anna", Roles: []string{"admin"}}, nil
			case "user":
				return &auth.Principal{Subject: "2", Name: "bert", Roles: []string{"user"}}, nil
			case "guest":
				return auth.NewGuest("acme", "retro:7", "Viktor", time.Hour), nil
			}
			return nil, auth.ErrInvalidCredentials
		}),
		auth.Basic("basic", func(context.Context, string, string) (*auth.Principal, error) {
			return nil, auth.ErrInvalidCredentials
		}),
	)
	api := openapi.New(app)
	sec := humaauth.Install(api, a)
	huma.Register(api, huma.Operation{Method: http.MethodGet, Path: "/api/public"}, handler)
	huma.Register(api, sec.Protect(huma.Operation{Method: http.MethodGet, Path: "/api/me"}), handler)
	huma.Register(api, sec.Protect(huma.Operation{Method: http.MethodGet, Path: "/api/admin"}, auth.Roles("admin")), handler)
	huma.Register(api, sec.Protect(huma.Operation{Method: http.MethodGet, Path: "/api/bearer-only"}, auth.Schemes("bearer")), handler)
	huma.Register(api, sec.Protect(huma.Operation{Method: http.MethodGet, Path: "/api/retro"}, auth.Guests()), handler)
	return tegeltest.Start(t, app), api
}

func call(srv *tegeltest.Server, path, token string) tegeltest.Response {
	req := srv.NewRequest(http.MethodGet, path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return srv.Do(req)
}

func TestProtectedOperations(t *testing.T) {
	srv, _ := setup(t)
	cases := []struct {
		path, token string
		want        int
	}{
		{"/api/public", "", 200},
		{"/api/me", "", 401},
		{"/api/me", "user", 200},
		{"/api/admin", "user", 403},
		{"/api/admin", "admin", 200},
		{"/api/bearer-only", "user", 200},
	}
	for _, c := range cases {
		res := call(srv, c.path, c.token)
		if res.Status != c.want {
			t.Errorf("%s as %q: %d %s", c.path, c.token, res.Status, res.Body)
		}
		if c.want >= 400 && res.Header.Get("Content-Type") != "application/problem+json" {
			t.Errorf("%s: not a problem: %v", c.path, res.Header)
		}
	}
	if res := call(srv, "/api/me", ""); strings.Join(res.Header.Values("WWW-Authenticate"), "|") != `Bearer|Basic realm="basic", charset="UTF-8"` {
		t.Errorf("challenges %v", res.Header.Values("WWW-Authenticate"))
	}
	if res := call(srv, "/api/bearer-only", ""); strings.Join(res.Header.Values("WWW-Authenticate"), "|") != "Bearer" {
		t.Errorf("challenges %v", res.Header.Values("WWW-Authenticate"))
	}
}

func TestSpecDocumentsSecuritySchemes(t *testing.T) {
	_, api := setup(t)
	spec := api.OpenAPI()
	schemes := spec.Components.SecuritySchemes
	if schemes["bearer"] == nil || schemes["bearer"].Scheme != "bearer" || schemes["basic"] == nil || schemes["basic"].Scheme != "basic" {
		t.Fatalf("schemes %+v", schemes)
	}
	me := spec.Paths["/api/me"].Get
	if len(me.Security) != 2 || me.Responses["401"] == nil {
		t.Fatalf("me security %+v responses %v", me.Security, me.Responses)
	}
	admin := spec.Paths["/api/admin"].Get
	if admin.Responses["403"] == nil || !strings.Contains(admin.Description, "admin") {
		t.Fatalf("admin %+v", admin)
	}
	if only := spec.Paths["/api/bearer-only"].Get; len(only.Security) != 1 {
		t.Fatalf("bearer-only %+v", only.Security)
	}
	if pub := spec.Paths["/api/public"].Get; len(pub.Security) != 0 {
		t.Fatalf("public %+v", pub.Security)
	}
}

func TestGuestsOnlyWhereLetIn(t *testing.T) {
	srv, _ := setup(t)
	if res := call(srv, "/api/me", "guest"); res.Status != http.StatusForbidden {
		t.Fatalf("plain Protect: %+v", res)
	}
	if res := call(srv, "/api/retro", "guest"); res.Status != http.StatusOK || !strings.Contains(res.Body, "Viktor") {
		t.Fatalf("Protect with Guests: %+v", res)
	}
}
