package telemetry_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/baggage"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	collectortrace "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	"google.golang.org/grpc"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/telemetry"
	"github.com/iszla/tegel/tegeltest"
)

const parentTrace = "4bf92f3577b34da6a3ce929d0e0e4736"

func routes(app *core.App) {
	app.Routes(func(r chi.Router) {
		r.Get("/items/{id}", func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("item " + chi.URLParam(r, "id")))
		})
		r.Route("/api", func(r chi.Router) {
			r.Get("/boom", func(http.ResponseWriter, *http.Request) { panic("boom") })
		})
	})
}

func newTraced(t *testing.T, opts ...tegeltest.Option) (*tegeltest.Server, *tracetest.InMemoryExporter, *telemetry.Telemetry) {
	t.Helper()
	exp := tracetest.NewInMemoryExporter()
	app := tegeltest.New(t, opts...)
	tel := telemetry.New(app, telemetry.WithSpanProcessor(sdktrace.NewSimpleSpanProcessor(exp)))
	routes(app)
	return tegeltest.Start(t, app), exp, tel
}

func attr(s tracetest.SpanStub, key string) attribute.Value {
	for _, kv := range s.Attributes {
		if string(kv.Key) == key {
			return kv.Value
		}
	}
	return attribute.Value{}
}

func serverSpan(t *testing.T, exp *tracetest.InMemoryExporter) tracetest.SpanStub {
	t.Helper()
	for _, s := range exp.GetSpans() {
		if s.SpanKind == trace.SpanKindServer {
			return s
		}
	}
	t.Fatalf("no server span in %v", exp.GetSpans())
	return tracetest.SpanStub{}
}

func TestServerSpanUsesRoutePatternAndIncomingParent(t *testing.T) {
	srv, exp, _ := newTraced(t)
	req := srv.NewRequest(http.MethodGet, "/items/42", nil)
	req.Header.Set("traceparent", "00-"+parentTrace+"-00f067aa0ba902b7-01")
	if res := srv.Do(req); res.Body != "item 42" {
		t.Fatalf("res %+v", res)
	}

	s := serverSpan(t, exp)
	if s.Name != "GET /items/{id}" || s.SpanContext.TraceID().String() != parentTrace {
		t.Fatalf("name %q trace %s", s.Name, s.SpanContext.TraceID())
	}
	if attr(s, "http.route").AsString() != "/items/{id}" || attr(s, "http.response.status_code").AsInt64() != 200 || attr(s, "http.request.method").AsString() != "GET" {
		t.Fatalf("attrs %v", s.Attributes)
	}
	if s.Status.Code == codes.Error {
		t.Fatalf("status %v", s.Status)
	}
}

func TestRecoveredPanicIsAnErrorSpanInNestedRoute(t *testing.T) {
	srv, exp, _ := newTraced(t)
	if res := srv.Get("/api/boom"); res.Status != http.StatusInternalServerError {
		t.Fatalf("status %d", res.Status)
	}
	s := serverSpan(t, exp)
	if s.Name != "GET /api/boom" || s.Status.Code != codes.Error || attr(s, "http.response.status_code").AsInt64() != 500 {
		t.Fatalf("span %q %v %v", s.Name, s.Status, s.Attributes)
	}
}

func TestUnmatchedRouteHasNoRouteAttribute(t *testing.T) {
	srv, exp, _ := newTraced(t)
	srv.Get("/nope/123")
	s := serverSpan(t, exp)
	if s.Name != "GET" || attr(s, "http.route").Type() != attribute.EMPTY {
		t.Fatalf("span %q %v", s.Name, s.Attributes)
	}
}

