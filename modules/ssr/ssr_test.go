package ssr_test

import (
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/core/middleware"
	"github.com/iszla/tegel/modules/ssr"
	"github.com/iszla/tegel/tegeltest"
)

type loginForm struct {
	Username string   `form:"username,trim"`
	Password string   `form:"password"`
	Remember bool     `form:"remember"`
	Age      int      `form:"age"`
	Groups   []string `form:"group"`
	Errors   ssr.FieldErrors
}

func start(t *testing.T, fsys func() any, env ...string) *tegeltest.Server {
	t.Helper()
	app := tegeltest.New(t, tegeltest.WithEnv(append([]string{"TEGEL_SSR_COOKIE_SECURE=false"}, env...)...))
	var pages *ssr.Pages
	switch f := fsys().(type) {
	case string:
		pages = ssr.New(app, os.DirFS(f))
	case fstest.MapFS:
		pages = ssr.New(app, f)
	}
	app.Routes(func(r chi.Router) {
		r.Group(func(r chi.Router) {
			r.Use(pages.Protect)
			r.Get("/login", func(w http.ResponseWriter, r *http.Request) {
				pages.Render(w, r, "login", loginForm{Username: "<anna>"})
			})
			r.Post("/login", func(w http.ResponseWriter, r *http.Request) {
				var in loginForm
				errs, err := ssr.Decode(r, &in)
				if err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				if in.Username == "" {
					errs.Add("username", "Required")
				}
				if errs.Any() {
					in.Errors = errs
					pages.RenderStatus(w, r, http.StatusUnprocessableEntity, "login", in)
					return
				}
				pages.Flash(w, "info", "Welcome "+in.Username)
				ssr.Redirect(w, r, "/account")
			})
			r.Get("/account", func(w http.ResponseWriter, r *http.Request) { pages.Render(w, r, "account/home", "anna") })
			r.Get("/missing", func(w http.ResponseWriter, r *http.Request) { pages.Render(w, r, "nope", nil) })
			// An upload handler that raises the body limit and streams the
			// body itself, as files.Receive does.
			r.Post("/upload", func(w http.ResponseWriter, r *http.Request) {
				middleware.SetMaxBody(w, r, 32<<20)
				mr, err := r.MultipartReader()
				if err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				for {
					part, err := mr.NextPart()
					if err != nil {
						break
					}
					if part.FileName() != "" {
						b, _ := io.ReadAll(part)
						_, _ = w.Write(b)
					}
				}
			})
		})
	})
	srv := tegeltest.Start(t, app)
	jar, _ := cookiejar.New(nil)
	srv.Client = &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return srv
}

func testdata() any { return "testdata/web" }

var csrfField = regexp.MustCompile(`name="_csrf" value="([^"]+)"`)

func post(srv *tegeltest.Server, form url.Values) tegeltest.Response {
	req := srv.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return srv.Do(req)
}

func token(t *testing.T, srv *tegeltest.Server) string {
	t.Helper()
	m := csrfField.FindStringSubmatch(srv.Get("/login").Body)
	if m == nil {
		t.Fatal("no csrf field")
	}
	return m[1]
}

func TestRenderLayoutEscapingNonceAndHeaders(t *testing.T) {
	srv := start(t, testdata)
	res := srv.Get("/login")
	if res.Status != 200 || res.Header.Get("Content-Type") != "text/html; charset=utf-8" || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %v", res.Status, res.Header)
	}
	if !strings.Contains(res.Body, "<title>Log in</title>") || !strings.Contains(res.Body, `value="&lt;anna&gt;"`) {
		t.Fatalf("body %s", res.Body)
	}
	csp := res.Header.Get("Content-Security-Policy")
	nonce := regexp.MustCompile(`'nonce-([^']+)'`).FindStringSubmatch(csp)
	if nonce == nil || !strings.Contains(res.Body, `<script nonce="`+nonce[1]+`">`) || !strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Fatalf("csp %q", csp)
	}
	if again := srv.Get("/login").Header.Get("Content-Security-Policy"); again == csp {
		t.Fatal("nonce reused")
	}
	if !regexp.MustCompile(`href="/static/css/app\.[0-9a-f]{12}\.css"`).MatchString(res.Body) {
		t.Fatalf("asset url: %s", res.Body)
	}
	acc := srv.Get("/account")
	if !strings.Contains(acc.Body, "Hello anna") || !strings.Contains(acc.Body, "path /account") || !strings.Contains(acc.Body, "<title>Site</title>") {
		t.Fatalf("account %s", acc.Body)
	}
	if res := srv.Get("/missing"); res.Status != 500 || strings.Contains(res.Body, "<html") {
		t.Fatalf("missing template: %d %s", res.Status, res.Body)
	}
}

