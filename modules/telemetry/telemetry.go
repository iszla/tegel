// Package telemetry adds OpenTelemetry traces and metrics to a tegel app:
// server spans and request metrics for every HTTP request, trace IDs in
// logs, Go runtime metrics, Prometheus /metrics on the management port and
// optional OTLP export.
package telemetry

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/contrib/instrumentation/runtime"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	promexporter "go.opentelemetry.io/otel/exporters/prometheus"
	"go.opentelemetry.io/otel/metric"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
	"go.opentelemetry.io/otel/trace"
	tracenoop "go.opentelemetry.io/otel/trace/noop"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/core/config"
	"github.com/iszla/tegel/core/middleware"
)

const scope = "github.com/iszla/tegel/modules/telemetry"

// Config is the telemetry config section.
type Config struct {
	Enabled        bool              `config:"enabled"`
	ServiceName    string            `config:"service_name"`
	ServiceVersion string            `config:"service_version"`
	Attributes     map[string]string `config:"attributes"`
	SampleRatio    float64           `config:"sample_ratio"`
	TrustIncoming  string            `config:"trust_incoming"`
	RuntimeMetrics bool              `config:"runtime_metrics"`
	Global         bool              `config:"global"`
	Prometheus     PrometheusConfig  `config:"prometheus"`
	OTLP           OTLPConfig        `config:"otlp"`
}

// PrometheusConfig controls the scrape endpoint on the management port.
type PrometheusConfig struct {
	Enabled bool   `config:"enabled"`
	Path    string `config:"path"`
}

// OTLPConfig controls export to an OpenTelemetry collector. Export is off
// while Endpoint is empty.
type OTLPConfig struct {
	Endpoint       string            `config:"endpoint"`
	Protocol       string            `config:"protocol"`
	Headers        map[string]string `config:"headers"`
	Traces         bool              `config:"traces"`
	Metrics        bool              `config:"metrics"`
	MetricInterval time.Duration     `config:"metric_interval"`
}

