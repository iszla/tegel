package main

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/iszla/tegel/tegeltest"
)

func TestServiceRuns(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_PATH="+filepath.Join(t.TempDir(), "test.db")))
	wire(app, fstest.MapFS{"index.html": {Data: []byte("<div id=root></div>")}})
	srv := tegeltest.Start(t, app)
	if res := srv.GetManagement("/health/ready"); res.Status != http.StatusOK {
		t.Fatalf("ready: %d %s", res.Status, res.Body)
	}
}

func TestOpenAPIServed(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_PATH="+filepath.Join(t.TempDir(), "app.db")))
	wire(app, fstest.MapFS{"index.html": {Data: []byte("<div id=root></div>")}})
	srv := tegeltest.Start(t, app)
	res := srv.Get("/openapi.json")
	if res := srv.Get("/live?topics=tasks"); res.Status != http.StatusUnauthorized {
		t.Fatalf("live without a session: %d", res.Status)
	}
	if res.Status != 200 || !strings.Contains(res.Body, "trackerQueryTasks") {
		t.Fatalf("%d %.200s", res.Status, res.Body)
	}
}
