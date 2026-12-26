package live_test

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/iszla/tegel/modules/live"
	"github.com/iszla/tegel/modules/sse"
	"github.com/iszla/tegel/modules/tenant"
)

// TestBrowserModule runs browser/live.test.mjs in Node against a real
// server, as anna in acme.
func TestBrowserModule(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("node is needed to test the browser module")
		}
		t.Skip("node is needed to test the browser module")
	}
	e := progress(t)
	target, err := url.Parse(e.srv.URL)
	e.must(err)
	transport := &http.Transport{}
	t.Cleanup(transport.CloseIdleConnections)
	var streams atomic.Int32
	var user atomic.Value
	user.Store("anna")
	mux := http.NewServeMux()
	mux.Handle("GET /live", &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(r *httputil.ProxyRequest) {
			streams.Add(1)
			r.SetURL(target)
			r.Out.Header.Set("X-Tenant", "acme")
			if u := user.Load().(string); u != "" {
				r.Out.Header.Set("Authorization", "Bearer "+u)
			}
		},
	})
	mux.HandleFunc("POST /publish", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("ephemeral") != "" {
			e.ephemeral(q.Get("topic"), "", q.Get("id"), 1) //nolint:contextcheck // the test's own tenant
			return
		}
		e.publish("acme", q.Get("topic"), "", "x", q.Get("id")) //nolint:contextcheck // the test's own tenant
		seq, err := e.live.Seq(tenant.With(r.Context(), "acme"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(strconv.FormatInt(seq, 10)))
	})
	mux.HandleFunc("GET /streams", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(strconv.Itoa(int(streams.Load()))))
	})
	mux.HandleFunc("POST /user", func(_ http.ResponseWriter, r *http.Request) { user.Store(r.URL.Query().Get("name")) })
	srv := httptest.NewServer(mux)
	defer srv.Close()

	// A service has both modules' files in one folder.
	dir := t.TempDir()
	for _, files := range []fs.FS{live.Browser, sse.Browser, os.DirFS(".")} {
		names, err := fs.Glob(files, "browser/*.*js")
		e.must(err)
		for _, name := range names {
			b, err := fs.ReadFile(files, name)
			e.must(err)
			e.must(os.WriteFile(filepath.Join(dir, filepath.Base(name)), b, 0o600))
		}
	}
	cmd := exec.CommandContext(t.Context(), node, "--test", "live.test.mjs")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "LIVE_TEST_SERVER="+srv.URL)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