// Validate checks the config.
func (c Config) Validate() error {
	var errs []error
	if c.SampleRatio < 0 || c.SampleRatio > 1 {
		errs = append(errs, fmt.Errorf("sample_ratio %v must be between 0 and 1", c.SampleRatio))
	}
	switch c.TrustIncoming {
	case TrustAll, TrustProxies, TrustNone:
	default:
		errs = append(errs, fmt.Errorf("trust_incoming %q must be %s, %s or %s", c.TrustIncoming, TrustAll, TrustProxies, TrustNone))
	}
	switch c.OTLP.Protocol {
	case "http/protobuf", "grpc":
	default:
		errs = append(errs, fmt.Errorf("otlp.protocol %q must be http/protobuf or grpc", c.OTLP.Protocol))
	}
	if c.OTLP.Endpoint != "" {
		u, err := url.Parse(c.OTLP.Endpoint)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			errs = append(errs, fmt.Errorf("otlp.endpoint %q must be an http:// or https:// URL", c.OTLP.Endpoint))
		}
	}
	if c.OTLP.MetricInterval <= 0 {
		errs = append(errs, errors.New("otlp.metric_interval must be positive"))
	}
	if c.Prometheus.Enabled {
		if err := config.CheckPath("prometheus.path", c.Prometheus.Path); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// DefaultConfig is the zero-config setup: tracing and Prometheus metrics on,
// OTLP export off.
func DefaultConfig() Config {
	return Config{
		Enabled:        true,
		SampleRatio:    1,
		TrustIncoming:  TrustAll,
		RuntimeMetrics: true,
		Global:         true,
		Prometheus:     PrometheusConfig{Enabled: true, Path: "/metrics"},
		OTLP:           OTLPConfig{Protocol: "http/protobuf", Traces: true, Metrics: true, MetricInterval: 30 * time.Second},
	}
}

// Values for Config.TrustIncoming: whose incoming trace context (the
// traceparent sampled flag and baggage) the server middleware honours.
const (
	// TrustAll honours every client's trace context.
	TrustAll = "all"
	// TrustProxies honours it only when the direct peer is one of
	// server.trusted_proxies.
	TrustProxies = "trusted_proxies"
	// TrustNone never honours it: every request starts a new trace, linked
	// to the caller's span.
	TrustNone = "none"
)

// Option changes the defaults in code; config still overrides them.
type Option func(*settings)

type settings struct {
	cfg        Config
	processors []sdktrace.SpanProcessor
	readers    []sdkmetric.Reader
}

// WithServiceName sets service.name (default: the app name).
func WithServiceName(name string) Option { return func(s *settings) { s.cfg.ServiceName = name } }

// WithServiceVersion sets service.version (default: the main module version).
func WithServiceVersion(v string) Option { return func(s *settings) { s.cfg.ServiceVersion = v } }

// WithSampleRatio sets the fraction of new traces that are recorded.
func WithSampleRatio(r float64) Option { return func(s *settings) { s.cfg.SampleRatio = r } }

// WithSpanProcessor adds a span processor, e.g. one wrapping a custom
// exporter or an in-memory exporter in tests.
func WithSpanProcessor(p sdktrace.SpanProcessor) Option {
	return func(s *settings) { s.processors = append(s.processors, p) }
}

// WithMetricReader adds a metric reader, e.g. a custom exporter.
func WithMetricReader(r sdkmetric.Reader) Option {
	return func(s *settings) { s.readers = append(s.readers, r) }
}

// Telemetry holds the app's tracer and meter providers.
type Telemetry struct {
	cfg        Config
	tp         trace.TracerProvider
	mp         metric.MeterProvider
	propagator propagation.TextMapPropagator
	shutdown   []func(context.Context) error

	duration metric.Float64Histogram
	active   metric.Int64UpDownCounter
}

// New sets up telemetry for app. Construct it before other modules so their
// spans are flushed last on shutdown. Nothing is sent over the network
// until the first export.
func New(app *core.App, opts ...Option) *Telemetry {
	s := &settings{cfg: DefaultConfig()}
	for _, o := range opts {
		o(s)
	}
	t := &Telemetry{
		tp:         tracenoop.NewTracerProvider(),
		mp:         metricnoop.NewMeterProvider(),
		propagator: propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}),
	}
	if err := app.Bind("telemetry", &s.cfg); err != nil {
		return t
	}
	t.cfg = s.cfg
	if !t.cfg.Enabled {
		return t
	}
	if err := t.setup(app, s); err != nil {
		app.AddError(fmt.Errorf("telemetry: %w", err))
		return t
	}

	app.Wrap(t.Middleware)
	app.Logging().AddContextAttrs(func(ctx context.Context) []slog.Attr {
		sc := trace.SpanContextFromContext(ctx)
		if !sc.IsValid() {
			return nil
		}
		return []slog.Attr{slog.String("trace_id", sc.TraceID().String()), slog.String("span_id", sc.SpanID().String())}
	})
	app.Hook(core.Hook{
		Name: "telemetry",
		Stop: func(ctx context.Context) error {
			var errs []error
			for _, f := range t.shutdown {
				errs = append(errs, f(ctx))
			}
			return errors.Join(errs...)
		},
	})
	return t
}

