// Package core is the foundation of every tegel service: layered config,
// central logging, module lifecycle, the HTTP server with default
// middleware, health checks, the management port and CLI commands.
//
//	app := core.New()
//	db := postgres.New(app)   // modules take app plus typed dependencies
//	app.Run()
package core

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/core/config"
	"github.com/iszla/tegel/core/health"
	"github.com/iszla/tegel/core/logging"
	"github.com/iszla/tegel/core/middleware"
)

// EnvPrefix prefixes all configuration environment variables.
const EnvPrefix = "TEGEL"

// Hook is a module's lifecycle callbacks. Start runs in registration order,
// before the servers start; Stop runs in reverse, after the servers stop.
// Either may be nil.
type Hook struct {
	Name  string
	Start func(ctx context.Context) error
	Stop  func(ctx context.Context) error
}

// Command is a CLI subcommand, e.g. "migrate".
type Command struct {
	Name  string
	Usage string
	// WithHooks starts module hooks (but not the servers) around Run.
	WithHooks bool
	// HooksUntil, with WithHooks, starts only the hooks up to and including
	// the first one with this name, e.g. migrate starts the database and
	// itself but not the modules that check for tables it creates.
	HooksUntil string
	Run        func(ctx context.Context, args []string) error
}

type options struct {
	args    []string
	environ []string
	stdin   io.Reader
	stdout  io.Writer
	stderr  io.Writer
	workDir string
	files   []string
}

// Option configures New.
type Option func(*options)

// WithArgs replaces os.Args[1:].
func WithArgs(args []string) Option { return func(o *options) { o.args = args } }

// WithEnviron replaces os.Environ().
func WithEnviron(env []string) Option { return func(o *options) { o.environ = env } }

// WithStdin replaces os.Stdin, read by commands.
func WithStdin(r io.Reader) Option { return func(o *options) { o.stdin = r } }

// WithStdout replaces os.Stdout.
func WithStdout(w io.Writer) Option { return func(o *options) { o.stdout = w } }

// WithStderr replaces os.Stderr.
func WithStderr(w io.Writer) Option { return func(o *options) { o.stderr = w } }

// WithWorkDir sets where config.yaml is looked for and relative --config
// paths are resolved. Defaults to the current directory.
func WithWorkDir(dir string) Option { return func(o *options) { o.workDir = dir } }

// WithConfigFiles adds YAML files that must exist, applied before --config files.
func WithConfigFiles(paths ...string) Option {
	return func(o *options) { o.files = append(o.files, paths...) }
}

// App is a tegel service. Create it with New, hand it to module
// constructors, then call Run.
type App struct {
	opts    options
	command []string
	started time.Time

	cfg     *config.Config
	errs    []error
	appCfg  AppConfig
	server  ServerConfig
	mgmt    ManagementConfig
	logging *logging.Logging
	log     *slog.Logger
	health  *health.Registry

	mu          sync.Mutex
	hooks       []Hook
	commands    []Command
	middlewares []middleware.Middleware
	wrappers    []middleware.Middleware
	routes      []func(chi.Router)
	mgmtRoutes  []func(chi.Router)

	buildOnce   sync.Once
	mainHandler http.Handler
	mgmtHandler http.Handler

	running  *runState
	stopping chan struct{} // see Stopping
}

// New loads configuration and logging. Errors are collected and reported by
// Start or Run, so module constructors never need to check them.
func New(opts ...Option) *App {
	o := options{args: os.Args[1:], environ: os.Environ(), stdin: os.Stdin, stdout: os.Stdout, stderr: os.Stderr}
	for _, opt := range opts {
		opt(&o)
	}
	a := &App{opts: o, started: time.Now(), health: health.NewRegistry()}

	files, rest, err := parseGlobalFlags(o.args)
	a.command = rest
	if err != nil {
		a.AddError(err)
	}
	files = append(slices.Clone(o.files), files...)
	for i, f := range files {
		files[i] = a.path(f)
	}
	a.cfg, err = config.Load(config.Options{
		OptionalFiles: []string{a.path("config.yaml")},
		Files:         files,
		EnvPrefix:     EnvPrefix,
		Environ:       o.environ,
	})
	if err != nil {
		a.AddError(err)
		a.cfg, _ = config.Load(config.Options{EnvPrefix: EnvPrefix, Environ: o.environ})
	}

	a.appCfg = AppConfig{Name: filepath.Base(os.Args[0])}
	_ = a.Bind("app", &a.appCfg)
	logCfg := logging.DefaultConfig()
	if a.Bind("log", &logCfg) != nil {
		logCfg = logging.DefaultConfig()
	}
	a.server = defaultServerConfig()
	_ = a.Bind("server", &a.server)
	a.mgmt = defaultManagementConfig()
	_ = a.Bind("management", &a.mgmt)

	// Commands own stdout (e.g. `app openapi > spec.json`), so their logs
	// go to stderr even when the log output is "stdout".
	logStdout := o.stdout
	if a.CommandName() != "serve" {
		logStdout = o.stderr
	}
	a.logging, err = logging.New(logCfg, logStdout, o.stderr)
	if err != nil {
		a.AddError(err)
		a.logging, _ = logging.New(logging.DefaultConfig(), logStdout, o.stderr)
	}
	a.log = a.Logger("core")
	return a
}

