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

// In tenant path mode the app runs at /<tenant>/app and calls
// everything under that prefix (web/src/workspace/nav.ts, tenantPrefix):
// the API, uploads, the CSV export, the event stream and sign-in.
func TestAppRoutesUnderTenantPrefix(t *testing.T) {
	app := tegeltest.New(t, env(t, "test.db"), tegeltest.WithEnv(
		"TEGEL_STORAGE_ROOT="+t.TempDir(),
		"TEGEL_TENANT_MODE=path",
		"TEGEL_TENANT_TENANTS=acme,beta",
	))
	wire(app, fstest.MapFS{"index.html": {Data: []byte("<div id=root></div>")}})
	srv := tegeltest.Start(t, app)
	for _, path := range []string{"/acme/app", "/acme/app/tracker/tasks/BE-1", "/acme/tracker/tasks/BE-1"} {
		if res := srv.Get(path); res.Status != http.StatusOK || !strings.Contains(res.Body, "root") {
			t.Fatalf("app page %s: %d %s", path, res.Status, res.Body)
		}
	}
	for _, path := range []string{"/acme/api/tracker/projects", "/acme/api/tracker/attachments/att_x", "/acme/api/tracker/projects/BE/worklogs.csv", "/acme/live?topics=tasks"} {
		if res := srv.Get(path); res.Status != http.StatusUnauthorized {
			t.Fatalf("%s without a session: %d %s", path, res.Status, res.Body)
		}
	}
	req := srv.NewRequest(http.MethodPost, "/acme/api/tracker/tasks/BE-1/attachments", strings.NewReader(""))
	if res := srv.Do(req); res.Status != http.StatusUnauthorized {
		t.Fatalf("upload under the prefix without a session: %d %s", res.Status, res.Body)
	}
	req = srv.NewRequest(http.MethodPost, "/acme/auth/login", strings.NewReader(`{"username":"nobody","password":"wrong-password"}`))
	req.Header.Set("Content-Type", "application/json")
	if res := srv.Do(req); res.Status != http.StatusUnauthorized {
		t.Fatalf("login under the prefix: %d %s", res.Status, res.Body)
	}
	if res := srv.Get("/api/tracker/projects"); res.Status != http.StatusNotFound {
		t.Fatalf("me without a tenant: %d", res.Status)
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
