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