func (t *Telemetry) setup(app *core.App, s *settings) error {
	cfg := t.cfg
	name := cfg.ServiceName
	if name == "" {
		name = app.Name()
	}
	attrs := []attribute.KeyValue{semconv.ServiceName(name)}
	if cfg.ServiceVersion != "" {
		attrs = append(attrs, semconv.ServiceVersion(cfg.ServiceVersion))
	}
	for k, v := range cfg.Attributes {
		attrs = append(attrs, attribute.String(k, v))
	}
	res, err := resource.Merge(resource.Default(), resource.NewWithAttributes(semconv.SchemaURL, attrs...))
	if err != nil {
		return err
	}

	traceOpts := []sdktrace.TracerProviderOption{
		sdktrace.WithResource(res),
		sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.TraceIDRatioBased(cfg.SampleRatio))),
	}
	for _, p := range s.processors {
		traceOpts = append(traceOpts, sdktrace.WithSpanProcessor(p))
	}
	metricOpts := []sdkmetric.Option{sdkmetric.WithResource(res)}
	for _, r := range s.readers {
		metricOpts = append(metricOpts, sdkmetric.WithReader(r))
	}

	if cfg.Prometheus.Enabled {
		reg := prometheus.NewRegistry()
		exp, err := promexporter.New(promexporter.WithRegisterer(reg))
		if err != nil {
			return err
		}
		metricOpts = append(metricOpts, sdkmetric.WithReader(exp))
		h := promhttp.HandlerFor(reg, promhttp.HandlerOpts{})
		app.ManagementRoutes(func(r chi.Router) { r.Handle(cfg.Prometheus.Path, h) })
	}

	if cfg.OTLP.Endpoint != "" {
		if cfg.OTLP.Traces {
			exp, err := traceExporter(cfg.OTLP)
			if err != nil {
				return err
			}
			traceOpts = append(traceOpts, sdktrace.WithBatcher(exp))
		}
		if cfg.OTLP.Metrics {
			exp, err := metricExporter(cfg.OTLP)
			if err != nil {
				return err
			}
			metricOpts = append(metricOpts, sdkmetric.WithReader(sdkmetric.NewPeriodicReader(exp, sdkmetric.WithInterval(cfg.OTLP.MetricInterval))))
		}
	}

	tp := sdktrace.NewTracerProvider(traceOpts...)
	mp := sdkmetric.NewMeterProvider(metricOpts...)
	t.tp, t.mp = tp, mp
	t.shutdown = append(t.shutdown, tp.Shutdown, mp.Shutdown)

	if cfg.RuntimeMetrics {
		if err := runtime.Start(runtime.WithMeterProvider(mp)); err != nil {
			return err
		}
	}
	if cfg.Global {
		otel.SetTracerProvider(tp)
		otel.SetMeterProvider(mp)
		otel.SetTextMapPropagator(t.propagator)
	}

	meter := mp.Meter(scope)
	t.duration, err = meter.Float64Histogram("http.server.request.duration",
		metric.WithUnit("s"),
		metric.WithDescription("Duration of HTTP server requests."),
		metric.WithExplicitBucketBoundaries(0.005, 0.01, 0.025, 0.05, 0.075, 0.1, 0.25, 0.5, 0.75, 1, 2.5, 5, 7.5, 10))
	if err != nil {
		return err
	}
	t.active, err = meter.Int64UpDownCounter("http.server.active_requests",
		metric.WithUnit("{request}"),
		metric.WithDescription("Number of active HTTP server requests."))
	return err
}

func signalURL(endpoint, path string) string {
	u, _ := url.Parse(endpoint)
	u.Path = strings.TrimRight(u.Path, "/") + path
	return u.String()
}

func traceExporter(c OTLPConfig) (sdktrace.SpanExporter, error) {
	ctx := context.Background()
	if c.Protocol == "grpc" {
		return otlptracegrpc.New(ctx, otlptracegrpc.WithEndpointURL(c.Endpoint), otlptracegrpc.WithHeaders(c.Headers))
	}
	return otlptracehttp.New(ctx, otlptracehttp.WithEndpointURL(signalURL(c.Endpoint, "/v1/traces")), otlptracehttp.WithHeaders(c.Headers))
}

func metricExporter(c OTLPConfig) (sdkmetric.Exporter, error) {
	ctx := context.Background()
	if c.Protocol == "grpc" {
		return otlpmetricgrpc.New(ctx, otlpmetricgrpc.WithEndpointURL(c.Endpoint), otlpmetricgrpc.WithHeaders(c.Headers))
	}
	return otlpmetrichttp.New(ctx, otlpmetrichttp.WithEndpointURL(signalURL(c.Endpoint, "/v1/metrics")), otlpmetrichttp.WithHeaders(c.Headers))
}

// TracerProvider returns the app's tracer provider (a no-op when disabled).
func (t *Telemetry) TracerProvider() trace.TracerProvider { return t.tp }

// MeterProvider returns the app's meter provider (a no-op when disabled).
func (t *Telemetry) MeterProvider() metric.MeterProvider { return t.mp }

