package core_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/core/health"
	"github.com/iszla/tegel/core/problem"
	"github.com/iszla/tegel/core/requestid"
)

// testEnv binds both servers to random local ports.
var testEnv = []string{
	"TEGEL_SERVER_ADDR=127.0.0.1:0",
	"TEGEL_MANAGEMENT_ADDR=127.0.0.1:0",
	"TEGEL_LOG_OUTPUT=stderr",
}

type harness struct {
	app    *core.App
	stdout *bytes.Buffer
	stderr *bytes.Buffer
}

func newApp(t *testing.T, args []string, env ...string) harness {
	t.Helper()
	h := harness{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}}
	h.app = core.New(
		core.WithArgs(args),
		core.WithEnviron(append(slices.Clone(testEnv), env...)),
		core.WithStdout(h.stdout),
		core.WithStderr(h.stderr),
		core.WithWorkDir(t.TempDir()),
	)
	return h
}

func start(t *testing.T, h harness) {
	t.Helper()
	if err := h.app.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v\nstderr: %s", err, h.stderr)
	}
	t.Cleanup(func() { _ = h.app.Stop(context.Background()) })
}

type response struct {
	StatusCode int
	Header     http.Header
}

func get(t *testing.T, url string) (response, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return response{StatusCode: res.StatusCode, Header: res.Header}, string(b)
}

type recorder struct {
	mu     sync.Mutex
	events []string
}

func (r *recorder) add(e string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, e)
}

func (r *recorder) list() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.events)
}

func hook(rec *recorder, name string, startErr error) core.Hook {
	return core.Hook{
		Name: name,
		Start: func(context.Context) error {
			rec.add("start " + name)
			return startErr
		},
		Stop: func(context.Context) error {
			rec.add("stop " + name)
			return nil
		},
	}
}

func TestHooksStartInOrderAndStopInReverse(t *testing.T) {
	h := newApp(t, nil)
	rec := &recorder{}
	h.app.Hook(hook(rec, "a", nil))
	h.app.Hook(hook(rec, "b", nil))
	if err := h.app.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := h.app.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(rec.list(), ","); got != "start a,start b,stop b,stop a" {
		t.Fatalf("events = %s", got)
	}
}

func TestFailingStartHookStopsStartedHooks(t *testing.T) {
	h := newApp(t, nil)
	rec := &recorder{}
	h.app.Hook(hook(rec, "a", nil))
	h.app.Hook(hook(rec, "b", errors.New("db unreachable")))
	h.app.Hook(hook(rec, "c", nil))
	err := h.app.Start(context.Background())
	if err == nil || !strings.Contains(err.Error(), "db unreachable") || !strings.Contains(err.Error(), "b") {
		t.Fatalf("err = %v", err)
	}
	if got := strings.Join(rec.list(), ","); got != "start a,start b,stop a" {
		t.Fatalf("events = %s", got)
	}
}

type dbConfig struct {
	URL string `config:"url"`
}

func (c dbConfig) Validate() error {
	if c.URL == "" {
		return errors.New("url is required")
	}
	return nil
}