func TestStaticAssets(t *testing.T) {
	srv := start(t, testdata)
	url := regexp.MustCompile(`/static/css/app\.[0-9a-f]+\.css`).FindString(srv.Get("/login").Body)
	res := srv.Get(url)
	if res.Status != 200 || res.Body != "body { color: black; }\n" || !strings.Contains(res.Header.Get("Cache-Control"), "immutable") || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/css") {
		t.Fatalf("hashed: %d %v", res.Status, res.Header)
	}
	if res := srv.Get("/static/css/app.css"); res.Status != 200 || res.Header.Get("Cache-Control") != "no-cache" {
		t.Fatalf("plain: %d %v", res.Status, res.Header)
	}
	if res := srv.Get("/static/css/app.000000000000.css"); res.Status != 200 || res.Header.Get("Cache-Control") != "no-cache" {
		t.Fatalf("stale hash: %d %v", res.Status, res.Header)
	}
	for _, p := range []string{"/static/nope.css", "/static/../templates/login.html", "/static/css/"} {
		if res := srv.Get(p); res.Status != 404 {
			t.Errorf("%s: %d", p, res.Status)
		}
	}
}

func TestProtect(t *testing.T) {
	srv := start(t, testdata)
	if res := post(srv, url.Values{"username": {"anna"}}); res.Status != http.StatusForbidden {
		t.Fatalf("no token: %d", res.Status)
	}
	tok := token(t, srv)
	if res := post(srv, url.Values{"username": {"anna"}, "_csrf": {tok + "x"}}); res.Status != http.StatusForbidden {
		t.Fatalf("wrong token: %d", res.Status)
	}
	if res := post(srv, url.Values{"username": {"anna"}, "_csrf": {tok}}); res.Status != http.StatusSeeOther {
		t.Fatalf("good token: %d %s", res.Status, res.Body)
	}
	req := srv.NewRequest(http.MethodPost, "/login", strings.NewReader(url.Values{"username": {"anna"}, "_csrf": {tok}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	if res := srv.Do(req); res.Status != http.StatusForbidden {
		t.Fatalf("cross-site: %d", res.Status)
	}
	req = srv.NewRequest(http.MethodPost, "/login", strings.NewReader(`username=anna`))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-CSRF-Token", tok)
	if res := srv.Do(req); res.Status != http.StatusSeeOther {
		t.Fatalf("header token: %d", res.Status)
	}
	// The token stays stable across pages, so several open tabs work.
	if again := token(t, srv); again != tok {
		t.Fatal("token rotated on every render")
	}
}

func TestCookieNames(t *testing.T) {
	app := tegeltest.New(t)
	pages := ssr.New(app, os.DirFS("testdata/web"))
	app.Routes(func(r chi.Router) {
		r.Get("/login", func(w http.ResponseWriter, r *http.Request) {
			pages.Flash(w, "info", "x")
			pages.Render(w, r, "login", loginForm{})
		})
	})
	srv := tegeltest.Start(t, app)
	var names []string
	for _, c := range srv.Get("/login").Header.Values("Set-Cookie") {
		names = append(names, strings.SplitN(c, "=", 2)[0])
		if !strings.Contains(c, "Secure") || !strings.Contains(c, "HttpOnly") || !strings.Contains(c, "Path=/") || strings.Contains(c, "Domain") {
			t.Errorf("cookie %q", c)
		}
	}
	if strings.Join(names, ",") != "__Host-flash,__Host-csrf" {
		t.Fatalf("cookies %v", names)
	}
}

func TestFlashAndFormErrors(t *testing.T) {
	srv := start(t, testdata)
	tok := token(t, srv)
	res := post(srv, url.Values{"username": {"  "}, "_csrf": {tok}})
	if res.Status != http.StatusUnprocessableEntity || !strings.Contains(res.Body, `<span class="error">Required</span>`) {
		t.Fatalf("errors: %d %s", res.Status, res.Body)
	}
	res = post(srv, url.Values{"username": {"anna"}, "_csrf": {tok}})
	if res.Status != http.StatusSeeOther || res.Header.Get("Location") != "/account" {
		t.Fatalf("redirect %d %v", res.Status, res.Header)
	}
	if res := srv.Get("/account"); !strings.Contains(res.Body, `<p class="flash-info">Welcome anna</p>`) {
		t.Fatalf("flash missing: %s", res.Body)
	}
	if res := srv.Get("/account"); strings.Contains(res.Body, "Welcome") {
		t.Fatal("flash shown twice")
	}
}

func TestDecode(t *testing.T) {
	form := url.Values{"username": {"  sam "}, "password": {" pw "}, "remember": {"on"}, "age": {"x"}, "group": {"a", "b"}}
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, "/", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var in loginForm
	errs, err := ssr.Decode(req, &in)
	if err != nil {
		t.Fatal(err)
	}
	if in.Username != "sam" || in.Password != " pw " || !in.Remember || len(in.Groups) != 2 || !errs.Has("age") || errs.Get("age") == "" {
		t.Fatalf("%+v %v", in, errs)
	}
	var bad struct {
		X chan int `form:"x"`
	}
	if _, err := ssr.Decode(req, &bad); err == nil {
		t.Fatal("unsupported field accepted")
	}
}

func TestBrokenTemplateFailsStart(t *testing.T) {
	app := tegeltest.New(t)
	ssr.New(app, fstest.MapFS{"templates/x.html": {Data: []byte(`{{if}}`)}})
	if err := app.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "ssr") {
		t.Fatalf("err %v", err)
	}
	_ = app.Stop(context.Background())
}

func TestDevReload(t *testing.T) {
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("testdata/web")); err != nil {
		t.Fatal(err)
	}
	srv := start(t, testdata, "TEGEL_SSR_DEV_DIR="+dir)
	if !strings.Contains(srv.Get("/account").Body, "Hello anna") {
		t.Fatal("first render")
	}
	page := filepath.Join(dir, "templates", "account", "home.html")
	if err := os.WriteFile(page, []byte(`{{template "base" .}}{{define "content"}}Changed {{.Data}}{{end}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if body := srv.Get("/account").Body; !strings.Contains(body, "Changed anna") {
		t.Fatalf("not reloaded: %s", body)
	}
	if err := os.WriteFile(filepath.Join(dir, "static", "css", "app.css"), []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if res := srv.Get("/static/css/app.css"); res.Body != "changed" {
		t.Fatalf("static not reloaded: %q", res.Body)
	}
}

func multipartBody(t *testing.T, fields [][2]string) (string, string) {
	t.Helper()
	var buf strings.Builder
	mw := multipart.NewWriter(&buf)
	for _, f := range fields {
		if f[0] == "file" {
			fw, err := mw.CreateFormFile("file", "a.txt")
			if err != nil {
				t.Fatal(err)
			}
			_, _ = io.WriteString(fw, f[1])
			continue
		}
		_ = mw.WriteField(f[0], f[1])
	}
	_ = mw.Close()
	return buf.String(), mw.FormDataContentType()
}

// Protect reads the token from a multipart form without consuming the
// upload, so the handler can still stream it.
func TestProtectMultipart(t *testing.T) {
	srv := start(t, testdata)
	tok := token(t, srv)
	send := func(fields [][2]string) tegeltest.Response {
		body, ct := multipartBody(t, fields)
		req := srv.NewRequest(http.MethodPost, "/upload", strings.NewReader(body))
		req.Header.Set("Content-Type", ct)
		return srv.Do(req)
	}
	if res := send([][2]string{{"_csrf", tok}, {"file", "hello upload"}}); res.Status != http.StatusOK || res.Body != "hello upload" {
		t.Fatalf("upload: %d %q", res.Status, res.Body)
	}
	if res := send([][2]string{{"file", "no token"}}); res.Status != http.StatusForbidden {
		t.Fatalf("no token: %d", res.Status)
	}
	if res := send([][2]string{{"_csrf", tok + "x"}, {"file", "bad"}}); res.Status != http.StatusForbidden {
		t.Fatalf("wrong token: %d", res.Status)
	}
}
