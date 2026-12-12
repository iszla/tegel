// Package tegeltest runs tegel apps in-process for tests.
//
//	app := tegeltest.New(t)
//	todo.New(app, ...)
//	srv := tegeltest.Start(t, app)
//	res := srv.Get("/todos")
//
// Apps get random local ports, a temporary working directory, an isolated
// environment (the process environment is never read) and logs written to
// the test output, so they only show for failing or verbose tests.
package tegeltest

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/iszla/tegel/core"
)

type options struct {
	env    []string
	config []string
	core   []core.Option
}

// Option configures New.
type Option func(*options)

// WithEnv adds KEY=VALUE environment entries, e.g. "TEGEL_DB_URL=...".
func WithEnv(kv ...string) Option { return func(o *options) { o.env = append(o.env, kv...) } }

// WithConfig adds a YAML config document, applied in order after defaults.
func WithConfig(yaml string) Option { return func(o *options) { o.config = append(o.config, yaml) } }

// WithCoreOptions passes extra options to core.New; they win over tegeltest's.
func WithCoreOptions(opts ...core.Option) Option {
	return func(o *options) { o.core = append(o.core, opts...) }
}

// DefaultEnv binds both servers to random local ports, logs readable text
// and keeps shutdown short.
func DefaultEnv() []string {
	return []string{
		"TEGEL_SERVER_ADDR=127.0.0.1:0",
		"TEGEL_MANAGEMENT_ADDR=127.0.0.1:0",
		"TEGEL_SERVER_SHUTDOWN_TIMEOUT=5s",
		"TEGEL_LOG_FORMAT=text",
	}
}

// New returns an app configured for tests. Pass it to module constructors,
// then call Start.
func New(tb testing.TB, opts ...Option) *core.App {
	tb.Helper()
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	dir := tb.TempDir()
	coreOpts := []core.Option{
		core.WithArgs(nil),
		core.WithEnviron(append(DefaultEnv(), o.env...)),
		core.WithWorkDir(dir),
		core.WithStdout(tb.Output()),
		core.WithStderr(tb.Output()),
	}
	for i, doc := range o.config {
		p := filepath.Join(dir, "tegeltest-"+string(rune('a'+i))+".yaml")
		if err := os.WriteFile(p, []byte(doc), 0o600); err != nil {
			tb.Fatalf("tegeltest: write config: %v", err)
		}
		coreOpts = append(coreOpts, core.WithConfigFiles(p))
	}
	return core.New(append(coreOpts, o.core...)...)
}

// Server is a started app with HTTP helpers bound to its listeners.
type Server struct {
	App *core.App
	// URL is the main server's base URL, e.g. http://127.0.0.1:41234.
	URL string
	// ManagementURL is the management base URL (on the main port under the
	// base path when management.addr is empty).
	ManagementURL string
	Client        *http.Client

	tb testing.TB
}

// Start starts app and stops it when the test ends. Startup errors fail the test.
func Start(tb testing.TB, app *core.App) *Server {
	tb.Helper()
	if err := app.Start(context.Background()); err != nil {
		tb.Fatalf("tegeltest: start: %v", err)
	}
	s := &Server{App: app, URL: "http://" + app.Addr(), Client: &http.Client{}, tb: tb}
	tb.Cleanup(func() {
		// A connection that never carried a request counts as busy to the
		// server: left open, it holds up Stop until shutdown_timeout.
		s.Client.CloseIdleConnections()
		http.DefaultClient.CloseIdleConnections()
		if err := app.Stop(context.Background()); err != nil {
			tb.Errorf("tegeltest: stop: %v", err)
		}
	})
	if addr := app.ManagementAddr(); addr != "" {
		s.ManagementURL = "http://" + addr
	} else {
		s.ManagementURL = s.URL + app.Management().BasePath
	}
	return s
}

// Response is a fully read HTTP response.
type Response struct {
	Status int
	Header http.Header
	Body   string
}

// NewRequest builds a request against the main server.
func (s *Server) NewRequest(method, path string, body io.Reader) *http.Request {
	s.tb.Helper()
	req, err := http.NewRequestWithContext(context.Background(), method, s.URL+path, body)
	if err != nil {
		s.tb.Fatalf("tegeltest: new request: %v", err)
	}
	return req
}

// Do sends req and reads the whole response.
func (s *Server) Do(req *http.Request) Response {
	s.tb.Helper()
	res, err := s.Client.Do(req)
	if err != nil {
		s.tb.Fatalf("tegeltest: %s %s: %v", req.Method, req.URL, err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		s.tb.Fatalf("tegeltest: read body: %v", err)
	}
	return Response{Status: res.StatusCode, Header: res.Header, Body: string(b)}
}

// Get requests path on the main server.
func (s *Server) Get(path string) Response {
	s.tb.Helper()
	return s.Do(s.NewRequest(http.MethodGet, path, nil))
}

// GetJSON requests path and decodes the body into v.
func (s *Server) GetJSON(path string, v any) Response {
	s.tb.Helper()
	res := s.Get(path)
	if err := json.Unmarshal([]byte(res.Body), v); err != nil {
		s.tb.Fatalf("tegeltest: decode %s: %v (body %q)", path, err, res.Body)
	}
	return res
}

// GetManagement requests path on the management endpoints.
func (s *Server) GetManagement(path string) Response {
	s.tb.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, s.ManagementURL+path, nil)
	if err != nil {
		s.tb.Fatalf("tegeltest: new request: %v", err)
	}
	return s.Do(req)
}
