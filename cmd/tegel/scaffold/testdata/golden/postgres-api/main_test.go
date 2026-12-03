package main

import (
	"net/http"
	"strings"
	"testing"

	"github.com/iszla/tegel/tegeltest"
	"github.com/iszla/tegel/tegeltest/containers"
)

// start runs the whole service in-process on random ports.
func start(t *testing.T) *tegeltest.Server {
	t.Helper()
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_URL="+containers.Postgres(t))) // needs Docker
	wire(app)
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