func TestAllConstructionErrorsAreReportedTogetherAndNothingStarts(t *testing.T) {
	dir := t.TempDir()
	cfgFile := filepath.Join(dir, "c.yaml")
	if err := os.WriteFile(cfgFile, []byte("server:\n  prot: 1\nmystery:\n  x: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newApp(t, []string{"--config", cfgFile})
	var db dbConfig
	_ = h.app.Bind("db", &db)
	h.app.AddError(errors.New("session requires a database"))
	rec := &recorder{}
	h.app.Hook(hook(rec, "a", nil))

	err := h.app.Start(context.Background())
	if err == nil {
		t.Fatal("expected error")
	}
	for _, want := range []string{"server.prot", "url is required", "session requires a database", "mystery"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error missing %q:\n%v", want, err)
		}
	}
	if len(rec.list()) != 0 {
		t.Fatalf("hooks ran: %v", rec.list())
	}
}

func TestRoutesMiddlewareAndProblemNotFound(t *testing.T) {
	h := newApp(t, nil)
	h.app.Routes(func(r chi.Router) {
		r.Get("/hello", func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("hi " + requestid.From(r.Context())[:4]))
		})
	})
	// Middleware registered after routes must still apply.
	h.app.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Module", "yes")
			next.ServeHTTP(w, r)
		})
	})
	h.app.Mount("/static", http.StripPrefix("/static", http.FileServer(http.Dir(t.TempDir()))))
	start(t, h)
	base := "http://" + h.app.Addr()

	res, body := get(t, base+"/hello")
	if res.StatusCode != http.StatusOK || !strings.HasPrefix(body, "hi ") || res.Header.Get("X-Module") != "yes" || res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("status %d body %q headers %v", res.StatusCode, body, res.Header)
	}

	res, body = get(t, base+"/nope")
	var p problem.Problem
	if res.StatusCode != http.StatusNotFound || res.Header.Get("Content-Type") != problem.ContentType || json.Unmarshal([]byte(body), &p) != nil || p.RequestID == "" {
		t.Fatalf("status %d ct %q body %s", res.StatusCode, res.Header.Get("Content-Type"), body)
	}

	req, _ := http.NewRequestWithContext(context.Background(), http.MethodDelete, base+"/hello", nil)
	res2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res2.Body.Close()
	if res2.StatusCode != http.StatusMethodNotAllowed || res2.Header.Get("Content-Type") != problem.ContentType {
		t.Fatalf("405: status %d", res2.StatusCode)
	}
}

func TestServerSpeaksH2C(t *testing.T) {
	h := newApp(t, nil)
	h.app.Routes(func(r chi.Router) {
		r.Get("/proto", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(r.Proto)) })
	})
	start(t, h)

	var protocols http.Protocols
	protocols.SetUnencryptedHTTP2(true)
	client := &http.Client{Transport: &http.Transport{Protocols: &protocols}}
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://"+h.app.Addr()+"/proto", nil)
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if string(b) != "HTTP/2.0" {
		t.Fatalf("proto = %q", b)
	}
}

func TestManagementEndpoints(t *testing.T) {
	h := newApp(t, nil, "TEGEL_APP_NAME=shop")
	h.app.Health().Add(health.Check{Name: "db", Func: func(context.Context) error { return nil }})
	h.app.ManagementRoutes(func(r chi.Router) {
		r.Get("/metrics", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("m 1")) })
	})
	start(t, h)
	base := "http://" + h.app.ManagementAddr()

	for path, want := range map[string]string{
		"/health/live":  `"status":"up"`,
		"/health/ready": `"db":{"status":"up"}`,
		"/info":         `"name":"shop"`,
		"/metrics":      "m 1",
		"/loggers":      `"root":"INFO"`,
	} {
		res, body := get(t, base+path)
		if res.StatusCode != http.StatusOK || !strings.Contains(body, want) {
			t.Errorf("%s: status %d body %q", path, res.StatusCode, body)
		}
	}
	if res, _ := get(t, base+"/debug/pprof/"); res.StatusCode != http.StatusNotFound {
		t.Errorf("pprof is on by default: %d", res.StatusCode)
	}

	// Management endpoints are not on the main port.
	if res, _ := get(t, "http://"+h.app.Addr()+"/health/ready"); res.StatusCode != http.StatusNotFound {
		t.Errorf("main port serves health: %d", res.StatusCode)
	}
}

func TestPprofWhenEnabled(t *testing.T) {
	h := newApp(t, nil, "TEGEL_MANAGEMENT_PPROF=true")
	start(t, h)
	if res, body := get(t, "http://"+h.app.ManagementAddr()+"/debug/pprof/"); res.StatusCode != http.StatusOK || !strings.Contains(body, "goroutine") {
		t.Fatalf("pprof: %d", res.StatusCode)
	}
}

