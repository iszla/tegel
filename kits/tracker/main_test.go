package main

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/iszla/tegel/modules/keyring"
	"github.com/iszla/tegel/tegeltest"
)

// env is a test app's database file and keyring key.
func env(t *testing.T, file string) tegeltest.Option {
	key, err := keyring.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	return tegeltest.WithEnv("TEGEL_DB_PATH="+filepath.Join(t.TempDir(), file), "TEGEL_KEYRING_KEYS=k1="+key)
}

func TestServiceRuns(t *testing.T) {
	app := tegeltest.New(t, env(t, "test.db"))
	wire(app, fstest.MapFS{"index.html": {Data: []byte("<div id=root></div>")}})
	srv := tegeltest.Start(t, app)
	if res := srv.GetManagement("/health/ready"); res.Status != http.StatusOK {
		t.Fatalf("ready: %d %s", res.Status, res.Body)
	}
}

func TestOpenAPIServed(t *testing.T) {
	app := tegeltest.New(t, env(t, "app.db"))
	wire(app, fstest.MapFS{"index.html": {Data: []byte("<div id=root></div>")}})
	srv := tegeltest.Start(t, app)
	res := srv.Get("/openapi.json")
	if res := srv.Get("/live?topics=tasks"); res.Status != http.StatusUnauthorized {
		t.Fatalf("live without a session: %d", res.Status)
	}
	if res.Status != 200 || !strings.Contains(res.Body, "trackerQueryTasks") || !strings.Contains(res.Body, "trackerInstallApp") {
		t.Fatalf("%d %.200s", res.Status, res.Body)
	}
}