func (a *App) path(p string) string {
	if a.opts.workDir == "" || filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(a.opts.workDir, p)
}

// parseGlobalFlags extracts --config/-c flags that precede the command.
func parseGlobalFlags(args []string) (files, rest []string, err error) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--config" || arg == "-c":
			if i+1 >= len(args) {
				return files, nil, fmt.Errorf("%s needs a file argument", arg)
			}
			files = append(files, args[i+1])
			i++
		case strings.HasPrefix(arg, "--config="):
			files = append(files, strings.TrimPrefix(arg, "--config="))
		default:
			return files, args[i:], nil
		}
	}
	return files, nil, nil
}

// Name is the configured service name.
func (a *App) Name() string { return a.appCfg.Name }

// Bind loads config section into target, a pointer to a struct holding the
// defaults (with code options already applied). Errors are recorded on the
// app and also returned.
func (a *App) Bind(section string, target any) error {
	err := a.cfg.Bind(section, target)
	if err != nil {
		a.AddError(err)
	}
	return err
}

// AddError records a construction error, reported together with all
// others by Start or Run.
func (a *App) AddError(err error) {
	if err == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.errs = append(a.errs, err)
}

// Err returns every construction error, including config sections and env
// variables that no module uses, or nil.
func (a *App) Err() error {
	a.mu.Lock()
	errs := append([]error(nil), a.errs...)
	a.mu.Unlock()
	for _, s := range a.cfg.Unused() {
		errs = append(errs, fmt.Errorf("unknown config section %q (no module uses it)", s))
	}
	for _, s := range a.cfg.UnusedEnv() {
		errs = append(errs, fmt.Errorf("unknown environment variable %s (no config key uses it)", s))
	}
	if len(errs) == 0 {
		return nil
	}
	return &StartupError{Errs: errs}
}

// StartupError lists every problem found while constructing the app.
type StartupError struct {
	Errs []error
}

func (e *StartupError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d startup error(s):", len(e.Errs))
	for _, err := range e.Errs {
		b.WriteString("\n  - ")
		b.WriteString(err.Error())
	}
	return b.String()
}

func (e *StartupError) Unwrap() []error { return e.Errs }

// Logger returns the named logger; levels are configured under log.levels.
func (a *App) Logger(name string) *slog.Logger { return a.logging.Logger(name) }

// Logging gives modules access to runtime levels and context attributes.
func (a *App) Logging() *logging.Logging { return a.logging }

// Health is where modules register health checks.
func (a *App) Health() *health.Registry { return a.health }

// Server returns the effective main server config.
func (a *App) Server() ServerConfig { return a.server }

// CommandName is the command this process runs: "serve" (the default),
// "config", or a module command such as "migrate". Modules use it to skip
// start-up work that only makes sense when serving.
func (a *App) CommandName() string {
	if len(a.command) == 0 {
		return "serve"
	}
	return a.command[0]
}

// Stdout is where commands print their output.
func (a *App) Stdout() io.Writer { return a.opts.stdout }

// Stdin is where commands read input (os.Stdin unless WithStdin).
func (a *App) Stdin() io.Reader { return a.opts.stdin }

// Management returns the effective management config.
func (a *App) Management() ManagementConfig { return a.mgmt }

// Hook registers module lifecycle callbacks.
func (a *App) Hook(h Hook) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.hooks = append(a.hooks, h)
}

// Command registers a CLI subcommand.
func (a *App) Command(c Command) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.commands = append(a.commands, c)
}

// Use adds middleware to the main router, after tegel's defaults. It may be
// called after routes were registered: the router is built at Start.
func (a *App) Use(mws ...middleware.Middleware) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.middlewares = append(a.middlewares, mws...)
}

// Wrap adds middleware outside tegel's defaults, so it sees every request
// first and every response last, including panics recovered as 500. Use it
// for tracing, so request logs can carry the trace ID.
func (a *App) Wrap(mws ...middleware.Middleware) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.wrappers = append(a.wrappers, mws...)
}

// Routes registers routes on the main router.
func (a *App) Routes(f func(r chi.Router)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.routes = append(a.routes, f)
}

// Mount mounts h under pattern on the main router.
func (a *App) Mount(pattern string, h http.Handler) {
	a.Routes(func(r chi.Router) { r.Mount(pattern, h) })
}

// ManagementRoutes registers routes on the management router (e.g. /metrics).
func (a *App) ManagementRoutes(f func(r chi.Router)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.mgmtRoutes = append(a.mgmtRoutes, f)
}
