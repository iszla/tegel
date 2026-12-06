// Package connect serves ConnectRPC services (Connect, gRPC and gRPC-Web
// on one port) with gRPC health checking and server reflection.
package connect

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"connectrpc.com/grpchealth"
	"connectrpc.com/grpcreflect"
	"connectrpc.com/otelconnect"
	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/core/middleware"
)

// Config is the connect config section.
type Config struct {
	// Reflection serves gRPC server reflection (for grpcurl, Postman…).
	// Off by default: it lists every service to anonymous callers.
	Reflection bool `config:"reflection"`
	// Health serves grpc.health.v1.Health, backed by the app's readiness.
	Health bool `config:"health"`
	// HealthCache is how long a health answer is reused, so callers can't
	// run the readiness checks once per call (0: run them every call).
	HealthCache time.Duration `config:"health_cache"`
	// Telemetry adds OpenTelemetry RPC spans and metrics, using the global
	// providers that modules/telemetry installs.
	Telemetry bool `config:"telemetry"`
	// ReadMaxBytes limits request message size (0: no limit).
	ReadMaxBytes int `config:"read_max_bytes"`
}

// DefaultConfig returns the defaults.
func DefaultConfig() Config {
	return Config{Health: true, HealthCache: time.Second, Telemetry: true, ReadMaxBytes: 4 << 20}
}

// Validate checks the config.
func (c Config) Validate() error {
	var errs []error
	if c.ReadMaxBytes < 0 {
		errs = append(errs, errors.New("read_max_bytes must not be negative"))
	}
	if c.HealthCache < 0 {
		errs = append(errs, errors.New("health_cache must not be negative"))
	}
	return errors.Join(errs...)
}

// Connect mounts ConnectRPC handlers on the app's main server.
type Connect struct {
	app  *core.App
	cfg  Config
	log  *slog.Logger
	opts []connect.HandlerOption

	mu       sync.Mutex
	services []string
}

// New sets up ConnectRPC serving on app.
func New(app *core.App) *Connect {
	c := &Connect{app: app, cfg: DefaultConfig(), log: app.Logger("connect")}
	if err := app.Bind("connect", &c.cfg); err != nil {
		return c
	}
	interceptors := []connect.Interceptor{peerInterceptor{}}
	if c.cfg.Telemetry {
		otel, err := otelconnect.NewInterceptor()
		if err != nil {
			app.AddError(fmt.Errorf("connect: telemetry: %w", err))
		} else {
			interceptors = append(interceptors, otel)
		}
	}
	interceptors = append(interceptors, errorLogger{log: c.log})
	c.opts = []connect.HandlerOption{
		connect.WithInterceptors(interceptors...),
		connect.WithRecover(c.recover),
	}
	if c.cfg.ReadMaxBytes > 0 {
		c.opts = append(c.opts, connect.WithReadMaxBytes(c.cfg.ReadMaxBytes))
	}
	app.Routes(c.routes)
	return c
}

// Options returns the handler options to pass to generated handler
// constructors: interceptors (telemetry, error logging), panic recovery and
// limits. Append your own after them.
func (c *Connect) Options(extra ...connect.HandlerOption) []connect.HandlerOption {
	return append(slices.Clone(c.opts), extra...)
}

// Handle mounts a service handler, as returned by a generated constructor:
//
//	c.Handle(greetv1connect.NewGreetServiceHandler(srv, c.Options()...))
func (c *Connect) Handle(path string, h http.Handler) {
	name := strings.Trim(path, "/")
	c.mu.Lock()
	defer c.mu.Unlock()
	if slices.Contains(c.services, name) {
		c.app.AddError(fmt.Errorf("connect: service %s is registered twice", name))
		return
	}
	c.services = append(c.services, name)
	// connect limits each message (read_max_bytes); the server-wide body
	// limit would count a whole stream and cap messages below that.
	c.app.Mount(path, middleware.MaxBody(0)(h))
}

// Services lists the registered service names.
func (c *Connect) Services() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.services)
}

