package core_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/core/requestid"
)

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "c.yaml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestConfigFilesFromOptionAndFlagsInOrder(t *testing.T) {
	a := writeConfig(t, "app:\n  name: from-option\nserver:\n  max_body_bytes: 10\n")
	b := writeConfig(t, "app:\n  name: from-flag\n")
	app := core.New(
		core.WithConfigFiles(a),
		core.WithArgs([]string{"--config=" + b}),
		core.WithEnviron(testEnv),
		core.WithStderr(io.Discard),
	)
	if app.Management().BasePath != "/manage" || !app.Management().Enabled {
		t.Fatalf("management = %+v", app.Management())
	}
	if app.Name() != "from-flag" || app.Server().MaxBodyBytes != 10 {
		t.Fatalf("name %q max %d", app.Name(), app.Server().MaxBodyBytes)
	}
}

func TestConfigFlagWithoutValueIsAStartupError(t *testing.T) {
	h := newApp(t, []string{"-c"})
	if err := h.app.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "-c needs a file") {
		t.Fatalf("err = %v", err)
	}
}

func TestStartupErrorUnwraps(t *testing.T) {
	sentinel := errors.New("sentinel")
	h := newApp(t, nil)
	h.app.AddError(sentinel)
	h.app.AddError(nil) // ignored
	err := h.app.Start(context.Background())
	var se *core.StartupError
	if !errors.Is(err, sentinel) || !errors.As(err, &se) || len(se.Errs) != 1 {
		t.Fatalf("err = %v", err)
	}
}

func TestTLSFilesMustBeSetTogether(t *testing.T) {
	h := newApp(t, nil, "TEGEL_SERVER_TLS_CERT_FILE=/c.pem")
	if err := h.app.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "tls") {
		t.Fatalf("err = %v", err)
	}
}

func TestTrustedProxiesSetRemoteAddr(t *testing.T) {
	h := newApp(t, nil, "TEGEL_SERVER_TRUSTED_PROXIES=192.0.2.0/24")
	var seen string
	h.app.Routes(func(r chi.Router) {
		r.Get("/ip", func(_ http.ResponseWriter, r *http.Request) { seen = r.RemoteAddr })
	})
	req := httptest.NewRequest(http.MethodGet, "/ip", nil)
	req.RemoteAddr = "192.0.2.10:1234"
	req.Header.Set("X-Forwarded-For", "203.0.113.5")
	h.app.Handler().ServeHTTP(httptest.NewRecorder(), req)
	if seen != "203.0.113.5:0" {
		t.Fatalf("RemoteAddr %s", seen)
	}

	bad := newApp(t, nil, "TEGEL_SERVER_TRUSTED_PROXIES=caddy")
	if err := bad.app.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "trusted_proxies") {
		t.Fatalf("err = %v", err)
	}
}

func TestStdinOption(t *testing.T) {
	app := core.New(core.WithArgs(nil), core.WithEnviron(testEnv), core.WithStdin(strings.NewReader("hi")))
	b, _ := io.ReadAll(app.Stdin())
	if string(b) != "hi" {
		t.Fatalf("stdin %q", b)
	}
}

func TestHandlerWorksWithoutStarting(t *testing.T) {
	h := newApp(t, nil, "TEGEL_MANAGEMENT_ADDR=")
	h.app.Routes(func(r chi.Router) {
		r.Get("/x", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("x")) })
	})
	for path, code := range map[string]int{"/x": 200, "/manage/health/live": 200, "/manage/health/ready": 503} {
		w := httptest.NewRecorder()
		h.app.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != code {
			t.Errorf("%s: %d, want %d", path, w.Code, code)
		}
	}
}

func TestLoggingAccessorSharesLevels(t *testing.T) {
	h := newApp(t, nil)
	h.app.Logging().SetLevel("db", -4)
	if !h.app.Logger("db").Enabled(context.Background(), -4) {
		t.Fatal("level not shared")
	}
}

func TestCommandWithoutHooksAndErrors(t *testing.T) {
	ran := false
	h := newApp(t, []string{"seed"})
	rec := &recorder{}
	h.app.Hook(hook(rec, "db", nil))
	h.app.Command(core.Command{Name: "seed", Run: func(context.Context, []string) error { ran = true; return nil }})
	if err := h.app.RunContext(context.Background()); err != nil || !ran || len(rec.list()) != 0 {
		t.Fatalf("err %v ran %v hooks %v", err, ran, rec.list())
	}

	h = newApp(t, []string{"migrate"})
	h.app.Hook(hook(&recorder{}, "db", errors.New("no db")))
	h.app.Command(core.Command{Name: "migrate", WithHooks: true, Run: func(context.Context, []string) error {
		t.Fatal("must not run when hooks fail")
		return nil
	}})
	if err := h.app.RunContext(context.Background()); err == nil || !strings.Contains(err.Error(), "no db") {
		t.Fatalf("err = %v", err)
	}

	h = newApp(t, []string{"migrate"})
	h.app.AddError(errors.New("bad config"))
	h.app.Command(core.Command{Name: "migrate", Run: func(context.Context, []string) error {
		t.Fatal("must not run with startup errors")
		return nil
	}})
	if err := h.app.RunContext(context.Background()); err == nil || !strings.Contains(err.Error(), "bad config") {
		t.Fatalf("err = %v", err)
	}
}