// Unknown methods become _OTHER, so junk methods can't fill the metric
// cardinality limit; the span keeps the original.
func TestUnknownMethodIsRecordedAsOther(t *testing.T) {
	srv, exp, _ := newTraced(t)
	for _, m := range []string{"FOO0", "FOO1", "FOO2"} {
		srv.Do(srv.NewRequest(m, "/items/1", nil))
	}
	s := serverSpan(t, exp)
	if s.Name != "HTTP" || attr(s, "http.request.method").AsString() != "_OTHER" || attr(s, "http.request.method_original").AsString() != "FOO0" {
		t.Fatalf("span %q %v", s.Name, s.Attributes)
	}
	res := srv.GetManagement("/metrics")
	if strings.Contains(res.Body, "FOO") || !strings.Contains(res.Body, `http_request_method="_OTHER"`) {
		t.Fatalf("metrics:\n%s", res.Body)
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

func TestRequestLogsCarryTraceID(t *testing.T) {
	var logs syncBuffer
	srv, _, _ := newTraced(t, tegeltest.WithCoreOptions(core.WithStdout(&logs), core.WithStderr(&logs)))
	req := srv.NewRequest(http.MethodGet, "/items/1", nil)
	req.Header.Set("traceparent", "00-"+parentTrace+"-00f067aa0ba902b7-01")
	srv.Do(req)
	for line := range strings.SplitSeq(logs.String(), "\n") {
		if strings.Contains(line, "/items/1") && strings.Contains(line, "trace_id="+parentTrace) && strings.Contains(line, "span_id=") {
			return
		}
	}
	t.Fatalf("no access log with trace id:\n%s", logs.String())
}

func TestPrometheusMetricsOnManagementPort(t *testing.T) {
	srv, _, _ := newTraced(t, tegeltest.WithEnv("TEGEL_APP_NAME=shop"))
	srv.Get("/items/1")
	srv.Get("/items/2")

	res := srv.GetManagement("/metrics")
	if res.Status != http.StatusOK {
		t.Fatalf("status %d", res.Status)
	}
	for _, want := range []string{
		`http_server_request_duration_seconds_count{`,
		`http_route="/items/{id}"`,
		`http_response_status_code="200"`,
		`go_goroutine_count`,
		`service_name="shop"`,
	} {
		if !strings.Contains(res.Body, want) {
			t.Errorf("metrics missing %s", want)
		}
	}
	if t.Failed() {
		t.Logf("%s", res.Body)
	}
	if res := srv.Get("/metrics"); res.Status != http.StatusNotFound {
		t.Fatalf("/metrics must not be public: %d", res.Status)
	}
}

func TestDisabledIsANoop(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_TELEMETRY_ENABLED=false"))
	tel := telemetry.New(app)
	routes(app)
	srv := tegeltest.Start(t, app)
	srv.Get("/items/1")
	if res := srv.GetManagement("/metrics"); res.Status != http.StatusNotFound {
		t.Fatalf("metrics %d", res.Status)
	}
	_, span := tel.Tracer("x").Start(context.Background(), "op")
	defer span.End()
	if span.SpanContext().IsValid() {
		t.Fatal("disabled tracer must not record")
	}
}

func TestTransportPropagatesTraceContext(t *testing.T) {
	_, exp, tel := newTraced(t)
	var got string
	upstream := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("traceparent")
	}))
	defer upstream.Close()

	ctx, span := tel.Tracer("test").Start(context.Background(), "parent")
	client := &http.Client{Transport: tel.Transport(nil)}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, upstream.URL, nil)
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	span.End()

	if !strings.Contains(got, span.SpanContext().TraceID().String()) {
		t.Fatalf("traceparent %q", got)
	}
	var client2 bool
	for _, s := range exp.GetSpans() {
		client2 = client2 || s.SpanKind == trace.SpanKindClient
	}
	if !client2 {
		t.Fatal("no client span")
	}
}

type collector struct {
	mu    sync.Mutex
	paths []string
}

func (c *collector) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	_, _ = io.Copy(io.Discard, r.Body)
	c.mu.Lock()
	c.paths = append(c.paths, r.URL.Path+" "+r.Header.Get("Authorization"))
	c.mu.Unlock()
	w.WriteHeader(http.StatusOK)
}

func (c *collector) has(prefix string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, p := range c.paths {
		if strings.HasPrefix(p, prefix) {
			return true
		}
	}
	return false
}

func TestOTLPHTTPExportsTracesAndMetrics(t *testing.T) {
	col := &collector{}
	upstream := httptest.NewServer(col)
	defer upstream.Close()

	app := tegeltest.New(t, tegeltest.WithEnv(
		"TEGEL_TELEMETRY_OTLP_ENDPOINT="+upstream.URL,
		"TEGEL_TELEMETRY_OTLP_HEADERS=Authorization=Bearer t0ken",
	))
	telemetry.New(app)
	routes(app)
	srv := tegeltest.Start(t, app)
	srv.Get("/items/1")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := app.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if !col.has("/v1/traces Bearer t0ken") || !col.has("/v1/metrics Bearer t0ken") {
		t.Fatalf("collector got %v", col.paths)
	}
}

type grpcTraces struct {
	collectortrace.UnimplementedTraceServiceServer
	mu    sync.Mutex
	spans int
}

func (g *grpcTraces) Export(_ context.Context, req *collectortrace.ExportTraceServiceRequest) (*collectortrace.ExportTraceServiceResponse, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, rs := range req.GetResourceSpans() {
		for _, ss := range rs.GetScopeSpans() {
			g.spans += len(ss.GetSpans())
		}
	}
	return &collectortrace.ExportTraceServiceResponse{}, nil
}

func TestOTLPGRPCExportsTraces(t *testing.T) {
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	gs := grpc.NewServer()
	traces := &grpcTraces{}
	collectortrace.RegisterTraceServiceServer(gs, traces)
	go func() { _ = gs.Serve(ln) }()
	defer gs.Stop()

	app := tegeltest.New(t, tegeltest.WithEnv(
		"TEGEL_TELEMETRY_OTLP_ENDPOINT=http://"+ln.Addr().String(),
		"TEGEL_TELEMETRY_OTLP_PROTOCOL=grpc",
		"TEGEL_TELEMETRY_OTLP_METRICS=false",
	))
	telemetry.New(app)
	routes(app)
	srv := tegeltest.Start(t, app)
	srv.Get("/items/1")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := app.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	traces.mu.Lock()
	defer traces.mu.Unlock()
	if traces.spans == 0 {
		t.Fatal("no spans exported over gRPC")
	}
}

