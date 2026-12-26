package main

import (
	"net/http"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/iszla/tegel/tegeltest"
)

// start runs the whole service in-process on random ports.
func start(t *testing.T) *tegeltest.Server {
	t.Helper()
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_PATH="+filepath.Join(t.TempDir(), "test.db")))
	wire(app, fstest.MapFS{"index.html": {Data: []byte("<div id=root></div>")}})
	return tegeltest.Start(t, app)
}

func TestServiceIsReady(t *testing.T) {
	srv := start(t)
	if res := srv.GetManagement("/health/ready"); res.Status != http.StatusOK {
		t.Fatalf("ready: %d %s", res.Status, res.Body)
	}
}
