package local_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/go-chi/chi/v5"
	"golang.org/x/crypto/bcrypt"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/auth/local"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/session"
	"github.com/iszla/tegel/tegeltest"
)

func setup(t *testing.T, env ...string) (*core.App, *db.DB, *local.Users) {
	t.Helper()
	app := tegeltest.New(t, tegeltest.WithEnv(env...))
	database := sqlite.New(app, sqlite.WithPath(t.TempDir()+"/app.db"))
	migrate.New(app, database, migrate.MustMerge(local.Migrations))
	return app, database, local.New(app, database)
}

var ctx = context.Background()

func TestCreateVerifyAndManage(t *testing.T) {
	app, _, users := setup(t)
	tegeltest.Start(t, app)

	u, err := users.Create(ctx, local.NewUser{Username: "Anna", Name: "Anna A", Password: "correct horse", Roles: []string{"admin"}})
	if err != nil || u.ID == "" || u.Username != "anna" {
		t.Fatalf("create: %+v %v", u, err)
	}
	if _, err := users.Create(ctx, local.NewUser{Username: "ANNA", Password: "another long one"}); !errors.Is(err, local.ErrUsernameTaken) {
		t.Fatalf("duplicate: %v", err)
	}
	if _, err := users.Create(ctx, local.NewUser{Username: "bert", Password: "short"}); !errors.Is(err, local.ErrWeakPassword) {
		t.Fatalf("weak: %v", err)
	}
	if _, err := users.Create(ctx, local.NewUser{Username: "bad name!", Password: "long enough pw"}); !errors.Is(err, local.ErrInvalidUsername) {
		t.Fatalf("username: %v", err)
	}

	p, err := users.Verify(ctx, "anna", "correct horse")
	if err != nil || p.Subject != u.ID || p.Name != "anna" || !p.HasRole("admin") {
		t.Fatalf("verify: %+v %v", p, err)
	}
	for _, c := range [][2]string{{"anna", "wrong"}, {"nobody", "correct horse"}} {
		if _, err := users.Verify(ctx, c[0], c[1]); !errors.Is(err, auth.ErrInvalidCredentials) {
			t.Fatalf("%v: %v", c, err)
		}
	}

	if err := users.SetPassword(ctx, u.ID, "battery staple"); err != nil {
		t.Fatal(err)
	}
	if _, err := users.Verify(ctx, "anna", "battery staple"); err != nil {
		t.Fatal("new password rejected")
	}
	if err := users.SetRoles(ctx, u.ID, []string{"reader"}); err != nil {
		t.Fatal(err)
	}
	if err := users.SetDisabled(ctx, u.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := users.Verify(ctx, "anna", "battery staple"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatal("disabled user verified")
	}
	got, err := users.Get(ctx, u.ID)
	if err != nil || !got.Disabled || !slices.Equal(got.Roles, []string{"reader"}) || got.Name != "Anna A" {
		t.Fatalf("get: %+v %v", got, err)
	}
	list, _ := users.List(ctx)
	if n, _ := users.Count(ctx); n != 1 || len(list) != 1 {
		t.Fatalf("count %d list %d", n, len(list))
	}
	if err := users.Delete(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := users.Get(ctx, u.ID); !errors.Is(err, local.ErrNotFound) {
		t.Fatalf("after delete: %v", err)
	}
}

func TestBcryptHashesAreUpgradedOnLogin(t *testing.T) {
	app, database, users := setup(t)
	tegeltest.Start(t, app)
	u, _ := users.Create(ctx, local.NewUser{Username: "old", Password: "imported pw"})
	legacy, _ := bcrypt.GenerateFromPassword([]byte("legacy password"), bcrypt.MinCost)
	if err := users.SetPasswordHash(ctx, u.ID, string(legacy)); err != nil {
		t.Fatal(err)
	}
	if _, err := users.Verify(ctx, "old", "legacy password"); err != nil {
		t.Fatalf("bcrypt verify: %v", err)
	}
	var hash string
	if err := database.QueryRowContext(ctx, "SELECT password_hash FROM tegel_users WHERE id = ?", u.ID).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$") {
		t.Fatalf("not rehashed: %s", hash)
	}
	if _, err := users.Verify(ctx, "old", "legacy password"); err != nil {
		t.Fatal("rehashed password rejected")
	}
}

func TestSetupOnlyOnce(t *testing.T) {
	app, _, users := setup(t)
	tegeltest.Start(t, app)
	if done, _ := users.SetupDone(ctx); done {
		t.Fatal("fresh db reports setup done")
	}
	var wg sync.WaitGroup
	var oks, refused int
	var mu sync.Mutex
	for i := range 5 {
		wg.Go(func() {
			_, err := users.Setup(ctx, local.NewUser{Username: "admin" + string(rune('a'+i)), Password: "first admin pw"})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				oks++
			case errors.Is(err, local.ErrSetupDone):
				refused++
			default:
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if oks != 1 || refused != 4 {
		t.Fatalf("oks %d refused %d", oks, refused)
	}
	list, _ := users.List(ctx)
	if !slices.Contains(list[0].Roles, "admin") {
		t.Fatalf("setup user is not admin: %+v", list[0])
	}
}

func TestSetupReportsLockFailuresAsErrors(t *testing.T) {
	app, database, users := setup(t)
	tegeltest.Start(t, app)
	// Stands in for a missing INSERT privilege or a dropped connection.
	if _, err := database.ExecContext(ctx, `CREATE TRIGGER deny BEFORE INSERT ON tegel_users_setup BEGIN SELECT RAISE(ABORT, 'permission denied'); END`); err != nil {
		t.Fatal(err)
	}
	_, err := users.Setup(ctx, local.NewUser{Username: "first", Password: "long enough pw"})
	if err == nil || errors.Is(err, local.ErrSetupDone) || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("setup with no users and a failing lock: %v", err)
	}
}

func TestBootstrapFailsWhenTheSetupLockFails(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_AUTH_LOCAL_BOOTSTRAP_USERNAME=root", "TEGEL_AUTH_LOCAL_BOOTSTRAP_PASSWORD=bootstrap secret"))
	database := sqlite.New(app, sqlite.WithPath(t.TempDir()+"/app.db"))
	migrate.New(app, database, migrate.MustMerge(local.Migrations))
	app.Hook(core.Hook{Name: "deny setup", Start: func(ctx context.Context) error {
		_, err := database.ExecContext(ctx, `CREATE TRIGGER deny BEFORE INSERT ON tegel_users_setup BEGIN SELECT RAISE(ABORT, 'permission denied'); END`)
		return err
	}})
	local.New(app, database)
	err := app.Start(ctx)
	t.Cleanup(func() { _ = app.Stop(ctx) })
	if err == nil || !strings.Contains(err.Error(), "bootstrap") {
		t.Fatalf("start: %v", err)
	}
}

func TestBootstrapRolesAreUsedAsGiven(t *testing.T) {
	app, _, users := setup(t, "TEGEL_AUTH_LOCAL_BOOTSTRAP_USERNAME=root", "TEGEL_AUTH_LOCAL_BOOTSTRAP_PASSWORD=bootstrap secret", "TEGEL_AUTH_LOCAL_BOOTSTRAP_ROLES=viewer")
	tegeltest.Start(t, app)
	u, err := users.GetByUsername(ctx, "root")
	if err != nil || !slices.Equal(u.Roles, []string{"viewer"}) {
		t.Fatalf("bootstrap user roles %v: %v", u.Roles, err)
	}
}

func TestBootstrapAdminFromConfig(t *testing.T) {
	app, _, users := setup(t, "TEGEL_AUTH_LOCAL_BOOTSTRAP_USERNAME=root", "TEGEL_AUTH_LOCAL_BOOTSTRAP_PASSWORD=bootstrap secret")
	tegeltest.Start(t, app)
	p, err := users.Verify(ctx, "root", "bootstrap secret")
	if err != nil || !p.HasRole("admin") {
		t.Fatalf("%+v %v", p, err)
	}
}

func TestBasicAuthAndThrottling(t *testing.T) {
	app, _, users := setup(t, "TEGEL_RATELIMIT_LOGIN_LIMIT=3")
	a := auth.New(app, users.Basic("dav"))
	app.Routes(func(r chi.Router) {
		r.With(a.Require()).Get("/feed", func(w http.ResponseWriter, r *http.Request) {
			p, _ := auth.From(r.Context())
			_, _ = w.Write([]byte(p.Name))
		})
	})
	srv := tegeltest.Start(t, app)
	if _, err := users.Create(ctx, local.NewUser{Username: "kim", Password: "reading is fun"}); err != nil {
		t.Fatal(err)
	}
	get := func(user, pw string) tegeltest.Response {
		req := srv.NewRequest(http.MethodGet, "/feed", nil)
		req.SetBasicAuth(user, pw)
		return srv.Do(req)
	}
	if _, err := users.Create(ctx, local.NewUser{Username: "lou", Password: "writing is too"}); err != nil {
		t.Fatal(err)
	}
	// A Basic client sends the password on every request: a burst well
	// past the limit keeps working.
	for i := range 20 {
		if res := get("kim", "reading is fun"); res.Status != http.StatusOK || res.Body != "kim" {
			t.Fatalf("basic %d: %+v", i, res)
		}
	}
	if res := get("lou", "nope"); res.Status != http.StatusUnauthorized || !strings.Contains(res.Header.Get("WWW-Authenticate"), `realm="dav"`) {
		t.Fatalf("wrong pw: %+v", res)
	}
	get("lou", "nope")
	get("lou", "nope")
	// over the limit: even the right password is refused for now
	if res := get("lou", "writing is too"); res.Status != http.StatusUnauthorized {
		t.Fatalf("throttled: %+v", res)
	}
}

// Failed logins are throttled per username and client, so someone
// guessing a known username can't keep its owner from logging in from
// elsewhere. A higher per-username ceiling still caps guesses from many
// clients. The Basic cache is off, so the owner's login doesn't let later
// requests skip the throttle.
func TestThrottleIsPerClient(t *testing.T) {
	app, _, users := setup(t, "TEGEL_RATELIMIT_LOGIN_LIMIT=3", "TEGEL_RATELIMIT_LOGIN_USER_LIMIT=8", "TEGEL_SERVER_TRUSTED_PROXIES=127.0.0.1/32", "TEGEL_AUTH_LOCAL_CACHE_TTL=0")
	a := auth.New(app, users.Basic("dav"))
	app.Routes(func(r chi.Router) {
		r.With(a.Require()).Get("/feed", func(http.ResponseWriter, *http.Request) {})
	})
	srv := tegeltest.Start(t, app)
	if _, err := users.Create(ctx, local.NewUser{Username: "admin", Password: "the admin password"}); err != nil {
		t.Fatal(err)
	}
	get := func(ip, pw string) int {
		req := srv.NewRequest(http.MethodGet, "/feed", nil)
		req.Header.Set("X-Forwarded-For", ip)
		req.SetBasicAuth("admin", pw)
		return srv.Do(req).Status
	}
	for range 5 {
		get("203.0.113.9", "guess")
	}
	if s := get("203.0.113.9", "the admin password"); s != http.StatusUnauthorized {
		t.Fatalf("throttled client: %d", s)
	}
	if s := get("198.51.100.1", "the admin password"); s != http.StatusOK {
		t.Fatalf("the owner from another client: %d", s)
	}
	// Many clients together hit the per-username ceiling.
	for i := range 8 {
		get(fmt.Sprintf("192.0.2.%d", i+1), "guess")
	}
	if s := get("192.0.2.100", "the admin password"); s != http.StatusUnauthorized {
		t.Fatalf("over the username ceiling: %d", s)
	}
}

// Forgetting session.New must not look like a working login that sets no
// cookie, with every following request anonymous.
func TestSessionLoginRoutesWithoutSessionsFail(t *testing.T) {
	app := tegeltest.New(t)
	database := sqlite.New(app, sqlite.WithPath(t.TempDir()+"/app.db"))
	migrate.New(app, database, migrate.MustMerge(local.Migrations))
	users := local.New(app, database, local.WithSessionRoutes())
	srv := tegeltest.Start(t, app)
	if _, err := users.Create(ctx, local.NewUser{Username: "lee", Password: "session password"}); err != nil {
		t.Fatal(err)
	}
	req := srv.NewRequest(http.MethodPost, "/auth/login", bytes.NewBufferString(`{"username":"lee","password":"session password"}`))
	req.Header.Set("Content-Type", "application/json")
	if res := srv.Do(req); res.Status != http.StatusInternalServerError {
		t.Fatalf("login without session.New: %d %s", res.Status, res.Body)
	}
}

func TestSessionLoginRoutes(t *testing.T) {
	app := tegeltest.New(t)
	database := sqlite.New(app, sqlite.WithPath(t.TempDir()+"/app.db"))
	migrate.New(app, database, migrate.MustMerge(local.Migrations))
	sm := session.New(app)
	users := local.New(app, database, local.WithSessionRoutes())
	a := auth.New(app, auth.Session(sm))
	app.Routes(func(r chi.Router) {
		r.With(a.Require()).Get("/me", func(w http.ResponseWriter, r *http.Request) {
			p, _ := auth.From(r.Context())
			_, _ = w.Write([]byte(p.Name))
		})
	})
	srv := tegeltest.Start(t, app)
	if _, err := users.Create(ctx, local.NewUser{Username: "lee", Password: "session password"}); err != nil {
		t.Fatal(err)
	}
	post := func(path, body string, cookie *http.Cookie) tegeltest.Response {
		req := srv.NewRequest(http.MethodPost, path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		return srv.Do(req)
	}
	if res := post("/auth/login", `{"username":"lee","password":"bad"}`, nil); res.Status != http.StatusUnauthorized || !strings.Contains(res.Header.Get("Content-Type"), "problem") {
		t.Fatalf("bad login: %+v", res)
	}
	res := post("/auth/login", `{"username":"LEE","password":"session password"}`, nil)
	var me local.Me
	if res.Status != http.StatusOK || json.Unmarshal([]byte(res.Body), &me) != nil || me.Username != "lee" {
		t.Fatalf("login: %+v", res)
	}
	cookies := (&http.Response{Header: res.Header}).Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookies %v", cookies)
	}
	req := srv.NewRequest(http.MethodGet, "/me", nil)
	req.AddCookie(cookies[0])
	if res := srv.Do(req); res.Body != "lee" {
		t.Fatalf("me: %+v", res)
	}
	if res := post("/auth/logout", "", cookies[0]); res.Status != http.StatusNoContent {
		t.Fatalf("logout: %+v", res)
	}
	req = srv.NewRequest(http.MethodGet, "/me", nil)
	req.AddCookie(cookies[0])
	if res := srv.Do(req); res.Status != http.StatusUnauthorized {
		t.Fatalf("after logout: %+v", res)
	}
}

func TestDisabledAndDeletedUsersLoseTheirSessions(t *testing.T) {
	app := tegeltest.New(t)
	database := sqlite.New(app, sqlite.WithPath(t.TempDir()+"/app.db"))
	migrate.New(app, database, migrate.MustMerge(local.Migrations))
	sm := session.New(app)
	users := local.New(app, database, local.WithSessionRoutes())
	a := auth.New(app, auth.Session(sm))
	a.CheckSubjects(users.Active)
	app.Routes(func(r chi.Router) {
		r.With(a.Require()).Get("/me", func(w http.ResponseWriter, r *http.Request) {
			p, _ := auth.From(r.Context())
			_, _ = w.Write([]byte(p.Name))
		})
	})
	srv := tegeltest.Start(t, app)
	login := func(name string) *http.Cookie {
		t.Helper()
		req := srv.NewRequest(http.MethodPost, "/auth/login", bytes.NewBufferString(`{"username":"`+name+`","password":"session password"}`))
		req.Header.Set("Content-Type", "application/json")
		res := srv.Do(req)
		cookies := (&http.Response{Header: res.Header}).Cookies()
		if res.Status != http.StatusOK || len(cookies) != 1 {
			t.Fatalf("login %s: %+v", name, res)
		}
		return cookies[0]
	}
	me := func(c *http.Cookie) int {
		req := srv.NewRequest(http.MethodGet, "/me", nil)
		req.AddCookie(c)
		return srv.Do(req).Status
	}
	var ids []string
	for _, name := range []string{"dee", "del"} {
		u, err := users.Create(ctx, local.NewUser{Username: name, Password: "session password"})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, u.ID)
	}
	dee, del := login("dee"), login("del")
	if me(dee) != http.StatusOK || me(del) != http.StatusOK {
		t.Fatal("logged in users are refused")
	}
	if err := users.SetDisabled(ctx, ids[0], true); err != nil {
		t.Fatal(err)
	}
	if err := users.Delete(ctx, ids[1]); err != nil {
		t.Fatal(err)
	}
	if s := me(dee); s != http.StatusUnauthorized {
		t.Errorf("disabled user: %d", s)
	}
	if s := me(del); s != http.StatusUnauthorized {
		t.Errorf("deleted user: %d", s)
	}
	if err := users.SetDisabled(ctx, ids[0], false); err != nil {
		t.Fatal(err)
	}
	if s := me(dee); s != http.StatusOK {
		t.Errorf("enabled again: %d", s)
	}
	if err := users.Active(ctx, &auth.Principal{Subject: "oidc|someone"}); err != nil {
		t.Errorf("subjects of other providers are not ours to refuse: %v", err)
	}
}

// Sessions and tokens remember the roles of their login; users.Active
// takes away the ones the user has lost since. Roles added later need a
// new login.
func TestDemotedUsersLoseRolesOnTheirNextRequest(t *testing.T) {
	app := tegeltest.New(t)
	database := sqlite.New(app, sqlite.WithPath(t.TempDir()+"/app.db"))
	migrate.New(app, database, migrate.MustMerge(local.Migrations))
	sm := session.New(app)
	users := local.New(app, database, local.WithSessionRoutes())
	a := auth.New(app, auth.Session(sm))
	a.CheckSubjects(users.Active)
	whoami := func(w http.ResponseWriter, r *http.Request) {
		p, _ := auth.From(r.Context())
		_, _ = w.Write([]byte(strings.Join(p.Roles, ",")))
	}
	app.Routes(func(r chi.Router) {
		r.With(a.Require()).Get("/me", whoami)
		r.With(a.Require(auth.Roles("admin"))).Get("/admin", whoami)
	})
	srv := tegeltest.Start(t, app)
	u, err := users.Create(ctx, local.NewUser{Username: "ada", Password: "session password", Roles: []string{"admin", "reader"}})
	if err != nil {
		t.Fatal(err)
	}
	req := srv.NewRequest(http.MethodPost, "/auth/login", bytes.NewBufferString(`{"username":"ada","password":"session password"}`))
	req.Header.Set("Content-Type", "application/json")
	cookies := (&http.Response{Header: srv.Do(req).Header}).Cookies()
	if len(cookies) != 1 {
		t.Fatal("login: no cookie")
	}
	get := func(path string) tegeltest.Response {
		req := srv.NewRequest(http.MethodGet, path, nil)
		req.AddCookie(cookies[0])
		return srv.Do(req)
	}
	if res := get("/admin"); res.Status != http.StatusOK {
		t.Fatalf("admin: %+v", res)
	}
	if err := users.SetRoles(ctx, u.ID, []string{"reader", "editor"}); err != nil {
		t.Fatal(err)
	}
	if res := get("/admin"); res.Status != http.StatusForbidden {
		t.Errorf("demoted admin: %d", res.Status)
	}
	if res := get("/me"); res.Body != "reader" {
		t.Errorf("roles after demotion: %q", res.Body)
	}
	if err := users.SetRoles(ctx, u.ID, []string{"admin", "reader"}); err != nil {
		t.Fatal(err)
	}
	if res := get("/admin"); res.Status != http.StatusOK {
		t.Errorf("promoted again: %d", res.Status)
	}
}

// `users passwd` runs in its own process, so it ends the user's sessions
// through a shared session store.
func TestPasswdCommandEndsTheUsersSessions(t *testing.T) {
	dir := t.TempDir()
	wire := func(app *core.App) *local.Users {
		d := sqlite.New(app, sqlite.WithPath(dir+"/app.db"))
		migrate.New(app, d, migrate.MustMerge(local.Migrations, session.Migrations))
		sm := session.New(app, session.WithStore(session.NewSQLStore(d)))
		users := local.New(app, d, local.WithSessionRoutes(), local.WithSessions(sm))
		auth.New(app, auth.Session(sm)).CheckSubjects(users.Active)
		return users
	}
	app := tegeltest.New(t)
	users := wire(app)
	app.Routes(func(r chi.Router) {
		r.Get("/me", func(w http.ResponseWriter, r *http.Request) {
			p, _ := auth.From(r.Context())
			if p == nil {
				w.WriteHeader(http.StatusUnauthorized)
			}
		})
	})
	srv := tegeltest.Start(t, app)
	if _, err := users.Create(ctx, local.NewUser{Username: "sam", Password: "old password"}); err != nil {
		t.Fatal(err)
	}
	req := srv.NewRequest(http.MethodPost, "/auth/login", bytes.NewBufferString(`{"username":"sam","password":"old password"}`))
	req.Header.Set("Content-Type", "application/json")
	cookies := (&http.Response{Header: srv.Do(req).Header}).Cookies()
	if len(cookies) != 1 {
		t.Fatal("login: no cookie")
	}
	me := func() int {
		req := srv.NewRequest(http.MethodGet, "/me", nil)
		req.AddCookie(cookies[0])
		return srv.Do(req).Status
	}
	if s := me(); s != http.StatusOK {
		t.Fatalf("me: %d", s)
	}

	var out bytes.Buffer
	cli := tegeltest.New(t, tegeltest.WithCoreOptions(core.WithArgs([]string{"users", "passwd", "sam"}), core.WithStdout(&out), core.WithStdin(strings.NewReader("new password\n"))))
	wire(cli)
	if err := cli.RunContext(ctx); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "sessions ended: 1") {
		t.Errorf("output %q", out.String())
	}
	if s := me(); s != http.StatusUnauthorized {
		t.Errorf("session after passwd: %d", s)
	}
}

func TestUsersCommand(t *testing.T) {
	dir := t.TempDir()
	run := func(stdin string, args ...string) (string, error) {
		var out bytes.Buffer
		app := tegeltest.New(t, tegeltest.WithCoreOptions(core.WithArgs(args), core.WithStdout(&out), core.WithStdin(strings.NewReader(stdin))))
		d := sqlite.New(app, sqlite.WithPath(dir+"/app.db"))
		migrate.New(app, d, migrate.MustMerge(local.Migrations))
		local.New(app, d)
		err := app.RunContext(ctx)
		return out.String(), err
	}
	if _, err := run("cli password\n", "users", "create", "sam", "--role", "admin"); err != nil {
		t.Fatal(err)
	}
	out, err := run("", "users", "list")
	if err != nil || !strings.Contains(out, "sam") || !strings.Contains(out, "admin") {
		t.Fatalf("list: %q %v", out, err)
	}
	if _, err := run("new cli password\n", "users", "passwd", "sam"); err != nil {
		t.Fatal(err)
	}
	if _, err := run("x\n", "users", "passwd", "nobody"); err == nil {
		t.Fatal("unknown user must fail")
	}
}