func TestInvalidConfigIsReported(t *testing.T) {
	for env, want := range map[string]string{
		"TEGEL_TELEMETRY_OTLP_PROTOCOL=carrier-pigeon": "protocol",
		"TEGEL_TELEMETRY_SAMPLE_RATIO=1.5":             "sample_ratio",
		"TEGEL_TELEMETRY_OTLP_ENDPOINT=localhost:4318": "endpoint",
		"TEGEL_TELEMETRY_PROMETHEUS_PATH=metrics":      "prometheus.path",
		"TEGEL_TELEMETRY_TRUST_INCOMING=some":          "trust_incoming",
	} {
		app := tegeltest.New(t, tegeltest.WithEnv(env))
		telemetry.New(app)
		if err := app.Start(context.Background()); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v", env, err)
		}
	}
}

func TestSampleRatioZeroDropsRootSpans(t *testing.T) {
	srv, exp, _ := newTraced(t, tegeltest.WithEnv("TEGEL_TELEMETRY_SAMPLE_RATIO=0"))
	srv.Get("/items/1")
	if n := len(exp.GetSpans()); n != 0 {
		t.Fatalf("%d spans recorded", n)
	}
}

// newBaggageEcho starts a traced app whose /bag route echoes the tenant_id
// baggage member it sees in the request context.
func newBaggageEcho(t *testing.T, env ...string) (*tegeltest.Server, *tracetest.InMemoryExporter) {
	t.Helper()
	exp := tracetest.NewInMemoryExporter()
	app := tegeltest.New(t, tegeltest.WithEnv(env...))
	telemetry.New(app, telemetry.WithSpanProcessor(sdktrace.NewSimpleSpanProcessor(exp)))
	app.Routes(func(r chi.Router) {
		r.Get("/bag", func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(baggage.FromContext(r.Context()).Member("tenant_id").Value()))
		})
	})
	return tegeltest.Start(t, app), exp
}

// sendIncoming sends a sampled traceparent and tenant_id baggage, and
// returns the baggage the handler saw.
func sendIncoming(srv *tegeltest.Server) string {
	req := srv.NewRequest(http.MethodGet, "/bag", nil)
	req.Header.Set("traceparent", "00-"+parentTrace+"-00f067aa0ba902b7-01")
	req.Header.Set("baggage", "tenant_id=other")
	return srv.Do(req).Body
}

func TestTrustIncomingAllHonoursSampledFlagAndBaggage(t *testing.T) {
	srv, exp := newBaggageEcho(t, "TEGEL_TELEMETRY_SAMPLE_RATIO=0")
	if got := sendIncoming(srv); got != "other" {
		t.Fatalf("baggage %q", got)
	}
	if s := serverSpan(t, exp); s.SpanContext.TraceID().String() != parentTrace {
		t.Fatalf("trace %s", s.SpanContext.TraceID())
	}
}

func TestTrustIncomingNoneStartsNewRootWithoutBaggage(t *testing.T) {
	srv, exp := newBaggageEcho(t, "TEGEL_TELEMETRY_SAMPLE_RATIO=0", "TEGEL_TELEMETRY_TRUST_INCOMING=none")
	if got := sendIncoming(srv); got != "" {
		t.Fatalf("baggage %q accepted", got)
	}
	if n := len(exp.GetSpans()); n != 0 {
		t.Fatalf("client's sampled flag overrode sample_ratio=0: %d spans", n)
	}

	srv, exp = newBaggageEcho(t, "TEGEL_TELEMETRY_TRUST_INCOMING=none")
	sendIncoming(srv)
	s := serverSpan(t, exp)
	if s.SpanContext.TraceID().String() == parentTrace || s.Parent.IsValid() {
		t.Fatalf("continued the caller's trace: %s parent %v", s.SpanContext.TraceID(), s.Parent)
	}
	if len(s.Links) != 1 || s.Links[0].SpanContext.TraceID().String() != parentTrace {
		t.Fatalf("links %+v, want one to the caller's span", s.Links)
	}
}

func TestTrustIncomingTrustedProxiesHonoursOnlyProxies(t *testing.T) {
	srv, exp := newBaggageEcho(t, "TEGEL_TELEMETRY_SAMPLE_RATIO=0", "TEGEL_TELEMETRY_TRUST_INCOMING=trusted_proxies")
	if got := sendIncoming(srv); got != "" || len(exp.GetSpans()) != 0 {
		t.Fatalf("untrusted peer: baggage %q, %d spans", got, len(exp.GetSpans()))
	}

	srv, exp = newBaggageEcho(t, "TEGEL_TELEMETRY_SAMPLE_RATIO=0", "TEGEL_TELEMETRY_TRUST_INCOMING=trusted_proxies",
		"TEGEL_SERVER_TRUSTED_PROXIES=127.0.0.1,::1")
	if got := sendIncoming(srv); got != "other" {
		t.Fatalf("trusted proxy: baggage %q", got)
	}
	if s := serverSpan(t, exp); s.SpanContext.TraceID().String() != parentTrace {
		t.Fatalf("trusted proxy: trace %s", s.SpanContext.TraceID())
	}
}