func TestHelpAndBadConfigUsage(t *testing.T) {
	h := newApp(t, []string{"help"})
	if err := h.app.RunContext(context.Background()); err != nil || !strings.Contains(h.stderr.String(), "config print") {
		t.Fatalf("err %v stderr %s", err, h.stderr)
	}
	h = newApp(t, []string{"config", "dump"})
	if err := h.app.RunContext(context.Background()); err == nil {
		t.Fatal("expected usage error")
	}
}

func TestPortInUseFailsStartAndStopsHooks(t *testing.T) {
	first := newApp(t, nil)
	start(t, first)
	h := newApp(t, nil, "TEGEL_SERVER_ADDR="+first.app.Addr())
	rec := &recorder{}
	h.app.Hook(hook(rec, "db", nil))
	if err := h.app.Start(context.Background()); err == nil {
		t.Fatal("expected listen error")
	}
	if got := strings.Join(rec.list(), ","); got != "start db,stop db" {
		t.Fatalf("events = %s", got)
	}
}

func TestCommandNameAndStdout(t *testing.T) {
	if got := newApp(t, nil).app.CommandName(); got != "serve" {
		t.Fatalf("default = %q", got)
	}
	h := newApp(t, []string{"--config=/dev/null", "migrate", "info"})
	if got := h.app.CommandName(); got != "migrate" {
		t.Fatalf("got %q", got)
	}
	if h.app.Stdout() != h.stdout {
		t.Fatal("Stdout must be the configured writer")
	}
}

func TestCommandsLogToStderrSoStdoutStaysPipeable(t *testing.T) {
	h := newApp(t, []string{"dump"}, "TEGEL_LOG_OUTPUT=stdout") // the default
	h.app.Command(core.Command{Name: "dump", WithHooks: true, Run: func(ctx context.Context, _ []string) error {
		h.app.Logger("dump").InfoContext(ctx, "logged")
		_, err := h.app.Stdout().Write([]byte("DATA\n"))
		return err
	}})
	if err := h.app.RunContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	if h.stdout.String() != "DATA\n" {
		t.Fatalf("stdout = %q", h.stdout)
	}
	if !strings.Contains(h.stderr.String(), "logged") {
		t.Fatalf("stderr = %q", h.stderr)
	}
}

func TestWrapRunsOutsideDefaultsAndSeesRecoveredPanics(t *testing.T) {
	h := newApp(t, nil)
	var order []string
	var status int
	h.app.Wrap(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			order = append(order, "wrap:"+requestid.From(r.Context()))
			rec := &statusRecorder{ResponseWriter: w}
			next.ServeHTTP(rec, r)
			status = rec.status
		})
	})
	h.app.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			order = append(order, "use")
			next.ServeHTTP(w, r)
		})
	})
	h.app.Routes(func(r chi.Router) {
		r.Get("/boom", func(http.ResponseWriter, *http.Request) { panic("boom") })
	})
	start(t, h)
	res, _ := get(t, "http://"+h.app.Addr()+"/boom")
	if res.StatusCode != http.StatusInternalServerError || status != http.StatusInternalServerError {
		t.Fatalf("status %d, wrap saw %d", res.StatusCode, status)
	}
	// Wrap runs before the request ID middleware, so it sees no ID yet.
	if strings.Join(order, ",") != "wrap:,use" {
		t.Fatalf("order %v", order)
	}
}

// A request that panics still gets its access-log record, with status 500.
func TestAccessLogRecordsPanickingRequests(t *testing.T) {
	h := newApp(t, nil, "TEGEL_LOG_FORMAT=json")
	h.app.Routes(func(r chi.Router) {
		r.Get("/boom", func(http.ResponseWriter, *http.Request) { panic("boom") })
	})
	start(t, h)
	if res, _ := get(t, "http://"+h.app.Addr()+"/boom"); res.StatusCode != http.StatusInternalServerError {
		t.Fatalf("status %d", res.StatusCode)
	}
	if err := h.app.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(h.stderr.String()) {
		var rec struct {
			Logger string `json:"logger"`
			Path   string `json:"path"`
			Status int    `json:"status"`
			Level  string `json:"level"`
		}
		if json.Unmarshal([]byte(line), &rec) == nil && rec.Logger == "http.access" && rec.Path == "/boom" {
			if rec.Status != http.StatusInternalServerError || rec.Level != "ERROR" {
				t.Fatalf("access record %+v", rec)
			}
			return
		}
	}
	t.Fatalf("no access-log record for /boom:\n%s", h.stderr)
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// A long-lived handler that ends on Stopping lets Stop finish without
// waiting for the shutdown timeout.
func TestStoppingEndsLongLivedRequests(t *testing.T) {
	h := newApp(t, nil, "TEGEL_SERVER_SHUTDOWN_TIMEOUT=5s")
	entered := make(chan struct{})
	h.app.Routes(func(r chi.Router) {
		r.Get("/stream", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
			_ = http.NewResponseController(w).Flush()
			close(entered)
			<-h.app.Stopping()
		})
	})
	if err := h.app.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	go func() {
		res, err := http.Get("http://" + h.app.Addr() + "/stream") //nolint:noctx // test
		if err == nil {
			_ = res.Body.Close()
		}
	}()
	<-entered
	started := time.Now()
	if err := h.app.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(started); d > 2*time.Second {
		t.Fatalf("Stop took %v", d)
	}
}

