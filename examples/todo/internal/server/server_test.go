package server_test

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/iszla/tegel/examples/todo/internal/server"
	"github.com/iszla/tegel/tegeltest"
)

type todoDTO struct {
	ID        int64  `json:"id"`
	Title     string `json:"title"`
	Done      bool   `json:"done"`
	CreatedAt string `json:"created_at"`
}

func web() fstest.MapFS {
	return fstest.MapFS{
		"index.html":               {Data: []byte("<!doctype html><div id=root></div>")},
		"assets/index-abc12345.js": {Data: []byte("app()")},
	}
}

func start(t *testing.T) *tegeltest.Server {
	t.Helper()
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_PATH="+filepath.Join(t.TempDir(), "todo.db")))
	server.Wire(app, web())
	return tegeltest.Start(t, app)
}

func send(t *testing.T, srv *tegeltest.Server, method, path, body string) tegeltest.Response {
	t.Helper()
	req := srv.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	return srv.Do(req)
}

func decode[T any](t *testing.T, res tegeltest.Response) T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(res.Body), &v); err != nil {
		t.Fatalf("decode %q: %v", res.Body, err)
	}
	return v
}

func TestTodoLifecycle(t *testing.T) {
	srv := start(t)

	res := send(t, srv, http.MethodPost, "/api/todos", `{"title":"buy milk"}`)
	if res.Status != http.StatusCreated {
		t.Fatalf("create: %d %s", res.Status, res.Body)
	}
	created := decode[todoDTO](t, res)
	if created.ID == 0 || created.Title != "buy milk" || created.Done || created.CreatedAt == "" {
		t.Fatalf("created %+v", created)
	}
	if loc := res.Header.Get("Location"); loc != "/api/todos/1" {
		t.Fatalf("location %q", loc)
	}
	send(t, srv, http.MethodPost, "/api/todos", `{"title":"walk the dog"}`)

	res = send(t, srv, http.MethodPatch, "/api/todos/1", `{"done":true}`)
	if updated := decode[todoDTO](t, res); res.Status != http.StatusOK || !updated.Done || updated.Title != "buy milk" {
		t.Fatalf("patch: %d %+v", res.Status, updated)
	}

	if got := decode[[]todoDTO](t, srv.Get("/api/todos")); len(got) != 2 {
		t.Fatalf("list %+v", got)
	}
	if got := decode[[]todoDTO](t, srv.Get("/api/todos?done=false")); len(got) != 1 || got[0].Title != "walk the dog" {
		t.Fatalf("done filter %+v", got)
	}
	if got := decode[[]todoDTO](t, srv.Get("/api/todos?q=MILK")); len(got) != 1 || got[0].ID != 1 {
		t.Fatalf("search %+v", got)
	}

	if res := send(t, srv, http.MethodDelete, "/api/todos/1", ""); res.Status != http.StatusNoContent {
		t.Fatalf("delete: %d", res.Status)
	}
	if res := srv.Get("/api/todos/1"); res.Status != http.StatusNotFound || res.Header.Get("Content-Type") != "application/problem+json" {
		t.Fatalf("get deleted: %d %q", res.Status, res.Header.Get("Content-Type"))
	}
	if res := send(t, srv, http.MethodDelete, "/api/todos/1", ""); res.Status != http.StatusNotFound {
		t.Fatalf("delete again: %d", res.Status)
	}
	if res := send(t, srv, http.MethodPatch, "/api/todos/99", `{"done":true}`); res.Status != http.StatusNotFound {
		t.Fatalf("patch missing: %d", res.Status)
	}
}

// The search text is matched literally: % and _ are not wildcards.
func TestSearchMatchesWildcardsLiterally(t *testing.T) {
	srv := start(t)
	for _, title := range []string{"buy milk", "100% done", "snake_case"} {
		send(t, srv, http.MethodPost, "/api/todos", `{"title":"`+title+`"}`)
	}
	for q, want := range map[string]string{"%25": "100% done", "_": "snake_case", "100%25": "100% done"} {
		if got := decode[[]todoDTO](t, srv.Get("/api/todos?q="+q)); len(got) != 1 || got[0].Title != want {
			t.Fatalf("q=%s: %+v", q, got)
		}
	}
}

func TestValidation(t *testing.T) {
	srv := start(t)
	for _, body := range []string{`{"title":""}`, `{"title":"` + strings.Repeat("x", 201) + `"}`, `{}`, `{"title":"ok","extra":1}`} {
		if res := send(t, srv, http.MethodPost, "/api/todos", body); res.Status != http.StatusUnprocessableEntity {
			t.Errorf("%.40s: %d %s", body, res.Status, res.Body)
		}
	}
	if res := srv.Get("/api/todos/abc"); res.Status != http.StatusUnprocessableEntity {
		t.Errorf("non-numeric id: %d", res.Status)
	}
}

func TestSpecSPAHealthAndMigrations(t *testing.T) {
	srv := start(t)

	var spec struct {
		Info  struct{ Title string }
		Paths map[string]any
	}
	srv.GetJSON("/openapi.json", &spec)
	if spec.Info.Title != "Todo API" || spec.Paths["/api/todos"] == nil || spec.Paths["/api/todos/{id}"] == nil {
		t.Fatalf("spec %+v", spec)
	}

	for _, p := range []string{"/", "/todos/3"} {
		if res := srv.Get(p); !strings.Contains(res.Body, `<div id=root>`) {
			t.Errorf("spa %s: %d %q", p, res.Status, res.Body)
		}
	}
	if res := srv.Get("/api/nope"); res.Status != http.StatusNotFound || res.Header.Get("Content-Type") != "application/problem+json" {
		t.Errorf("unknown api route: %d %q", res.Status, res.Header.Get("Content-Type"))
	}
	if res := srv.GetManagement("/health/ready"); res.Status != http.StatusOK || !strings.Contains(res.Body, `"db":{"status":"up"}`) {
		t.Errorf("health: %s", res.Body)
	}
}
