package main

import (
	"net/http"
	"testing"

	"github.com/iszla/tegel/tegeltest"
)

// start runs the whole service in-process on random ports.
func start(t *testing.T) *tegeltest.Server {
	t.Helper()
	app := tegeltest.New(t)
	wire(app)
	return tegeltest.Start(t, app)
}

func TestServiceIsReady(t *testing.T) {
	srv := start(t)
	if res := srv.GetManagement("/health/ready"); res.Status != http.StatusOK {
		t.Fatalf("ready: %d %s", res.Status, res.Body)
	}
}
