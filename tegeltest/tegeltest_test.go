package tegeltest_test

import (
	"context"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/tegeltest"
)

func TestStartServesOnRandomPortsAndStopsOnCleanup(t *testing.T) {
	var addr string
	t.Run("inner", func(t *testing.T) {
		app := tegeltest.New(t)
		app.Routes(func(r chi.Router) {
			r.Get("/ping", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("pong")) })
		})
		srv := tegeltest.Start(t, app)
		addr = strings.TrimPrefix(srv.URL, "http://")

		res := srv.Get("/ping")
		if res.Status != http.StatusOK || res.Body != "pong" {
			t.Fatalf("got %+v", res)
		}
		if res := srv.GetManagement("/health/ready"); res.Status != http.StatusOK {
			t.Fatalf("ready: %+v", res)
		}
	})
	var d net.Dialer
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if conn, err := d.DialContext(ctx, "tcp", addr); err == nil {
		_ = conn.Close()
		t.Fatalf("server still listening on %s after test cleanup", addr)
	}
}

func TestConfigAndEnvOptionsAndNoOSEnvLeak(t *testing.T) {
	t.Setenv("TEGEL_LOG_LEVEL", "garbage") // would break startup if it leaked
	app := tegeltest.New(t,
		tegeltest.WithConfig("app:\n  name: from-yaml\nserver:\n  max_body_bytes: 7\n"),
		tegeltest.WithEnv("TEGEL_SERVER_MAX_BODY_BYTES=9"),
	)
	if app.Name() != "from-yaml" || app.Server().MaxBodyBytes != 9 {
		t.Fatalf("name %q max %d", app.Name(), app.Server().MaxBodyBytes)
	}
	tegeltest.Start(t, app)
}

func TestGetJSONAndDo(t *testing.T) {
	app := tegeltest.New(t)
	app.Routes(func(r chi.Router) {
		r.Get("/json", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"n":3}`))
		})
		r.Post("/echo", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(r.Header.Get("X-Test")))
		})
	})
	srv := tegeltest.Start(t, app)

	var v struct{ N int }
	if res := srv.GetJSON("/json", &v); res.Status != http.StatusOK || v.N != 3 {
		t.Fatalf("res %+v v %+v", res, v)
	}
	req := srv.NewRequest(http.MethodPost, "/echo", strings.NewReader("x"))
	req.Header.Set("X-Test", "hdr")
	if res := srv.Do(req); res.Status != http.StatusCreated || res.Body != "hdr" || res.Header.Get("X-Request-Id") == "" {
		t.Fatalf("res %+v", res)
	}
}

func TestSharedManagementPortHelper(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_MANAGEMENT_ADDR="))
	srv := tegeltest.Start(t, app)
	if srv.ManagementURL != srv.URL+"/manage" {
		t.Fatalf("management url = %q", srv.ManagementURL)
	}
	if res := srv.GetManagement("/health/live"); res.Status != http.StatusOK {
		t.Fatalf("res %+v", res)
	}
}

func TestExtraCoreOptions(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithCoreOptions(core.WithArgs([]string{"config", "print"})))
	if err := app.RunContext(context.Background()); err != nil {
		t.Fatal(err)
	}
}
