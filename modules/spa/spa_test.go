package spa_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/modules/spa"
	"github.com/iszla/tegel/tegeltest"
)

func dist() fstest.MapFS {
	return fstest.MapFS{
		"index.html":               {Data: []byte("<!doctype html><title>app</title>")},
		"favicon.ico":              {Data: []byte("ico")},
		"assets/index-BRZf8b3k.js": {Data: []byte("console.log(1)")},
	}
}

func start(t *testing.T, env []string, opts ...spa.Option) *tegeltest.Server {
	t.Helper()
	app := tegeltest.New(t, tegeltest.WithEnv(env...))
	app.Routes(func(r chi.Router) {
		r.Get("/api/hello", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("api")) })
	})
	spa.New(app, dist(), opts...)
	return tegeltest.Start(t, app)
}

func TestIndexAndClientRoutesServeIndexWithNoCache(t *testing.T) {
	srv := start(t, nil)
	for _, p := range []string{"/", "/todos/7", "/settings"} {
		res := srv.Get(p)
		if res.Status != http.StatusOK || !strings.Contains(res.Body, "<title>app</title>") ||
			res.Header.Get("Cache-Control") != "no-cache" || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/html") {
			t.Errorf("%s: %d %q %v", p, res.Status, res.Body, res.Header)
		}
	}
}

func TestAssetsAreImmutableAndOtherFilesRevalidate(t *testing.T) {
	srv := start(t, nil)
	res := srv.Get("/assets/index-BRZf8b3k.js")
	if res.Status != http.StatusOK || res.Body != "console.log(1)" ||
		res.Header.Get("Cache-Control") != "public, max-age=31536000, immutable" ||
		!strings.Contains(res.Header.Get("Content-Type"), "javascript") {
		t.Fatalf("asset: %d %v", res.Status, res.Header)
	}
	if res := srv.Get("/favicon.ico"); res.Status != http.StatusOK || res.Header.Get("Cache-Control") != "no-cache" {
		t.Fatalf("favicon: %d %v", res.Status, res.Header)
	}
}

func TestETagRevalidation(t *testing.T) {
	srv := start(t, nil)
	etag := srv.Get("/favicon.ico").Header.Get("ETag")
	if etag == "" {
		t.Fatal("no etag")
	}
	req := srv.NewRequest(http.MethodGet, "/favicon.ico", nil)
	req.Header.Set("If-None-Match", etag)
	if res := srv.Do(req); res.Status != http.StatusNotModified {
		t.Fatalf("status %d", res.Status)
	}
}

func TestMissingFilesAndExcludedPrefixesAre404Problems(t *testing.T) {
	srv := start(t, nil)
	for _, p := range []string{"/missing.js", "/assets/gone-12345678.css", "/api/nope", "/api"} {
		res := srv.Get(p)
		if res.Status != http.StatusNotFound || res.Header.Get("Content-Type") != "application/problem+json" {
			t.Errorf("%s: %d %q", p, res.Status, res.Header.Get("Content-Type"))
		}
	}
	if res := srv.Get("/api/hello"); res.Body != "api" {
		t.Fatalf("api route shadowed: %+v", res)
	}
	if res := srv.Get("/apiary"); res.Status != http.StatusOK {
		t.Fatalf("/apiary is not under /api: %d", res.Status)
	}
}

func TestHeadAndMethodNotAllowed(t *testing.T) {
	srv := start(t, nil)
	if res := srv.Do(srv.NewRequest(http.MethodHead, "/", nil)); res.Status != http.StatusOK || res.Body != "" {
		t.Fatalf("head: %+v", res)
	}
	if res := srv.Do(srv.NewRequest(http.MethodPost, "/todos", nil)); res.Status != http.StatusMethodNotAllowed {
		t.Fatalf("post: %d", res.Status)
	}
}

func TestMountedUnderPrefix(t *testing.T) {
	srv := start(t, []string{"TEGEL_SPA_PATH=/app"})
	if res := srv.Get("/app/"); !strings.Contains(res.Body, "<title>app</title>") {
		t.Fatalf("index: %+v", res)
	}
	if res := srv.Get("/app/deep/link"); !strings.Contains(res.Body, "<title>app</title>") {
		t.Fatalf("deep link: %+v", res)
	}
	if res := srv.Get("/app/assets/index-BRZf8b3k.js"); res.Body != "console.log(1)" {
		t.Fatalf("asset: %+v", res)
	}
	srv.Client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if res := srv.Get("/app"); res.Status != http.StatusMovedPermanently || res.Header.Get("Location") != "/app/" {
		t.Fatalf("redirect: %+v", res)
	}
	if res := srv.Get("/elsewhere"); res.Status != http.StatusNotFound {
		t.Fatalf("outside prefix: %d", res.Status)
	}
}

func TestMissingIndexFailsStartup(t *testing.T) {
	app := tegeltest.New(t)
	spa.New(app, fstest.MapFS{"other.txt": {Data: []byte("x")}})
	if err := app.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "index.html") {
		t.Fatalf("err = %v", err)
	}
}

func TestDevProxyForwardsToFrontendDevServer(t *testing.T) {
	vite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("vite " + r.URL.Path))
	}))
	t.Cleanup(vite.Close)

	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_SPA_DEV_PROXY="+vite.URL))
	spa.New(app, fstest.MapFS{}) // no index needed in dev mode
	srv := tegeltest.Start(t, app)
	if res := srv.Get("/src/main.tsx"); res.Body != "vite /src/main.tsx" {
		t.Fatalf("proxy: %+v", res)
	}
	if res := srv.Get("/api/x"); res.Status != http.StatusNotFound {
		t.Fatalf("excluded prefixes are not proxied: %+v", res)
	}
}

func TestInvalidConfig(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_SPA_DEV_PROXY=::not a url", "TEGEL_SPA_PATH=noslash"))
	spa.New(app, dist())
	err := app.Start(context.Background())
	if err == nil || !strings.Contains(err.Error(), "dev_proxy") || !strings.Contains(err.Error(), "path") {
		t.Fatalf("err = %v", err)
	}
}

func TestCodeOptions(t *testing.T) {
	srv := start(t, nil, spa.WithExclude("/rpc"), spa.WithIndex("index.html"))
	if res := srv.Get("/rpc/x"); res.Status != http.StatusNotFound {
		t.Fatalf("rpc: %d", res.Status)
	}
	if res := srv.Get("/api/nope"); res.Status != http.StatusOK {
		t.Fatalf("WithExclude replaces the default list: %d", res.Status)
	}
}

func TestPathAndImmutableOptions(t *testing.T) {
	srv := start(t, nil, spa.WithPath("/ui"), spa.WithImmutablePrefixes("/static/"))
	if res := srv.Get("/ui/assets/index-BRZf8b3k.js"); res.Header.Get("Cache-Control") != "no-cache" {
		t.Fatalf("assets/ no longer immutable: %v", res.Header)
	}
	if res := srv.Get("/ui/"); !strings.Contains(res.Body, "<title>app</title>") {
		t.Fatalf("index: %+v", res)
	}
}
