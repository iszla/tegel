// Package openapi adds a Huma v2 API to a tegel app: typed, validated
// handlers that generate an OpenAPI 3.1 spec, served with a docs UI.
//
//	api := openapi.New(app, openapi.WithTitle("Shop API"))
//	huma.Get(api, "/api/todos", listTodos)
package openapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/core/config"
)

// Config is the "openapi" config section.
type Config struct {
	Title       string `config:"title"`
	Version     string `config:"version"`
	Description string `config:"description"`
	// SpecPath serves the spec at SpecPath.json and SpecPath.yaml.
	SpecPath string `config:"spec_path"`
	// DocsPath serves the docs UI; empty disables it.
	DocsPath string `config:"docs_path"`
	// DocsRenderer is scalar, stoplight or swagger-ui.
	DocsRenderer string `config:"docs_renderer"`
	// SchemasPath serves JSON schemas at SchemasPath/{name}; empty disables it.
	SchemasPath string `config:"schemas_path"`
}

// Validate checks the docs renderer and the paths.
func (c Config) Validate() error {
	var errs []error
	switch c.DocsRenderer {
	case huma.DocsRendererScalar, huma.DocsRendererStoplightElements, huma.DocsRendererSwaggerUI:
	default:
		errs = append(errs, fmt.Errorf("docs_renderer %q is not scalar, stoplight or swagger-ui", c.DocsRenderer))
	}
	for _, p := range [][2]string{{"spec_path", c.SpecPath}, {"docs_path", c.DocsPath}, {"schemas_path", c.SchemasPath}} {
		if p[1] == "" && p[0] != "spec_path" {
			continue // empty disables docs and schemas
		}
		if err := config.CheckPath(p[0], p[1]); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Option sets a code default; config still overrides it.
type Option func(*Config)

// WithTitle sets the API title (default: the app name).
func WithTitle(title string) Option { return func(c *Config) { c.Title = title } }

// WithVersion sets the API version.
func WithVersion(version string) Option { return func(c *Config) { c.Version = version } }

// WithDescription sets the API description (Markdown).
func WithDescription(d string) Option { return func(c *Config) { c.Description = d } }

// WithDocsPath sets the docs UI path; empty disables it.
func WithDocsPath(path string) Option { return func(c *Config) { c.DocsPath = path } }

// WithDocsRenderer picks scalar, stoplight or swagger-ui.
func WithDocsRenderer(r string) Option { return func(c *Config) { c.DocsRenderer = r } }

// API is a huma.API registered on the app's main router. Pass it to
// huma.Get, huma.Post, huma.Register and friends.
type API struct {
	huma.API
}

func defaultConfig() Config {
	return Config{
		Version:      "0.1.0",
		SpecPath:     "/openapi",
		DocsPath:     "/docs",
		DocsRenderer: huma.DocsRendererScalar,
		SchemasPath:  "/schemas",
	}
}

// New creates the API. Register operations before the app starts;
// registering later panics.
func New(app *core.App, opts ...Option) *API {
	cfg := defaultConfig()
	cfg.Title = app.Name()
	for _, o := range opts {
		o(&cfg)
	}
	_ = app.Bind("openapi", &cfg) // errors are reported by app.Start

	hc := huma.DefaultConfig(cfg.Title, cfg.Version)
	hc.Info.Description = cfg.Description
	if cfg.Validate() != nil {
		// huma and chi panic on bad renderers and paths; the error is
		// already recorded and Start reports it.
		def := defaultConfig()
		cfg.DocsRenderer, cfg.SpecPath, cfg.DocsPath, cfg.SchemasPath = def.DocsRenderer, def.SpecPath, def.DocsPath, def.SchemasPath
	}
	hc.OpenAPIPath = cfg.SpecPath
	hc.DocsPath = cfg.DocsPath
	hc.DocsRenderer = cfg.DocsRenderer
	hc.SchemasPath = cfg.SchemasPath
	hc.CreateHooks = nil // no "$schema" fields or Link headers in responses: DTOs stay exactly as declared
	hc.Transformers = append(hc.Transformers, hideServerErrors(app.Logger("openapi")))

	adapter := &deferredAdapter{}
	app.Routes(adapter.attach)
	api := &API{API: huma.NewAPI(hc, adapter)}
	app.Command(core.Command{
		Name:  "openapi",
		Usage: "print the OpenAPI spec (json, or: openapi yaml)",
		Run: func(_ context.Context, args []string) error {
			return api.write(app.Stdout(), args)
		},
	})
	return api
}

// hideServerErrors logs the causes of 5xx errors and drops them from the
// response: they carry driver messages, hosts and other internals. A
// handler returning a plain error gets "unexpected error occurred".
func hideServerErrors(log *slog.Logger) huma.Transformer {
	return func(ctx huma.Context, _ string, v any) (any, error) {
		em, ok := v.(*huma.ErrorModel)
		if !ok || em.Status < http.StatusInternalServerError || len(em.Errors) == 0 {
			return v, nil
		}
		causes := make([]string, len(em.Errors))
		for i, e := range em.Errors {
			causes[i] = e.Message
		}
		op := ctx.Operation()
		log.ErrorContext(ctx.Context(), "handler error", "method", op.Method, "path", ctx.URL().Path, "status", em.Status, "detail", em.Detail, "errors", causes)
		hidden := *em
		hidden.Errors = nil
		return &hidden, nil
	}
}

func (a *API) write(w io.Writer, args []string) error {
	var (
		b   []byte
		err error
	)
	switch {
	case len(args) == 0 || (len(args) == 1 && args[0] == "json"):
		b, err = json.MarshalIndent(a.OpenAPI(), "", "  ")
	case len(args) == 1 && args[0] == "yaml":
		b, err = a.OpenAPI().YAML()
	default:
		return errors.New("usage: openapi [json|yaml]")
	}
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, string(b))
	return err
}

// deferredAdapter records operations and registers them on the main router
// when core builds it at start, so registration order relative to other
// modules and middleware does not matter.
type deferredAdapter struct {
	mu     sync.Mutex
	ops    []deferredOp
	target huma.Adapter
}

type deferredOp struct {
	op      *huma.Operation
	handler func(huma.Context)
}

func (d *deferredAdapter) Handle(op *huma.Operation, handler func(huma.Context)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.target != nil {
		// The router is already serving; adding routes now would race.
		panic(fmt.Sprintf("openapi: operation %s %s registered after the app started", op.Method, op.Path))
	}
	d.ops = append(d.ops, deferredOp{op: op, handler: handler})
}

func (d *deferredAdapter) attach(r chi.Router) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.target = humachi.NewAdapter(r)
	for _, o := range d.ops {
		d.target.Handle(o.op, o.handler)
	}
	d.ops = nil
}

func (d *deferredAdapter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	target := d.target
	d.mu.Unlock()
	if target == nil {
		http.Error(w, "openapi: app not started", http.StatusServiceUnavailable)
		return
	}
	target.ServeHTTP(w, r)
}