// The management port answers health, loggers (writable) and pprof, so it
// listens on loopback unless an address is configured.
func TestManagementListensOnLoopbackByDefault(t *testing.T) {
	var out bytes.Buffer
	app := core.New(core.WithArgs([]string{"config", "print"}), core.WithEnviron([]string{"TEGEL_LOG_OUTPUT=stderr"}), core.WithStdout(&out), core.WithStderr(io.Discard))
	if err := app.RunContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	for line := range strings.SplitSeq(out.String(), "\n") {
		if strings.HasPrefix(line, "management.addr") && !strings.Contains(line, "127.0.0.1:9090") {
			t.Fatalf("default: %q", line)
		}
	}
	if !strings.Contains(out.String(), "management.addr") {
		t.Fatalf("no management.addr in:\n%s", out.String())
	}
}

func TestChangeLogLevelAtRuntime(t *testing.T) {
	h := newApp(t, nil)
	start(t, h)
	base := "http://" + h.app.ManagementAddr()
	log := h.app.Logger("db.pool")
	if log.Enabled(context.Background(), slog.LevelDebug) {
		t.Fatal("debug enabled before change")
	}

	req, _ := http.NewRequestWithContext(context.Background(), http.MethodPut, base+"/loggers/db", strings.NewReader(`{"level":"debug"}`))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNoContent || !log.Enabled(context.Background(), slog.LevelDebug) {
		t.Fatalf("status %d", res.StatusCode)
	}

	req, _ = http.NewRequestWithContext(context.Background(), http.MethodPut, base+"/loggers/db", strings.NewReader(`{"level":"loud"}`))
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid level: status %d", res.StatusCode)
	}

	req, _ = http.NewRequestWithContext(context.Background(), http.MethodDelete, base+"/loggers/db", nil)
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if log.Enabled(context.Background(), slog.LevelDebug) {
		t.Fatal("reset did not restore inheritance")
	}
}

func TestSharedManagementPort(t *testing.T) {
	h := newApp(t, nil, "TEGEL_MANAGEMENT_ADDR=")
	start(t, h)
	if h.app.ManagementAddr() != "" {
		t.Fatalf("management addr = %q", h.app.ManagementAddr())
	}
	res, body := get(t, "http://"+h.app.Addr()+"/manage/health/ready")
	if res.StatusCode != http.StatusOK || !strings.Contains(body, `"status":"up"`) {
		t.Fatalf("status %d body %s", res.StatusCode, body)
	}
}

func TestReadinessFollowsLifecycle(t *testing.T) {
	h := newApp(t, nil)
	if rep := h.app.Health().Ready(context.Background()); rep.Status != health.Down {
		t.Fatal("ready before start")
	}
	start(t, h)
	if rep := h.app.Health().Ready(context.Background()); rep.Status != health.Up {
		t.Fatalf("not ready after start: %+v", rep)
	}
	if err := h.app.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if rep := h.app.Health().Ready(context.Background()); rep.Status != health.Down {
		t.Fatal("ready after stop")
	}
}

func TestLogLevelsFromConfig(t *testing.T) {
	h := newApp(t, nil, "TEGEL_LOG_LEVEL=warn", "TEGEL_LOG_LEVELS=db=debug")
	ctx := context.Background()
	if !h.app.Logger("db").Enabled(ctx, slog.LevelDebug) || h.app.Logger("http").Enabled(ctx, slog.LevelInfo) {
		t.Fatal("levels not applied")
	}
}

