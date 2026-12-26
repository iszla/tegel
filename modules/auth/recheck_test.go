package auth_test

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/session"
	"github.com/iszla/tegel/tegeltest"
)

// holding serves GET /hold, a long request: during runs inside it.
type holding struct {
	t   *testing.T
	srv *tegeltest.Server
	// during is set before each request.
	during func(ctx context.Context)
}

func (h *holding) routes(app *core.App) {
	app.Routes(func(r chi.Router) {
		r.Get("/hold", func(_ http.ResponseWriter, r *http.Request) { h.during(r.Context()) })
	})
}

func (h *holding) hold(during func(ctx context.Context), header ...string) {
	h.t.Helper()
	ran := false
	h.during = func(ctx context.Context) { ran = true; during(ctx) }
	if res := get(h.srv, "/hold", header...); !ran {
		h.t.Fatalf("not let in: %+v", res)
	}
}

func (h *holding) want(ctx context.Context, want bool, when string) {
	h.t.Helper()
	if ok, err := auth.Recheck(ctx); ok != want || err != nil {
		h.t.Errorf("%s: %v %v, want %v", when, ok, err, want)
	}
}

// loadFails is a session store that can break.
type loadFails struct {
	session.OwnerStore
	broken atomic.Bool
}

var errStore = errors.New("store is down")

func (s *loadFails) Load(ctx context.Context, key string) (session.Record, bool, error) {
	if s.broken.Load() {
		return session.Record{}, false, errStore
	}
	return s.OwnerStore.Load(ctx, key)
}

func TestRecheckOfASession(t *testing.T) {
	app := tegeltest.New(t)
	store := &loadFails{OwnerStore: session.NewMemoryStore()}
	sm := session.New(app, session.WithStore(store))
	a := auth.New(app, auth.Session(sm))
	var disabled atomic.Bool
	a.CheckSubjects(func(context.Context, *auth.Principal) error {
		if disabled.Load() {
			return auth.ErrInvalidCredentials
		}
		return nil
	})
	h := &holding{t: t}
	h.routes(app)
	app.Routes(func(r chi.Router) {
		r.Post("/login/{name}", func(_ http.ResponseWriter, r *http.Request) {
			p := map[string]*auth.Principal{"anna": anna, "bert": bert}[chi.URLParam(r, "name")]
			if err := auth.Login(r.Context(), p); err != nil {
				t.Error(err)
			}
		})
		r.Post("/logout", func(_ http.ResponseWriter, r *http.Request) { auth.Logout(r.Context()) })
	})
	h.srv = tegeltest.Start(t, app)
	post := func(path, cookie string) string {
		req := h.srv.NewRequest(http.MethodPost, path, nil)
		if cookie != "" {
			req.Header.Set("Cookie", cookie)
		}
		res := h.srv.Do(req)
		c := (&http.Response{Header: res.Header}).Cookies()
		if len(c) != 1 {
			t.Fatalf("%s: %+v", path, res)
		}
		return c[0].Name + "=" + c[0].Value
	}

	cookie := post("/login/anna", "")
	h.hold(func(ctx context.Context) {
		h.want(ctx, true, "signed in")
		disabled.Store(true)
		h.want(ctx, false, "disabled")
		disabled.Store(false)
		h.want(ctx, true, "enabled again")
		store.broken.Store(true)
		if _, err := auth.Recheck(ctx); !errors.Is(err, errStore) {
			t.Errorf("broken store: %v", err)
		}
		store.broken.Store(false)
		post("/logout", cookie)
		h.want(ctx, false, "signed out")
	}, "Cookie", cookie)

	cookie = post("/login/anna", "")
	h.hold(func(ctx context.Context) {
		if _, err := sm.DestroyOwner(ctx, anna.Subject, nil); err != nil {
			t.Error(err)
		}
		h.want(ctx, false, "signed out everywhere")
	}, "Cookie", cookie)
}