// When the drain times out, the servers are closed (handlers see their
// request context end) and the stop hooks still get time of their own.
func TestShutdownTimeoutClosesServersAndLeavesHooksTime(t *testing.T) {
	h := newApp(t, nil, "TEGEL_SERVER_SHUTDOWN_TIMEOUT=200ms")
	entered, finished := make(chan struct{}), make(chan struct{})
	h.app.Routes(func(r chi.Router) {
		r.Get("/stuck", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_ = http.NewResponseController(w).Flush()
			close(entered)
			<-r.Context().Done() // ignores Stopping()
			close(finished)
		})
	})
	var hookErr error
	h.app.Hook(core.Hook{Name: "flush", Stop: func(ctx context.Context) error {
		hookErr = ctx.Err()
		return nil
	}})
	if err := h.app.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	go func() {
		res, err := http.Get("http://" + h.app.Addr() + "/stuck") //nolint:noctx // test
		if err == nil {
			_, _ = io.Copy(io.Discard, res.Body)
			_ = res.Body.Close()
		}
	}()
	<-entered
	err := h.app.Stop(context.Background())
	if err == nil || !strings.Contains(err.Error(), "shutdown http server") {
		t.Fatalf("stop: %v", err)
	}
	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("handler still running after Stop: servers were not closed")
	}
	if hookErr != nil {
		t.Fatalf("stop hook got a done context: %v", hookErr)
	}
}

// A certificate that can't be loaded fails Start, instead of leaving a
// bound port that never answers while readiness says yes.
func TestStartFailsOnBadTLSFiles(t *testing.T) {
	dir := t.TempDir()
	cert, key := filepath.Join(dir, "c.pem"), filepath.Join(dir, "k.pem")
	for _, p := range []string{cert, key} {
		if err := os.WriteFile(p, []byte("not a pem"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h := newApp(t, nil, "TEGEL_SERVER_TLS_CERT_FILE="+cert, "TEGEL_SERVER_TLS_KEY_FILE="+key)
	if err := h.app.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "tls") {
		_ = h.app.Stop(context.Background())
		t.Fatalf("err = %v", err)
	}
}

// A Stopping channel taken before Start (in a constructor) still closes.
func TestStoppingTakenBeforeStartCloses(t *testing.T) {
	h := newApp(t, nil)
	early := h.app.Stopping()
	if err := h.app.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := h.app.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-early:
	case <-time.After(time.Second):
		t.Fatal("Stopping from before Start never closed")
	}
}

func TestServesTLSWithHTTP2(t *testing.T) {
	dir := t.TempDir()
	cert, key := filepath.Join(dir, "c.pem"), filepath.Join(dir, "k.pem")
	pool := writeSelfSigned(t, cert, key)
	h := newApp(t, nil, "TEGEL_SERVER_TLS_CERT_FILE="+cert, "TEGEL_SERVER_TLS_KEY_FILE="+key)
	h.app.Routes(func(r chi.Router) {
		r.Get("/proto", func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, r.Proto) })
	})
	if err := h.app.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.app.Stop(context.Background()) })
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}, ForceAttemptHTTP2: true}}
	res, err := client.Get("https://" + h.app.Addr() + "/proto") //nolint:noctx // test
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	body, _ := io.ReadAll(res.Body)
	if string(body) != "HTTP/2.0" {
		t.Fatalf("proto %q", body)
	}
}

func writeSelfSigned(t *testing.T, certFile, keyFile string) *x509.CertPool {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1"), net.IPv6loopback},
		DNSNames:     []string{"localhost"},
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(c)
	return pool
}

// A mistyped management.base_path is a config error, not a chi panic.
func TestBadManagementBasePathIsAConfigError(t *testing.T) {
	app := core.New(core.WithArgs(nil), core.WithEnviron(append(slices.Clone(testEnv), "TEGEL_MANAGEMENT_ADDR=", "TEGEL_MANAGEMENT_BASE_PATH=manage")), core.WithStderr(io.Discard))
	if err := app.Err(); err == nil || !strings.Contains(err.Error(), "base_path") {
		t.Fatalf("err = %v", err)
	}
}
