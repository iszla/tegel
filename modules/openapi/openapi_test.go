package openapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/openapi"
	"github.com/iszla/tegel/tegeltest"
)

type greetInput struct {
	Name string `path:"name" maxLength:"10"`
}

type greetOutput struct {
	Body struct {
		Message string `json:"message"`
	}
}

func register(api huma.API) {
	huma.Get(api, "/api/greet/{name}", func(_ context.Context, in *greetInput) (*greetOutput, error) {
		out := &greetOutput{}
		out.Body.Message = "hej " + in.Name
		return out, nil
	})
}

func TestOperationsServeAndValidate(t *testing.T) {
	app := tegeltest.New(t)
	api := openapi.New(app, openapi.WithTitle("Shop API"), openapi.WithVersion("1.2.3"))
	register(api)
	srv := tegeltest.Start(t, app)

	var out struct{ Message string }
	if res := srv.GetJSON("/api/greet/anna", &out); res.Status != http.StatusOK || out.Message != "hej anna" {
		t.Fatalf("res %+v out %+v", res, out)
	}

	res := srv.Get("/api/greet/" + strings.Repeat("x", 11))
	if res.Status != http.StatusUnprocessableEntity || res.Header.Get("Content-Type") != "application/problem+json" {
		t.Fatalf("validation: %+v", res)
	}
}

func TestSpecAndDocsAreServed(t *testing.T) {
	app := tegeltest.New(t)
	api := openapi.New(app, openapi.WithTitle("Shop API"), openapi.WithVersion("1.2.3"))
	register(api)
	srv := tegeltest.Start(t, app)

	var spec struct {
		OpenAPI string `json:"openapi"`
		Info    struct{ Title, Version string }
		Paths   map[string]any
	}
	srv.GetJSON("/openapi.json", &spec)
	if !strings.HasPrefix(spec.OpenAPI, "3.1") || spec.Info.Title != "Shop API" || spec.Info.Version != "1.2.3" {
		t.Fatalf("spec %+v", spec)
	}
	if _, ok := spec.Paths["/api/greet/{name}"]; !ok {
		t.Fatalf("paths %v", spec.Paths)
	}
	if res := srv.Get("/docs"); res.Status != http.StatusOK || !strings.Contains(res.Body, "scalar") {
		t.Fatalf("docs %d %.200s", res.Status, res.Body)
	}
}

func TestConfigOverridesCodeOptions(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv(
		"TEGEL_OPENAPI_TITLE=From Env",
		"TEGEL_OPENAPI_DOCS_PATH=",
		"TEGEL_OPENAPI_SPEC_PATH=/api/openapi",
	))
	openapi.New(app, openapi.WithTitle("From Code"))
	srv := tegeltest.Start(t, app)

	var spec struct{ Info struct{ Title string } }
	srv.GetJSON("/api/openapi.json", &spec)
	if spec.Info.Title != "From Env" {
		t.Fatalf("title %q", spec.Info.Title)
	}
	if res := srv.Get("/docs"); res.Status != http.StatusNotFound {
		t.Fatalf("docs should be disabled: %d", res.Status)
	}
}

func TestCoexistsWithPlainRoutesAndCoreMiddleware(t *testing.T) {
	app := tegeltest.New(t)
	register(openapi.New(app))
	app.Routes(func(r chi.Router) {
		r.Get("/plain", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("plain")) })
	})
	srv := tegeltest.Start(t, app)
	if res := srv.Get("/plain"); res.Body != "plain" {
		t.Fatalf("plain %+v", res)
	}
	res := srv.Get("/api/greet/x")
	if res.Header.Get("X-Request-Id") == "" || res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("core middleware not applied: %v", res.Header)
	}
}

func TestPathValidation(t *testing.T) {
	for _, env := range []string{"TEGEL_OPENAPI_SPEC_PATH=openapi", "TEGEL_OPENAPI_DOCS_PATH=/docs/", "TEGEL_OPENAPI_SCHEMAS_PATH=/s/{x}"} {
		app := tegeltest.New(t, tegeltest.WithEnv(env))
		openapi.New(app)
		if err := app.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "_path") {
			t.Errorf("%s: err = %v", env, err)
		}
	}
}

func TestDocsRendererValidation(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_OPENAPI_DOCS_RENDERER=fancy"))
	openapi.New(app)
	if err := app.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "docs_renderer") {
		t.Fatalf("err = %v", err)
	}
}

