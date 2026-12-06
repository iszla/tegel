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

func TestServiceRuns(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv(
		"TEGEL_KEYRING_KEYS=test="+testKey,
		"TEGEL_DB_PATH="+filepath.Join(t.TempDir(), "test.db"),
		"TEGEL_STORAGE_ROOT="+t.TempDir(),
	))
	wire(app, fstest.MapFS{"index.html": {Data: []byte("<div id=root></div>")}})
	srv := tegeltest.Start(t, app)
	if res := srv.GetManagement("/health/ready"); res.Status != http.StatusOK {
		t.Fatalf("ready: %d %s", res.Status, res.Body)
	}
	if res := srv.Get("/blog"); res.Status != http.StatusOK || !strings.Contains(res.Body, "No posts yet") {
		t.Fatalf("blog: %d %s", res.Status, res.Body)
	}
	if res := srv.Get("/api/blog/me"); res.Status != http.StatusUnauthorized {
		t.Fatalf("me without a session: %d", res.Status)
	}
}

// In tenant path mode the editor runs at /<tenant>/admin/blog and calls
// everything under that prefix (web/src/blog/api.ts, tenantPrefix).
func TestEditorRoutesUnderTenantPrefix(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv(
		"TEGEL_KEYRING_KEYS=test="+testKey,
		"TEGEL_DB_PATH="+filepath.Join(t.TempDir(), "test.db"),
		"TEGEL_STORAGE_ROOT="+t.TempDir(),
		"TEGEL_TENANT_MODE=path",
		"TEGEL_TENANT_TENANTS=acme,beta",
	))
	wire(app, fstest.MapFS{"index.html": {Data: []byte("<div id=root></div>")}})
	srv := tegeltest.Start(t, app)
	if res := srv.Get("/acme/admin/blog"); res.Status != http.StatusOK || !strings.Contains(res.Body, "root") {
		t.Fatalf("editor page: %d %s", res.Status, res.Body)
	}
	for _, path := range []string{"/acme/api/blog/me", "/acme/api/blog/posts"} {
		if res := srv.Get(path); res.Status != http.StatusUnauthorized {
			t.Fatalf("%s without a session: %d %s", path, res.Status, res.Body)
		}
	}
	req := srv.NewRequest(http.MethodPost, "/acme/auth/login", strings.NewReader(`{"username":"nobody","password":"wrong-password"}`))
	req.Header.Set("Content-Type", "application/json")
	if res := srv.Do(req); res.Status != http.StatusUnauthorized {
		t.Fatalf("login under the prefix: %d %s", res.Status, res.Body)
	}
	if res := srv.Get("/api/blog/me"); res.Status != http.StatusNotFound {
		t.Fatalf("me without a tenant: %d", res.Status)
	}
}