// Propagator returns the W3C trace context + baggage propagator.
func (t *Telemetry) Propagator() propagation.TextMapPropagator { return t.propagator }

// Tracer returns a named tracer.
func (t *Telemetry) Tracer(name string) trace.Tracer { return t.tp.Tracer(name) }

// Meter returns a named meter.
func (t *Telemetry) Meter(name string) metric.Meter { return t.mp.Meter(name) }

// Transport wraps base (http.DefaultTransport when nil) so outgoing requests
// get client spans and carry the trace context.
func (t *Telemetry) Transport(base http.RoundTripper) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	return otelhttp.NewTransport(base,
		otelhttp.WithTracerProvider(t.tp),
		otelhttp.WithMeterProvider(t.mp),
		otelhttp.WithPropagators(t.propagator))
}

// knownMethod reports whether method is recorded as is; others are _OTHER.
func knownMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodOptions, http.MethodConnect, http.MethodTrace, "QUERY":
		return true
	}
	return false
}

// trusts reports whether r's trace context and baggage are honoured.
func (t *Telemetry) trusts(r *http.Request) bool {
	switch t.cfg.TrustIncoming {
	case TrustNone:
		return false
	case TrustProxies:
		return middleware.FromTrustedProxy(r.Context())
	}
	return true
}

// Middleware records a server span and request metrics. New installs it
// outside tegel's default middleware; use it directly only for handlers
// served outside the app.
func (t *Telemetry) Middleware(next http.Handler) http.Handler {
	tracer := t.tp.Tracer(scope)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ctx := r.Context()
		var startOpts []trace.SpanStartOption
		if t.trusts(r) {
			ctx = t.propagator.Extract(ctx, propagation.HeaderCarrier(r.Header))
		} else if remote := trace.SpanContextFromContext(propagation.TraceContext{}.Extract(ctx, propagation.HeaderCarrier(r.Header))); remote.IsValid() {
			// A new root keeps sample_ratio in charge; the link still lets
			// a trace backend connect the two.
			startOpts = append(startOpts, trace.WithNewRoot(), trace.WithLinks(trace.Link{SpanContext: remote}))
		}
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		method, spanName := r.Method, r.Method
		spanAttrs := []attribute.KeyValue{semconv.URLPath(r.URL.Path), semconv.UserAgentOriginal(r.UserAgent()), semconv.ServerAddress(r.Host)}
		if !knownMethod(method) {
			// Clients pick the method; raw values would make one metric
			// series each until restart.
			method, spanName = "_OTHER", "HTTP"
			spanAttrs = append(spanAttrs, semconv.HTTPRequestMethodOriginal(r.Method))
		}
		base := []attribute.KeyValue{semconv.HTTPRequestMethodKey.String(method), semconv.URLScheme(scheme)}
		ctx, span := tracer.Start(ctx, spanName, append(startOpts,
			trace.WithSpanKind(trace.SpanKindServer),
			trace.WithAttributes(base...),
			trace.WithAttributes(spanAttrs...))...)
		defer span.End()

		// Pre-create chi's route context so the pattern is readable here once
		// the router has matched.
		rctx := chi.NewRouteContext()
		ctx = context.WithValue(ctx, chi.RouteCtxKey, rctx)
		t.active.Add(ctx, 1, metric.WithAttributes(base...))
		ww := chimw.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r.WithContext(ctx))
		t.active.Add(ctx, -1, metric.WithAttributes(base...))

		status := ww.Status()
		if status == 0 {
			status = http.StatusOK
		}
		attrs := slices.Concat(base, []attribute.KeyValue{semconv.HTTPResponseStatusCode(status)})
		if route := rctx.RoutePattern(); route != "" {
			attrs = append(attrs, semconv.HTTPRoute(route))
			span.SetName(spanName + " " + route)
		}
		span.SetAttributes(attrs...)
		if status >= http.StatusInternalServerError {
			span.SetStatus(codes.Error, http.StatusText(status))
		}
		t.duration.Record(ctx, time.Since(start).Seconds(), metric.WithAttributes(attrs...))
	})
}
