package main

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/iszla/tegel/tegeltest"
)

// start runs the whole service in-process on random ports.
func start(t *testing.T) *tegeltest.Server {
	t.Helper()
	app := tegeltest.New(t, tegeltest.WithEnv(
		"TEGEL_OIDC_ISSUER=http://127.0.0.1:1", // no provider: sign-in answers 503
		"TEGEL_OIDC_CLIENT_ID=test",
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