func (c *Connect) routes(r chi.Router) {
	names := c.Services()
	if c.cfg.Health {
		path, h := grpchealth.NewHandler(&checker{c: c, services: names}, c.opts...)
		r.Mount(path, h)
		names = append(names, grpchealth.HealthV1ServiceName)
	}
	if c.cfg.Reflection {
		reflector := grpcreflect.NewStaticReflector(names...)
		r.Mount(grpcreflect.NewHandlerV1(reflector, c.opts...))
		r.Mount(grpcreflect.NewHandlerV1Alpha(reflector, c.opts...))
	}
}

func (c *Connect) recover(ctx context.Context, spec connect.Spec, _ http.Header, p any) error {
	c.log.ErrorContext(ctx, "panic in RPC handler", "procedure", spec.Procedure, "panic", fmt.Sprint(p))
	return connect.NewError(connect.CodeInternal, errors.New("internal error"))
}

// checker answers gRPC health checks from the app's readiness: all
// services are as healthy as the app. Health is served on the public port,
// so the answer is reused for health_cache, and one caller at a time runs
// the checks.
type checker struct {
	c        *Connect
	services []string

	mu      sync.Mutex
	at      time.Time
	serving bool
}

func (h *checker) Check(ctx context.Context, req *grpchealth.CheckRequest) (*grpchealth.CheckResponse, error) {
	if req.Service != "" && req.Service != grpchealth.HealthV1ServiceName && !slices.Contains(h.services, req.Service) {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("unknown service %s", req.Service))
	}
	if !h.ready(ctx) {
		return &grpchealth.CheckResponse{Status: grpchealth.StatusNotServing}, nil
	}
	return &grpchealth.CheckResponse{Status: grpchealth.StatusServing}, nil
}

func (h *checker) ready(ctx context.Context) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.at.IsZero() || time.Since(h.at) >= h.c.cfg.HealthCache {
		// Without the caller's cancellation: a caller that gives up must not
		// leave a cached "not serving" for everyone. Checks have timeouts.
		h.serving = h.c.app.Health().Ready(context.WithoutCancel(ctx)).Status == "up"
		h.at = time.Now()
	}
	return h.serving
}

// errorLogger logs server-side failures (internal, unknown, data loss);
// client errors such as NotFound are not logged.
type errorLogger struct{ log *slog.Logger }

func (e errorLogger) WrapUnary(next connect.UnaryFunc) connect.UnaryFunc {
	return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
		res, err := next(ctx, req)
		e.logErr(ctx, req.Spec().Procedure, err)
		return res, err
	}
}

func (errorLogger) WrapStreamingClient(next connect.StreamingClientFunc) connect.StreamingClientFunc {
	return next
}

func (e errorLogger) WrapStreamingHandler(next connect.StreamingHandlerFunc) connect.StreamingHandlerFunc {
	return func(ctx context.Context, conn connect.StreamingHandlerConn) error {
		err := next(ctx, conn)
		e.logErr(ctx, conn.Spec().Procedure, err)
		return err
	}
}

func (e errorLogger) logErr(ctx context.Context, procedure string, err error) {
	switch connect.CodeOf(err) {
	case connect.CodeInternal, connect.CodeUnknown, connect.CodeDataLoss:
		if err != nil {
			e.log.ErrorContext(ctx, "RPC failed", "procedure", procedure, "err", err)
		}
	default:
	}
}

type peerKey struct{}

// Peer returns the calling client's address (as seen by the server, so the
// proxy's when behind one) inside an RPC handler.
func Peer(ctx context.Context) string {
	p, _ := ctx.Value(peerKey{}).(string)
	return p
}

type peerInterceptor struct{}

func (peerInterceptor) WrapUnary(next connect.UnaryFunc) connect.UnaryFunc {
	return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
		return next(context.WithValue(ctx, peerKey{}, req.Peer().Addr), req)
	}
}

func (peerInterceptor) WrapStreamingClient(next connect.StreamingClientFunc) connect.StreamingClientFunc {
	return next
}

func (peerInterceptor) WrapStreamingHandler(next connect.StreamingHandlerFunc) connect.StreamingHandlerFunc {
	return func(ctx context.Context, conn connect.StreamingHandlerConn) error {
		return next(context.WithValue(ctx, peerKey{}, conn.Peer().Addr), conn)
	}
}
