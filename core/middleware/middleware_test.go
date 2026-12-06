package middleware_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/iszla/tegel/core/middleware"
	"github.com/iszla/tegel/core/problem"
	"github.com/iszla/tegel/core/requestid"
)

func serve(h http.Handler, r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestFromTrustedProxyReportsClientIPDecision(t *testing.T) {
	clientIP, err := middleware.ClientIP([]string{"10.0.0.0/8"})
	if err != nil {
		t.Fatal(err)
	}
	var trusted bool
	h := clientIP(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		trusted = middleware.FromTrustedProxy(r.Context())
	}))
	for peer, want := range map[string]bool{"10.0.0.5:4000": true, "203.0.113.9:4000": false} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = peer
		serve(h, r)
		if trusted != want {
			t.Errorf("%s: trusted = %v, want %v", peer, trusted, want)
		}
	}
	if middleware.FromTrustedProxy(t.Context()) {
		t.Error("trusted without ClientIP")
	}
}

func jsonLogger(buf *bytes.Buffer) *slog.Logger {
	return slog.New(slog.NewJSONHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

func TestRequestIDGeneratesAndEchoes(t *testing.T) {
	var seen string
	h := middleware.RequestID(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		seen = requestid.From(r.Context())
	}))
	w := serve(h, httptest.NewRequest(http.MethodGet, "/", nil))
	if len(seen) != 32 || w.Header().Get(requestid.Header) != seen {
		t.Fatalf("seen %q, header %q", seen, w.Header().Get(requestid.Header))
	}
}

// An incoming X-Request-Id is kept only from a trusted proxy (ClientIP
// runs first and knows), and only when it is safe to log.
func TestRequestIDAcceptsSafeIncomingFromTrustedProxyOnly(t *testing.T) {
	var seen string
	clientIP, err := middleware.ClientIP([]string{"10.0.0.0/8"})
	if err != nil {
		t.Fatal(err)
	}
	h := clientIP(middleware.RequestID(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		seen = requestid.From(r.Context())
	})))
	request := func(peer, id string) *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = peer
		r.Header.Set(requestid.Header, id)
		return r
	}
	serve(h, request("10.0.0.5:4000", "abc-123_X.y"))
	if seen != "abc-123_X.y" {
		t.Fatalf("from proxy: seen %q", seen)
	}
	serve(h, request("203.0.113.9:4000", "abc-123_X.y"))
	if seen == "abc-123_X.y" || len(seen) != 32 {
		t.Fatalf("from client: kept %q", seen)
	}
	for _, bad := range []string{"has space", "new\nline", strings.Repeat("a", 129)} {
		serve(h, request("10.0.0.5:4000", bad))
		if seen == bad || len(seen) != 32 {
			t.Fatalf("accepted unsafe id %q -> %q", bad, seen)
		}
	}
}

// Without ClientIP in front (or with no trusted proxies) nothing is trusted.
func TestRequestIDIgnoresIncomingWithoutTrustedProxies(t *testing.T) {
	var seen string
	clientIP, err := middleware.ClientIP(nil)
	if err != nil {
		t.Fatal(err)
	}
	h := clientIP(middleware.RequestID(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		seen = requestid.From(r.Context())
	})))
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set(requestid.Header, "abc-123_X.y")
	serve(h, r)
	if seen == "abc-123_X.y" {
		t.Fatalf("kept client id %q", seen)
	}
}

func TestRecoverWritesProblemAndLogs(t *testing.T) {
	var buf bytes.Buffer
	h := middleware.RequestID(middleware.Recover(jsonLogger(&buf))(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	})))
	w := serve(h, httptest.NewRequest(http.MethodGet, "/x", nil))
	if w.Code != 500 || w.Header().Get("Content-Type") != problem.ContentType {
		t.Fatalf("code %d ct %q", w.Code, w.Header().Get("Content-Type"))
	}
	var p problem.Problem
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil || p.RequestID == "" || strings.Contains(w.Body.String(), "boom") {
		t.Fatalf("body %s", w.Body.String())
	}
	if !strings.Contains(buf.String(), "boom") || !strings.Contains(buf.String(), "stack") {
		t.Fatalf("log %s", buf.String())
	}
}

