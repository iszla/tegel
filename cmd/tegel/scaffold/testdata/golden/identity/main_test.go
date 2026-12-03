package main

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/iszla/tegel/tegeltest"
)

// testKey is a fixed keyring key for tests only.
const testKey = "dGVnZWwgdGVzdCBrZXksIG5vdCBmb3IgcHJvZCB1c2U"

// start runs the whole service in-process on random ports.
func start(t *testing.T) *tegeltest.Server {
	t.Helper()
	app := tegeltest.New(t, tegeltest.WithEnv(
		"TEGEL_KEYRING_KEYS=test="+testKey,
		"TEGEL_DB_PATH="+filepath.Join(t.TempDir(), "test.db"),
	))
	wire(app, fstest.MapFS{"index.html": {Data: []byte("<div id=root></div>")}})
	return tegeltest.Start(t, app)
}

func TestServiceIsReady(t *testing.T) {
	srv := start(t)
	if res := srv.GetManagement("/health/ready"); res.Status != http.StatusOK {
		t.Fatalf("ready: %d %s", res.Status, res.Body)
	}
}

func TestHello(t *testing.T) {
	srv := start(t)
	var body struct{ Message string }
	if res := srv.GetJSON("/api/hello/tegel", &body); res.Status != http.StatusOK || body.Message != "Hello, tegel!" {
		t.Fatalf("%d %+v", res.Status, body)
	}
	if res := srv.Get("/api/hello/" + strings.Repeat("x", 51)); res.Status != http.StatusUnprocessableEntity {
		t.Fatalf("validation: %d", res.Status)
	}
}

func TestWelcomePage(t *testing.T) {
	srv := start(t)
	res := srv.Get("/welcome")
	if res.Status != http.StatusOK || !strings.Contains(res.Body, "Welcome to gate") || res.Header.Get("Content-Security-Policy") == "" {
		t.Fatalf("%d %s", res.Status, res.Body)
	}
}
