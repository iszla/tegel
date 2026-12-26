package tenant_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/modules/tenant"
	"github.com/iszla/tegel/tegeltest"
)

// serve wires the resolver plus two routes: /whoami behind Required, and
// /open without it, and returns the started server.
func serve(t *testing.T, opts ...tegeltest.Option) (*tenant.Resolver, *tegeltest.Server) {
	t.Helper()
	app := tegeltest.New(t, opts...)
	res := tenant.New(app)
	app.Routes(func(r chi.Router) {
		r.With(tenant.Required).Get("/whoami", func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(tenant.From(r.Context()) + " " + tenant.Prefix(r.Context())))
		})
		r.Get("/open", func(w http.ResponseWriter, r *http.Request) {
			id, ok := tenant.Lookup(r.Context())
			if !ok {
				id = "none"
			}
			_, _ = w.Write([]byte(id))
		})
	})
	return res, tegeltest.Start(t, app)
}

func get(t *testing.T, srv *tegeltest.Server, host, path string) tegeltest.Response {
	t.Helper()
	req := srv.NewRequest(http.MethodGet, path, nil)
	if host != "" {
		req.Host = host
	}
	return srv.Do(req)
}

func TestModeIsToldToOthers(t *testing.T) {
	if r, _ := serve(t); r.Mode() != tenant.Single {
		t.Errorf("mode %q", r.Mode())
	}
	r, _ := serve(t, tegeltest.WithEnv("TEGEL_TENANT_MODE=path", "TEGEL_TENANT_TENANTS=acme"))
	if r.Mode() != tenant.Path {
		t.Errorf("mode %q", r.Mode())
	}
}

func TestSingleModeByDefault(t *testing.T) {
	res, srv := serve(t)
	r := srv.Get("/whoami")
	if r.Status != http.StatusOK || r.Body != "default " {
		t.Fatalf("got %d %q", r.Status, r.Body)
	}
	if got := res.All(); !slices.Equal(got, []string{"default"}) {
		t.Fatalf("All() = %v", got)
	}
}

func TestSingleModeNamedTenant(t *testing.T) {
	_, srv := serve(t, tegeltest.WithConfig("tenant:\n  default: main\n"))
	if r := srv.Get("/whoami"); r.Body != "main " {
		t.Fatalf("got %q", r.Body)
	}
}

func TestHostMode(t *testing.T) {
	res, srv := serve(t, tegeltest.WithConfig(`
tenant:
  mode: host
  hosts:
    blog.acme.test: acme
    beta.test: beta
`))
	if r := get(t, srv, "Blog.Acme.test:8443", "/whoami"); r.Status != http.StatusOK || r.Body != "acme " {
		t.Fatalf("acme: %d %q", r.Status, r.Body)
	}
	if r := get(t, srv, "beta.test", "/whoami"); r.Body != "beta " {
		t.Fatalf("beta: %q", r.Body)
	}
	r := get(t, srv, "unknown.test", "/whoami")
	if r.Status != http.StatusNotFound || !strings.Contains(r.Header.Get("Content-Type"), "problem+json") {
		t.Fatalf("unknown host: %d %s", r.Status, r.Header.Get("Content-Type"))
	}
	if r := get(t, srv, "unknown.test", "/open"); r.Status != http.StatusOK || r.Body != "none" {
		t.Fatalf("routes without Required must still work: %d %q", r.Status, r.Body)
	}
	if got := res.All(); !slices.Equal(got, []string{"acme", "beta"}) {
		t.Fatalf("All() = %v", got)
	}
}

func TestHostModeFromEnv(t *testing.T) {
	_, srv := serve(t, tegeltest.WithEnv("TEGEL_TENANT_MODE=host", "TEGEL_TENANT_HOSTS=a.test=alpha,b.test=beta"))
	if r := get(t, srv, "b.test", "/whoami"); r.Body != "beta " {
		t.Fatalf("got %d %q", r.Status, r.Body)
	}
}

func TestPathMode(t *testing.T) {
	_, srv := serve(t, tegeltest.WithConfig("tenant:\n  mode: path\n  tenants: [acme, beta]\n"))
	if r := srv.Get("/acme/whoami"); r.Status != http.StatusOK || r.Body != "acme /acme" {
		t.Fatalf("acme: %d %q", r.Status, r.Body)
	}
	if r := srv.Get("/beta/open"); r.Body != "beta" {
		t.Fatalf("beta: %q", r.Body)
	}
	if r := srv.Get("/whoami"); r.Status != http.StatusNotFound {
		t.Fatalf("no tenant segment: %d", r.Status)
	}
	if r := srv.Get("/nope/whoami"); r.Status != http.StatusNotFound {
		t.Fatalf("unknown tenant: %d", r.Status)
	}
	if r := srv.Get("/open"); r.Body != "none" {
		t.Fatalf("routes without a tenant must still work: %q", r.Body)
	}
}

func TestInvalidConfigFailsStart(t *testing.T) {
	cases := map[string]string{
		"unknown mode":    "tenant:\n  mode: cookie\n",
		"bad default":     "tenant:\n  default: Not_Valid\n",
		"host mode empty": "tenant:\n  mode: host\n",
		"bad host tenant": "tenant:\n  mode: host\n  hosts: {a.test: 'A B'}\n",
		"path mode empty": "tenant:\n  mode: path\n",
		"bad path tenant": "tenant:\n  mode: path\n  tenants: ['x/y']\n",
	}
	for name, cfg := range cases {
		t.Run(name, func(t *testing.T) {
			app := tegeltest.New(t, tegeltest.WithConfig(cfg))
			tenant.New(app)
			if err := app.Err(); err == nil || !strings.Contains(err.Error(), "tenant") {
				t.Fatalf("want a tenant config error, got %v", err)
			}
		})
	}
}

func TestCheckID(t *testing.T) {
	for _, id := range []string{"acme", "a", "acme-2", strings.Repeat("a", 63)} {
		if err := tenant.CheckID(id); err != nil {
			t.Errorf("%q: %v", id, err)
		}
	}
	for _, id := range []string{"", "Acme", "acme corp", "-acme", "a/b", strings.Repeat("a", 64)} {
		if err := tenant.CheckID(id); err == nil {
			t.Errorf("%q accepted", id)
		}
	}
}

func TestContextHelpers(t *testing.T) {
	ctx := context.Background()
	if _, ok := tenant.Lookup(ctx); ok {
		t.Fatal("empty context has no tenant")
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("From must panic without a tenant: a query without one could read every tenant's rows")
			}
		}()
		tenant.From(ctx)
	}()
	ctx = tenant.With(ctx, "acme")
	if tenant.From(ctx) != "acme" || tenant.Prefix(ctx) != "" {
		t.Fatalf("With: %q %q", tenant.From(ctx), tenant.Prefix(ctx))
	}
}

func TestBase(t *testing.T) {
	for want, env := range map[string][]string{
		"":               nil,
		"/acme":          {"TEGEL_TENANT_MODE=path", "TEGEL_TENANT_TENANTS=acme,beta"},
		"//acme.example": {"TEGEL_TENANT_MODE=host", "TEGEL_TENANT_HOSTS=www.acme.example=acme,Acme.example=acme,beta.example=beta"},
	} {
		if got := tenant.New(tegeltest.New(t, tegeltest.WithEnv(env...))).Base("acme"); got != want {
			t.Errorf("%v: %q", env, got)
		}
	}
}
