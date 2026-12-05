package main

import (
	"net/http"
	"path/filepath"
	"testing"

	"github.com/iszla/tegel/tegeltest"
)

func TestServiceRuns(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_PATH="+filepath.Join(t.TempDir(), "test.db")))
	wire(app)
	srv := tegeltest.Start(t, app)
	if res := srv.GetManagement("/health/ready"); res.Status != http.StatusOK {
		t.Fatalf("ready: %d %s", res.Status, res.Body)
	}
}
