package auth_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/session"
	"github.com/iszla/tegel/tegeltest"
)

func TestNewGuestIsBoundToOneResource(t *testing.T) {
	before := time.Now()
	g := auth.NewGuest("acme", "retro:7", "Viktor", 24*time.Hour)
	if !strings.HasPrefix(g.Subject, "guest:") || len(g.Subject) < len("guest:")+32 {
		t.Fatalf("subject %q: want guest:<at least 128 random bits>", g.Subject)
	}
	if other := auth.NewGuest("acme", "retro:7", "Viktor", time.Hour); other.Subject == g.Subject {
		t.Fatal("two guests got the same subject")
	}
	if g.Guest == nil || g.Guest.Tenant != "acme" || g.Guest.Resource != "retro:7" || g.Name != "Viktor" {
		t.Fatalf("%+v %+v", g, g.Guest)
	}
	if len(g.Roles) != 0 {
		t.Fatalf("a guest has no roles: %v", g.Roles)
	}
	if g.Expires.Before(before.Add(24*time.Hour)) || g.Expires.After(time.Now().Add(24*time.Hour)) {
		t.Fatalf("expires %v", g.Expires)
	}
	if !g.IsGuest() || anna.IsGuest() {
		t.Fatal("IsGuest")
	}
	if !g.GuestOf("acme", "retro:7") || g.GuestOf("globex", "retro:7") || g.GuestOf("acme", "retro:8") || anna.GuestOf("acme", "retro:7") {
		t.Fatal("GuestOf")
	}
}

// guestApp logs a guest in through the session, as a kit's join page would.
func guestApp(t *testing.T, expires time.Duration) (*tegeltest.Server, func(method, path string) tegeltest.Response) {
	t.Helper()
	app := tegeltest.New(t)
	sm := session.New(app)
	a := auth.New(app, auth.Session(sm), staticBearer())
	app.Routes(func(r chi.Router) {
		r.Post("/join", func(w http.ResponseWriter, r *http.Request) {
			if err := auth.Login(r.Context(), auth.NewGuest("acme", "retro:7", "Viktor", expires)); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
			}
		})
		r.Get("/public", whoami)
		r.With(a.Require()).Get("/me", whoami)
		r.With(a.Require(auth.Roles("admin"))).Get("/admin", whoami)
		r.With(a.Require(auth.Guests())).Get("/retro", whoami)
	})
	srv := tegeltest.Start(t, app)
	res := srv.Do(srv.NewRequest(http.MethodPost, "/join", nil))
	cookies := (&http.Response{Header: res.Header}).Cookies()
	if len(cookies) != 1 {
		t.Fatalf("join: %+v", res)
	}
	return srv, func(method, path string) tegeltest.Response {
		req := srv.NewRequest(method, path, nil)
		req.AddCookie(&http.Cookie{Name: cookies[0].Name, Value: cookies[0].Value})
		return srv.Do(req)
	}
}

// A guest is nobody outside what it was invited to: every Require refuses it
// unless the route lets guests in.
func TestGuestsAreRefusedUnlessTheRouteLetsThemIn(t *testing.T) {
	srv, asGuest := guestApp(t, time.Hour)
	if res := asGuest(http.MethodGet, "/me"); res.Status != http.StatusForbidden {
		t.Fatalf("plain Require: %+v", res)
	}
	if res := asGuest(http.MethodGet, "/admin"); res.Status != http.StatusForbidden {
		t.Fatalf("roles: %+v", res)
	}
	if res := asGuest(http.MethodGet, "/retro"); res.Status != http.StatusOK || res.Body != "Viktor via session" {
		t.Fatalf("a route for guests: %+v", res)
	}
	if res := asGuest(http.MethodGet, "/public"); res.Body != "Viktor via session" {
		t.Fatalf("public: %+v", res)
	}
	// Guests() lets members through too.
	if res := get(srv, "/retro", "Authorization", "Bearer good-anna"); res.Body != "anna via bearer" {
		t.Fatalf("member on a route for guests: %+v", res)
	}
}

func TestExpiredPrincipalsAreAnonymous(t *testing.T) {
	_, asGuest := guestApp(t, -time.Minute)
	if res := asGuest(http.MethodGet, "/retro"); res.Status != http.StatusUnauthorized {
		t.Fatalf("expired guest: %+v", res)
	}
	if res := asGuest(http.MethodGet, "/public"); res.Status != http.StatusOK || res.Body != "anonymous" {
		t.Fatalf("expired guest on a public page: %+v", res)
	}
}

func TestExpiredBearerPrincipalsAre401(t *testing.T) {
	app := tegeltest.New(t)
	gone := &auth.Principal{Subject: "9", Name: "gone", Expires: time.Now().Add(-time.Second)}
	a := auth.New(app, auth.Bearer("bearer", func(_ context.Context, _ string) (*auth.Principal, error) { return gone, nil }))
	app.Routes(func(r chi.Router) { r.Get("/public", whoami); r.With(a.Require()).Get("/me", whoami) })
	srv := tegeltest.Start(t, app)
	if res := get(srv, "/public", "Authorization", "Bearer x"); res.Status != http.StatusUnauthorized {
		t.Fatalf("expired token: %+v", res)
	}
}