func TestSpecCanBeExportedWithoutServing(t *testing.T) {
	app := tegeltest.New(t)
	api := openapi.New(app)
	register(api)
	b, err := json.Marshal(api.OpenAPI())
	if err != nil || !strings.Contains(string(b), "/api/greet/{name}") {
		t.Fatalf("err %v spec %s", err, b)
	}
}

func TestCodeOptionsAndAdapterServeHTTP(t *testing.T) {
	app := tegeltest.New(t)
	api := openapi.New(app,
		openapi.WithDescription("All the things"),
		openapi.WithDocsPath("/reference"),
		openapi.WithDocsRenderer("swagger-ui"),
	)
	register(api)

	w := httptest.NewRecorder()
	api.Adapter().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/greet/x", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("before start: %d", w.Code)
	}

	srv := tegeltest.Start(t, app)
	if res := srv.Get("/reference"); res.Status != http.StatusOK || !strings.Contains(res.Body, "swagger") {
		t.Fatalf("docs %d", res.Status)
	}
	if api.OpenAPI().Info.Description != "All the things" {
		t.Fatalf("description %q", api.OpenAPI().Info.Description)
	}
	w = httptest.NewRecorder()
	api.Adapter().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/greet/x", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("after start: %d", w.Code)
	}
}

func TestRegisteringAfterStartPanics(t *testing.T) {
	app := tegeltest.New(t)
	api := openapi.New(app)
	tegeltest.Start(t, app)
	defer func() {
		if v := recover(); v == nil || !strings.Contains(fmt.Sprint(v), "after the app started") {
			t.Fatalf("recovered %v", v)
		}
	}()
	register(api)
}

func TestOpenAPICommandPrintsSpec(t *testing.T) {
	for args, want := range map[string]string{"openapi": `"openapi": "3.1`, "openapi yaml": "openapi: 3.1"} {
		var out strings.Builder
		app := tegeltest.New(t, tegeltest.WithCoreOptions(core.WithArgs(strings.Fields(args)), core.WithStdout(&out)))
		register(openapi.New(app))
		if err := app.RunContext(context.Background()); err != nil {
			t.Fatalf("%s: %v", args, err)
		}
		if !strings.Contains(out.String(), want) || !strings.Contains(out.String(), "/api/greet/{name}") {
			t.Fatalf("%s output:\n%.300s", args, out.String())
		}
	}
	app := tegeltest.New(t, tegeltest.WithCoreOptions(core.WithArgs([]string{"openapi", "xml"})))
	openapi.New(app)
	if err := app.RunContext(context.Background()); err == nil {
		t.Fatal("expected usage error")
	}
}

type syncBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// A 5xx error's cause goes to the log, not to the client; 4xx details stay.
func TestServerErrorCausesAreLoggedNotReturned(t *testing.T) {
	var logs syncBuffer
	app := tegeltest.New(t, tegeltest.WithCoreOptions(core.WithStdout(&logs), core.WithStderr(&logs)))
	api := openapi.New(app)
	const cause = `create user: ERROR: duplicate key value violates unique constraint "users_email_key" (SQLSTATE 23505)`
	huma.Get(api, "/api/plain", func(_ context.Context, _ *struct{}) (*struct{}, error) {
		return nil, errors.New(cause)
	})
	huma.Get(api, "/api/explicit", func(_ context.Context, _ *struct{}) (*struct{}, error) {
		return nil, huma.Error503ServiceUnavailable("try again later", errors.New("dial tcp db-internal:5432"))
	})
	huma.Get(api, "/api/bad", func(_ context.Context, _ *struct{}) (*struct{}, error) {
		return nil, huma.Error400BadRequest("bad input", errors.New("name is required"))
	})
	srv := tegeltest.Start(t, app)

	res := srv.Get("/api/plain")
	if res.Status != http.StatusInternalServerError || strings.Contains(res.Body, "SQLSTATE") || !strings.Contains(res.Body, "unexpected error occurred") {
		t.Fatalf("plain: %d %s", res.Status, res.Body)
	}
	res = srv.Get("/api/explicit")
	if res.Status != http.StatusServiceUnavailable || strings.Contains(res.Body, "db-internal") || !strings.Contains(res.Body, "try again later") {
		t.Fatalf("explicit: %d %s", res.Status, res.Body)
	}
	res = srv.Get("/api/bad")
	if res.Status != http.StatusBadRequest || !strings.Contains(res.Body, "name is required") {
		t.Fatalf("bad: %d %s", res.Status, res.Body)
	}
	if l := logs.String(); !strings.Contains(l, "SQLSTATE 23505") || !strings.Contains(l, "db-internal:5432") || !strings.Contains(l, "/api/plain") {
		t.Fatalf("logs:\n%s", l)
	}
}
