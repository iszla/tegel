package mcp_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/mcp"
	"github.com/iszla/tegel/modules/mcp/mcptest"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/tenant"
	"github.com/iszla/tegel/tegeltest"
)

type env struct {
	t   *testing.T
	srv *tegeltest.Server
	mcp *mcp.Server
	tok *auth.Tokens
	now time.Time
}

var errForbidden = errors.New("not allowed")

type findIn struct {
	Text string `json:"text" jsonschema:"what to look for"`
	Kind string `json:"kind,omitempty" enum:"cake,bread" jsonschema:"only this kind"`
}

type found struct {
	Who, Tenant, At string
	Text            string `json:"text,omitempty"`
}

func start(t *testing.T) *env {
	t.Helper()
	e := &env{t: t, now: time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)}
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_TENANT_MODE=path", "TEGEL_TENANT_TENANTS=bakery,other"))
	db := sqlite.New(app, sqlite.WithPath(t.TempDir()+"/a.db"))
	migrate.New(app, db, migrate.MustMerge(auth.Migrations))
	tenant.New(app)
	e.tok = auth.NewTokens(app, db, auth.WithTokenClock(func() time.Time { return e.now }))
	a := auth.New(app, e.tok)
	e.mcp = mcp.New(app, e.tok, mcp.WithClock(func() time.Time { return e.now }))
	e.mcp.Explain("Cakes are sold by weight.")
	e.mcp.Allow(func(ctx context.Context, perm string) (bool, error) {
		p, _ := auth.From(ctx)
		return perm == "" || slices.Contains(p.Roles, perm), nil
	})
	e.mcp.Errors(func(_ context.Context, err error) (string, bool) {
		return "You may not do that.", errors.Is(err, errForbidden)
	})
	mcp.Add(e.mcp, mcp.Tool{Name: "cakes_find", Title: "Find cakes", Description: "Finds cakes by name."}, func(ctx context.Context, in findIn) (found, error) {
		p, _ := auth.From(ctx)
		switch in.Text {
		case "secret":
			return found{}, errForbidden
		case "broken":
			return found{}, errors.New("sql: the password is hunter2")
		case "panic":
			panic("oh no")
		}
		return found{Who: p.Subject, Tenant: tenant.From(ctx), At: mcp.Origin(ctx), Text: in.Text}, nil
	})
	mcp.Add(e.mcp, mcp.Tool{Name: "cakes_bake", Title: "Bake", Description: "Bakes one.", Writes: true, Perm: "baker"}, func(context.Context, struct{}) (string, error) { return "baked", nil })
	mcp.Add(e.mcp, mcp.Tool{Name: "cakes_eat", Title: "Eat", Description: "Eats one.", Destroys: true}, func(context.Context, struct{}) (string, error) { return "gone", nil })
	app.Routes(func(r chi.Router) {
		r.With(a.Require()).Get("/api/cakes", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("all of them")) })
	})
	e.srv = tegeltest.Start(t, app)
	return e
}

func (e *env) ctx(user string, roles ...string) context.Context {
	return auth.WithPrincipal(tenant.With(e.t.Context(), "bakery"), &auth.Principal{Subject: user, Name: "Anna", Roles: roles, Scheme: "session"})
}

func (e *env) key(ctx context.Context, in mcp.NewKey) string {
	e.t.Helper()
	key, _, err := e.mcp.Issue(ctx, in)
	if err != nil {
		e.t.Fatal(err)
	}
	return key
}

func (e *env) session(key string) *mcptest.Assistant {
	e.t.Helper()
	a, err := mcptest.Connect(e.t, e.srv, "/bakery", key)
	if err != nil {
		e.t.Fatal(err)
	}
	return a
}