func TestRecoverRepanicsAbortHandler(t *testing.T) {
	h := middleware.Recover(slog.New(slog.DiscardHandler))(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic(http.ErrAbortHandler)
	}))
	defer func() {
		if v := recover(); !errors.Is(v.(error), http.ErrAbortHandler) {
			t.Fatalf("recovered %v", v)
		}
	}()
	serve(h, httptest.NewRequest(http.MethodGet, "/", nil))
	t.Fatal("expected panic")
}

func TestAccessLog(t *testing.T) {
	var buf bytes.Buffer
	h := middleware.AccessLog(jsonLogger(&buf))(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
		_, _ = w.Write([]byte("tea"))
	}))
	serve(h, httptest.NewRequest(http.MethodPost, "/brew?secret=x", nil))
	var rec map[string]any
	if err := json.Unmarshal(buf.Bytes(), &rec); err != nil {
		t.Fatal(err)
	}
	if rec["method"] != "POST" || rec["path"] != "/brew" || rec["status"] != float64(418) || rec["bytes"] != float64(3) || rec["level"] != "INFO" {
		t.Fatalf("rec %v", rec)
	}
	if _, ok := rec["duration"]; !ok {
		t.Fatalf("missing duration: %v", rec)
	}
}

func TestAccessLogServerErrorsAtErrorLevel(t *testing.T) {
	var buf bytes.Buffer
	h := middleware.AccessLog(jsonLogger(&buf))(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	serve(h, httptest.NewRequest(http.MethodGet, "/", nil))
	if !strings.Contains(buf.String(), `"level":"ERROR"`) {
		t.Fatalf("log %s", buf.String())
	}
}

func TestSecurityHeaders(t *testing.T) {
	h := middleware.SecurityHeaders(0)(http.NotFoundHandler())
	w := serve(h, httptest.NewRequest(http.MethodGet, "/", nil))
	for k, v := range map[string]string{
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "DENY",
		"Referrer-Policy":        "strict-origin-when-cross-origin",
	} {
		if w.Header().Get(k) != v {
			t.Errorf("%s = %q", k, w.Header().Get(k))
		}
	}
	if w.Header().Get("Strict-Transport-Security") != "" {
		t.Error("HSTS must be off by default")
	}
	w = serve(middleware.SecurityHeaders(365*24*time.Hour)(http.NotFoundHandler()), httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Header().Get("Strict-Transport-Security") != "max-age=31536000; includeSubDomains" {
		t.Errorf("HSTS = %q", w.Header().Get("Strict-Transport-Security"))
	}
}

func TestCORSDisabledWithoutOrigins(t *testing.T) {
	h := middleware.CORS(middleware.CORSConfig{})(http.NotFoundHandler())
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Origin", "https://evil.example")
	if got := serve(h, r).Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestCORSAllowsConfiguredOriginAndPreflight(t *testing.T) {
	h := middleware.CORS(middleware.CORSConfig{AllowedOrigins: []string{"https://app.example"}})(http.NotFoundHandler())
	r := httptest.NewRequest(http.MethodOptions, "/api", nil)
	r.Header.Set("Origin", "https://app.example")
	r.Header.Set("Access-Control-Request-Method", "PUT")
	w := serve(h, r)
	if w.Header().Get("Access-Control-Allow-Origin") != "https://app.example" || w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Access-Control-Allow-Methods"), "PUT") {
		t.Fatalf("code %d headers %v", w.Code, w.Header())
	}
}

func TestBodyLimit(t *testing.T) {
	var readErr error
	var n int
	h := middleware.BodyLimit(4)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		var b []byte
		b, readErr = io.ReadAll(r.Body)
		n = len(b)
	}))

	// declared too large: fails on the first read without consuming the body
	serve(h, httptest.NewRequest(http.MethodPost, "/", strings.NewReader("123456")))
	if _, ok := errors.AsType[*http.MaxBytesError](readErr); !ok || n != 0 {
		t.Fatalf("declared length: read %d, err %v", n, readErr)
	}

	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("123456"))
	r.ContentLength = -1 // chunked: limit enforced while reading
	serve(h, r)
	if _, ok := errors.AsType[*http.MaxBytesError](readErr); !ok {
		t.Fatalf("read err = %v", readErr)
	}

	readErr = nil
	inner := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { _, readErr = io.ReadAll(r.Body) })
	serve(middleware.BodyLimit(0)(inner), httptest.NewRequest(http.MethodPost, "/", strings.NewReader("123456")))
	if readErr != nil {
		t.Fatalf("limit 0 must mean unlimited, got %v", readErr)
	}
}