func TestConfigPrintCommand(t *testing.T) {
	h := newApp(t, []string{"config", "print"}, "TEGEL_SERVER_READ_TIMEOUT=7s")
	if err := h.app.RunContext(context.Background()); err != nil {
		t.Fatalf("err = %v, stderr = %s", err, h.stderr)
	}
	out := h.stdout.String()
	for _, want := range []string{"KEY", "SOURCE", "server.read_timeout", "7s", "env:TEGEL_SERVER_READ_TIMEOUT", "log.level", "default"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestServeRunsUntilContextIsCancelled(t *testing.T) {
	h := newApp(t, nil)
	rec := &recorder{}
	h.app.Hook(hook(rec, "a", nil))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- h.app.RunContext(ctx) }()

	deadline := time.Now().Add(5 * time.Second)
	for h.app.Health().Ready(context.Background()).Status != health.Up {
		if time.Now().After(deadline) {
			t.Fatal("never became ready")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(rec.list(), ","); got != "start a,stop a" {
		t.Fatalf("events = %s", got)
	}
}

func TestCustomCommandWithHooks(t *testing.T) {
	h := newApp(t, []string{"migrate", "info"})
	rec := &recorder{}
	h.app.Hook(hook(rec, "db", nil))
	h.app.Command(core.Command{
		Name:      "migrate",
		Usage:     "run database migrations",
		WithHooks: true,
		Run: func(_ context.Context, args []string) error {
			rec.add("migrate " + strings.Join(args, " "))
			return nil
		},
	})
	if err := h.app.RunContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(rec.list(), ","); got != "start db,migrate info,stop db" {
		t.Fatalf("events = %s", got)
	}
}

// A command can start only the hooks it needs: those up to and including
// a named one, e.g. migrate needs the database but not the modules whose
// tables it is about to create.
func TestCommandStartsHooksUntilANamedHook(t *testing.T) {
	h := newApp(t, []string{"migrate"})
	rec := &recorder{}
	h.app.Hook(hook(rec, "db", nil))
	h.app.Hook(hook(rec, "migrate", nil))
	h.app.Hook(hook(rec, "jobs", errors.New("table missing")))
	h.app.Command(core.Command{
		Name:       "migrate",
		WithHooks:  true,
		HooksUntil: "migrate",
		Run: func(context.Context, []string) error {
			rec.add("run")
			return nil
		},
	})
	if err := h.app.RunContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(rec.list(), ","); got != "start db,start migrate,run,stop migrate,stop db" {
		t.Fatalf("events = %s", got)
	}
}

func TestCommandHooksUntilAnUnknownHookIsAnError(t *testing.T) {
	h := newApp(t, []string{"migrate"})
	rec := &recorder{}
	h.app.Hook(hook(rec, "db", nil))
	h.app.Command(core.Command{Name: "migrate", WithHooks: true, HooksUntil: "nope", Run: func(context.Context, []string) error {
		rec.add("run")
		return nil
	}})
	if err := h.app.RunContext(context.Background()); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("err = %v", err)
	}
	if got := strings.Join(rec.list(), ","); got != "" {
		t.Fatalf("events = %s", got)
	}
}

func TestUnknownCommandListsCommands(t *testing.T) {
	h := newApp(t, []string{"bogus"})
	err := h.app.RunContext(context.Background())
	if err == nil || !strings.Contains(err.Error(), "bogus") {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(h.stderr.String(), "serve") || !strings.Contains(h.stderr.String(), "config print") {
		t.Fatalf("usage not printed: %s", h.stderr)
	}
}

func TestUnknownEnvVariableFailsStart(t *testing.T) {
	h := newApp(t, nil, "TEGEL_SERVER_TRUSTED_PROXY=172.18.0.0/16")
	err := h.app.Start(context.Background())
	if err == nil || !strings.Contains(err.Error(), "TEGEL_SERVER_TRUSTED_PROXY") {
		_ = h.app.Stop(context.Background())
		t.Fatalf("err = %v", err)
	}
}

// A module whose config fails doesn't register its command; the config
// error must still be shown, not only "unknown command".
func TestUnknownCommandShowsConfigErrors(t *testing.T) {
	h := newApp(t, []string{"migrate"})
	h.app.AddError(errors.New(`config section "migrate": bad table`))
	err := h.app.RunContext(context.Background())
	if err == nil || !strings.Contains(err.Error(), "bad table") {
		t.Fatalf("err = %v", err)
	}
}

func TestDefaultConfigFileInWorkDirIsLoaded(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("app:\n  name: from-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	app := core.New(core.WithArgs(nil), core.WithEnviron(testEnv), core.WithWorkDir(dir), core.WithStderr(io.Discard))
	if app.Name() != "from-file" {
		t.Fatalf("name = %q", app.Name())
	}
}