func TestToolsRunAsWhoeverMadeTheKey(t *testing.T) {
	e := start(t)
	s := e.session(e.key(e.ctx("anna", "baker"), mcp.NewKey{Name: "Claude", Writes: true}))
	if in := s.Instructions(); !strings.Contains(in, "Cakes are sold by weight.") {
		t.Fatalf("instructions: %q", in)
	}
	if got := strings.Join(s.Tools(), " "); got != "cakes_bake cakes_eat cakes_find" {
		t.Fatalf("tools: %s", got)
	}
	if got, err := s.Try("cakes_find", map[string]any{"text": "carrot", "kind": "cake"}); err != nil || got != `{"Who":"anna","Tenant":"bakery","At":"`+strings.TrimSuffix(e.srv.NewRequest("GET", "/", nil).URL.String(), "/")+`","text":"carrot"}` {
		t.Fatalf("%v %s", err, got)
	}
	if got, err := s.Try("cakes_bake", nil); err != nil || got != "baked" {
		t.Fatalf("%v %s", err, got)
	}
}

func TestDescribesTheTools(t *testing.T) {
	e := start(t)
	for _, tool := range e.session(e.key(e.ctx("anna", "baker"), mcp.NewKey{Name: "Claude", Writes: true})).List() {
		a := tool.Annotations
		if tool.Title == "" || a.ReadOnlyHint != (tool.Name == "cakes_find") || a.DestructiveHint == nil || *a.DestructiveHint != (tool.Name == "cakes_eat") || *a.OpenWorldHint {
			t.Errorf("%s: %+v", tool.Name, a)
		}
		if tool.Name == "cakes_find" {
			if got := fmt.Sprint(tool.InputSchema); !strings.Contains(got, "enum:[cake bread]") || !strings.Contains(got, "what to look for") || !strings.Contains(got, "required:[text]") {
				t.Errorf("%s", got)
			}
		}
	}
}

func TestErrorsTellWhatTheyMayTell(t *testing.T) {
	e := start(t)
	s := e.session(e.key(e.ctx("anna"), mcp.NewKey{Name: "Claude", Writes: true}))
	for _, c := range []struct{ text, want string }{{"secret", "You may not do that."}, {"broken", "internal error"}, {"panic", "internal error"}} {
		if _, err := s.Try("cakes_find", map[string]any{"text": c.text}); err == nil || err.Error() != c.want {
			t.Errorf("%s: %v", c.text, err)
		}
	}
	if _, err := s.Try("cakes_find", map[string]any{"text": "x", "kind": "pie"}); err == nil || !strings.Contains(err.Error(), "pie") {
		t.Errorf("enum: %v", err)
	}
}

func TestLeavesOutWhatTheyMayNotDo(t *testing.T) {
	e := start(t)
	// Olle isn't a baker.
	s := e.session(e.key(e.ctx("olle"), mcp.NewKey{Name: "Claude", Writes: true}))
	if got := strings.Join(s.Tools(), " "); got != "cakes_eat cakes_find" {
		t.Fatalf("tools: %s", got)
	}
	if got, err := s.Try("cakes_bake", nil); err == nil {
		t.Fatalf("baked: %s", got)
	}
	// A key that only reads.
	s = e.session(e.key(e.ctx("anna", "baker"), mcp.NewKey{Name: "Claude"}))
	if got := strings.Join(s.Tools(), " "); got != "cakes_find" {
		t.Fatalf("tools: %s", got)
	}
	for _, name := range []string{"cakes_bake", "cakes_eat"} {
		if got, err := s.Try(name, nil); err == nil {
			t.Fatalf("%s: %s", name, got)
		}
	}
}