func TestRecheckNeedsTheSamePerson(t *testing.T) {
	app := tegeltest.New(t)
	sm := session.New(app)
	auth.New(app, auth.Session(sm), swap{})
	h := &holding{t: t}
	h.routes(app)
	h.srv = tegeltest.Start(t, app)
	h.hold(func(ctx context.Context) { h.want(ctx, false, "somebody else") }, "X-Swap", "1")
}

// swap accepts anna, and finds bert when it is asked again.
type swap struct{}

func (swap) Scheme() auth.Scheme { return auth.Scheme{Name: "swap"} }

func (swap) Authenticate(r *http.Request) (*auth.Principal, error) {
	if r.Header.Get("X-Swap") == "" {
		return nil, nil
	}
	return anna, nil
}

func (swap) Reauthenticate(*http.Request) (*auth.Principal, error) { return bert, nil }

func TestRecheckOfAToken(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	app := tegeltest.New(t)
	db := sqlite.New(app, sqlite.WithPath(t.TempDir()+"/a.db"))
	migrate.New(app, db, migrate.MustMerge(auth.Migrations))
	tokens := auth.NewTokens(app, db, auth.WithTokenClock(func() time.Time { return now }))
	auth.New(app, tokens)
	h := &holding{t: t}
	h.routes(app)
	h.srv = tegeltest.Start(t, app)
	ctx := t.Context()
	tok, info, err := tokens.Issue(ctx, auth.TokenSpec{Principal: *agent, Expires: now.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	used := func() time.Time {
		list, err := tokens.List(ctx, agent.Subject)
		if err != nil || len(list) != 1 {
			t.Fatalf("list: %v %v", list, err)
		}
		return list[0].LastUsed
	}
	h.hold(func(ctx context.Context) {
		before := used()
		now = now.Add(10 * time.Minute)
		h.want(ctx, true, "valid")
		if !used().Equal(before) {
			t.Error("a recheck marked the token as used")
		}
		now = now.Add(time.Hour)
		h.want(ctx, false, "expired")
		now = now.Add(-time.Hour)
		if err := tokens.Revoke(ctx, info.ID); err != nil {
			t.Error(err)
		}
		h.want(ctx, false, "revoked")
	}, "Authorization", "Bearer "+tok)
}

// Other schemes aren't authenticated again: Basic would hash the password
// every time.
func TestRecheckOfOtherSchemes(t *testing.T) {
	var verified atomic.Int32
	expires := time.Now().Add(150 * time.Millisecond)
	app := tegeltest.New(t)
	a := auth.New(app, auth.Basic("dav", func(context.Context, string, string) (*auth.Principal, error) {
		verified.Add(1)
		return &auth.Principal{Subject: "1", Expires: expires}, nil
	}))
	var disabled atomic.Bool
	a.CheckSubjects(func(context.Context, *auth.Principal) error {
		if disabled.Load() {
			return auth.ErrInvalidCredentials
		}
		return nil
	})
	h := &holding{t: t}
	h.routes(app)
	h.srv = tegeltest.Start(t, app)
	h.hold(func(ctx context.Context) {
		h.want(ctx, true, "valid")
		disabled.Store(true)
		h.want(ctx, false, "disabled")
		disabled.Store(false)
		time.Sleep(time.Until(expires) + 10*time.Millisecond)
		h.want(ctx, false, "expired")
	}, "Authorization", "Basic YTpi")
	if n := verified.Load(); n != 1 {
		t.Errorf("password verified %d times", n)
	}
}

func TestRecheckOutsideTheMiddleware(t *testing.T) {
	if ok, err := auth.Recheck(t.Context()); ok || err != nil {
		t.Errorf("nobody: %v %v", ok, err)
	}
	if ok, err := auth.Recheck(auth.WithPrincipal(t.Context(), anna)); !ok || err != nil {
		t.Errorf("WithPrincipal: %v %v", ok, err)
	}
	old := *anna
	old.Expires = time.Now().Add(-time.Second)
	if ok, _ := auth.Recheck(auth.WithPrincipal(t.Context(), &old)); ok {
		t.Error("expired principal")
	}
}