func TestMaxBodyOverridesTheDefaultLimit(t *testing.T) {
	var got []byte
	var readErr error
	read := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got, readErr = io.ReadAll(r.Body) })
	h := middleware.BodyLimit(4)(middleware.MaxBody(8)(read))
	serve(h, httptest.NewRequest(http.MethodPost, "/", strings.NewReader("12345678")))
	if readErr != nil || string(got) != "12345678" {
		t.Fatalf("raised: %q %v", got, readErr)
	}
	serve(h, httptest.NewRequest(http.MethodPost, "/", strings.NewReader("123456789")))
	if _, ok := errors.AsType[*http.MaxBytesError](readErr); !ok {
		t.Fatalf("over raised limit: %v", readErr)
	}
	serve(middleware.BodyLimit(4)(middleware.MaxBody(0)(read)), httptest.NewRequest(http.MethodPost, "/", strings.NewReader("123456789")))
	if readErr != nil {
		t.Fatalf("MaxBody(0) must lift the limit: %v", readErr)
	}
}

// A middleware that peeks at the body and puts it back (as ssr.Protect
// does for multipart forms) must not lose those bytes when a later
// handler changes the limit, and the new limit counts the whole body.
func TestMaxBodyKeepsABodyPutBack(t *testing.T) {
	var got []byte
	var readErr error
	peek := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			head := make([]byte, 3)
			_, _ = io.ReadFull(r.Body, head)
			r.Body = struct {
				io.Reader
				io.Closer
			}{io.MultiReader(bytes.NewReader(head), r.Body), r.Body}
			next.ServeHTTP(w, r)
		})
	}
	read := func(limit int64) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			middleware.SetMaxBody(w, r, limit)
			got, readErr = io.ReadAll(r.Body)
		})
	}
	chunked := func(body string) *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		r.ContentLength = -1
		return r
	}
	serve(middleware.BodyLimit(4)(peek(read(8))), chunked("12345678"))
	if readErr != nil || string(got) != "12345678" {
		t.Fatalf("raised after peek: %q %v", got, readErr)
	}
	serve(middleware.BodyLimit(4)(peek(read(8))), chunked("123456789"))
	if _, ok := errors.AsType[*http.MaxBytesError](readErr); !ok {
		t.Fatalf("over raised limit after peek: %q %v", got, readErr)
	}
	serve(middleware.BodyLimit(4)(peek(read(0))), chunked("123456789"))
	if readErr != nil || string(got) != "123456789" {
		t.Fatalf("lifted after peek: %q %v", got, readErr)
	}
	serve(middleware.BodyLimit(100)(peek(read(5))), chunked("123456"))
	if _, ok := errors.AsType[*http.MaxBytesError](readErr); !ok {
		t.Fatalf("lowered limit must count the peeked bytes: %q %v", got, readErr)
	}
}

func TestClientIPFromTrustedProxies(t *testing.T) {
	var seen string
	h, err := middleware.ClientIP([]string{"10.0.0.0/8", "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	handler := h(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { seen = r.RemoteAddr }))
	for _, tc := range []struct{ peer, xff, want string }{
		{"10.1.2.3:5000", "203.0.113.7", "203.0.113.7:0"},
		{"10.1.2.3:5000", "198.51.100.1, 203.0.113.7, 10.9.9.9", "203.0.113.7:0"}, // rightmost untrusted
		{"192.0.2.1:5000", "203.0.113.7", "192.0.2.1:5000"},                       // untrusted peer: ignored
		{"127.0.0.1:5000", "", "127.0.0.1:5000"},
		{"10.1.2.3:5000", "not-an-ip", "10.1.2.3:5000"},
		{"10.1.2.3:5000", "2001:db8::1", "[2001:db8::1]:0"},
	} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = tc.peer
		if tc.xff != "" {
			r.Header.Set("X-Forwarded-For", tc.xff)
		}
		serve(handler, r)
		if seen != tc.want {
			t.Errorf("%s %q: got %s want %s", tc.peer, tc.xff, seen, tc.want)
		}
	}
	if _, err := middleware.ClientIP([]string{"nope"}); err == nil {
		t.Error("bad CIDR must fail")
	}
}