func TestKeysOpenNothingElse(t *testing.T) {
	e := start(t)
	ctx := e.ctx("anna")
	key := e.key(ctx, mcp.NewKey{Name: "Claude", Writes: true})
	get := func(path, token string) int {
		req := e.srv.NewRequest("GET", path, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		return e.srv.Do(req).Status
	}
	if got := get("/bakery/api/cakes", key); got != http.StatusForbidden {
		t.Fatalf("the API answers an assistant's key: %d", got)
	}
	// Another kind of token isn't one, and works where it did.
	other, _, err := e.tok.Issue(ctx, auth.TokenSpec{Principal: auth.Principal{Subject: "anna"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := get("/bakery/api/cakes", other); got != http.StatusOK {
		t.Fatalf("%d", got)
	}
	for name, c := range map[string]struct{ tenant, key string }{"another token": {"bakery", other}, "none": {"bakery", ""}, "wrong": {"bakery", "tok_x"}, "another company": {"other", key}} {
		if _, err := mcptest.Connect(t, e.srv, "/"+c.tenant, c.key); err == nil {
			t.Errorf("%s: connected", name)
		}
	}
	res := e.srv.Do(e.srv.NewRequest("POST", "/bakery/mcp", strings.NewReader("{}")))
	if res.Status != http.StatusUnauthorized || !strings.HasPrefix(res.Header.Get("WWW-Authenticate"), "Bearer") {
		t.Fatalf("%d %v", res.Status, res.Header)
	}
}

func TestKeysAreListedAndTakenBack(t *testing.T) {
	e := start(t)
	anna, olle := e.ctx("anna"), e.ctx("olle")
	if _, _, err := e.tok.Issue(anna, auth.TokenSpec{Principal: auth.Principal{Subject: "anna"}, Label: "a script"}); err != nil {
		t.Fatal(err)
	}
	key := e.key(anna, mcp.NewKey{Name: " Claude ", Expires: e.now.Add(24 * time.Hour)})
	e.key(olle, mcp.NewKey{Name: "Other", Writes: true})
	keys, err := e.mcp.Keys(anna)
	if err != nil || len(keys) != 1 || keys[0].Name != "Claude" || keys[0].Writes || !keys[0].Expires.Equal(e.now.Add(24*time.Hour)) || !keys[0].Used.IsZero() {
		t.Fatalf("%+v, %v", keys, err)
	}
	s := e.session(key)
	if keys, _ = e.mcp.Keys(anna); keys[0].Used.IsZero() {
		t.Fatal("it doesn't say that it was used")
	}
	// Olle can't take back Anna's.
	if err := e.mcp.Revoke(olle, keys[0].ID); !errors.Is(err, mcp.ErrNoKey) {
		t.Fatal(err)
	}
	if err := e.mcp.Revoke(anna, keys[0].ID); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Try("cakes_find", map[string]any{"text": "x"}); err == nil {
		t.Fatalf("still works: %s", got)
	}
	for name, in := range map[string]mcp.NewKey{"no name": {Name: " "}, "long": {Name: strings.Repeat("x", 101)}, "past": {Name: "x", Expires: e.now.Add(-time.Hour)}} {
		if _, _, err := e.mcp.Issue(anna, in); !errors.Is(err, mcp.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// An assistant can't make keys for others.
	for _, ctx := range []context.Context{t.Context(), auth.WithPrincipal(anna, &auth.Principal{Subject: "anna", Attrs: map[string]string{"mcp": "write"}})} {
		if _, _, err := e.mcp.Issue(ctx, mcp.NewKey{Name: "x"}); !errors.Is(err, mcp.ErrInvalid) {
			t.Errorf("%v", err)
		}
	}
}

func TestMistakesInToolsStopTheStart(t *testing.T) {
	none := func(context.Context, struct{}) (string, error) { return "", nil }
	for name, add := range map[string]func(*mcp.Server){
		"no name":        func(s *mcp.Server) { mcp.Add(s, mcp.Tool{Description: "x"}, none) },
		"bad name":       func(s *mcp.Server) { mcp.Add(s, mcp.Tool{Name: "a b", Description: "x"}, none) },
		"no description": func(s *mcp.Server) { mcp.Add(s, mcp.Tool{Name: "a"}, none) },
		"twice": func(s *mcp.Server) {
			mcp.Add(s, mcp.Tool{Name: "a", Description: "x"}, none)
			mcp.Add(s, mcp.Tool{Name: "a", Description: "x"}, none)
		},
		"not an object": func(s *mcp.Server) {
			mcp.Add(s, mcp.Tool{Name: "a", Description: "x"}, func(context.Context, int) (string, error) { return "", nil })
		},
	} {
		t.Run(name, func(t *testing.T) {
			app := tegeltest.New(t)
			add(mcp.New(app, auth.NewTokens(app, sqlite.New(app, sqlite.WithPath(t.TempDir()+"/a.db")))))
			if err := app.Err(); err == nil || !strings.Contains(err.Error(), "mcp:") {
				t.Fatalf("%v", err)
			}
		})
	}
}
