package httpclient_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/iszla/tegel/modules/httpclient"
	"github.com/iszla/tegel/tegeltest"
)

var fast = []string{"TEGEL_HTTPCLIENT_API_RETRY_WAIT_MIN=1ms", "TEGEL_HTTPCLIENT_API_RETRY_WAIT_MAX=5ms"}

func server(t *testing.T, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return s
}

func get(t *testing.T, c *http.Client, url string) (int, string) {
	t.Helper()
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func TestRetriesTransientFailuresAndSetsUserAgent(t *testing.T) {
	var calls atomic.Int32
	var ua string
	s := server(t, func(w http.ResponseWriter, r *http.Request) {
		ua = r.UserAgent()
		if calls.Add(1) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ok"))
	})
	app := tegeltest.New(t, tegeltest.WithEnv(fast...))
	c := httpclient.New(app, "api")
	code, body := get(t, c, s.URL)
	if code != http.StatusOK || body != "ok" || calls.Load() != 3 {
		t.Fatalf("%d %q after %d calls", code, body, calls.Load())
	}
	if !strings.HasPrefix(ua, app.Name()) {
		t.Fatalf("user agent %q", ua)
	}
}

func TestGivesUpAfterRetriesAndReturnsLastResponse(t *testing.T) {
	var calls atomic.Int32
	s := server(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	})
	c := httpclient.New(tegeltest.New(t, tegeltest.WithEnv(append(fast, "TEGEL_HTTPCLIENT_API_RETRIES=1")...)), "api")
	if code, _ := get(t, c, s.URL); code != http.StatusBadGateway || calls.Load() != 2 {
		t.Fatalf("%d after %d calls", code, calls.Load())
	}
}

func TestDoesNotRetryNonIdempotentOrClientErrors(t *testing.T) {
	var calls atomic.Int32
	s := server(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path == "/404" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	c := httpclient.New(tegeltest.New(t, tegeltest.WithEnv(fast...)), "api")
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, s.URL, strings.NewReader("x"))
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	get(t, c, s.URL+"/404")
	if calls.Load() != 2 {
		t.Fatalf("calls %d", calls.Load())
	}
	// POST with an Idempotency-Key is retried, body replayed
	calls.Store(0)
	var bodies []string
	s2 := server(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	})
	req, _ = http.NewRequestWithContext(context.Background(), http.MethodPost, s2.URL, strings.NewReader("payload"))
	req.Header.Set("Idempotency-Key", "k1")
	res, err = c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK || len(bodies) != 2 || bodies[1] != "payload" {
		t.Fatalf("%d %q", res.StatusCode, bodies)
	}
}

func TestHonoursRetryAfter(t *testing.T) {
	var calls atomic.Int32
	var first time.Time
	var gap time.Duration
	s := server(t, func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			first = time.Now()
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		gap = time.Since(first)
	})
	c := httpclient.New(tegeltest.New(t, tegeltest.WithEnv("TEGEL_HTTPCLIENT_API_RETRY_WAIT_MIN=1ms", "TEGEL_HTTPCLIENT_API_RETRY_WAIT_MAX=2s")), "api")
	if code, _ := get(t, c, s.URL); code != http.StatusOK || gap < 900*time.Millisecond {
		t.Fatalf("%d gap %v", code, gap)
	}
	// Retry-After beyond retry_wait_max: give the 429 back instead of waiting
	calls.Store(0)
	c2 := httpclient.New(tegeltest.New(t, tegeltest.WithEnv(fast...)), "api")
	if code, _ := get(t, c2, s.URL); code != http.StatusTooManyRequests || calls.Load() != 1 {
		t.Fatalf("%d after %d", code, calls.Load())
	}
}

func TestRateLimitPerHost(t *testing.T) {
	s := server(t, func(http.ResponseWriter, *http.Request) {})
	c := httpclient.New(tegeltest.New(t), "api", httpclient.WithRate(2, 200*time.Millisecond))
	start := time.Now()
	for range 4 {
		get(t, c, s.URL)
	}
	// burst of 2, then one every 100ms
	if d := time.Since(start); d < 180*time.Millisecond {
		t.Fatalf("4 requests took %v", d)
	}
}

func TestRateLimitWaitRespectsContext(t *testing.T) {
	s := server(t, func(http.ResponseWriter, *http.Request) {})
	c := httpclient.New(tegeltest.New(t), "api", httpclient.WithRate(1, time.Hour))
	get(t, c, s.URL)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, s.URL, nil)
	if res, err := c.Do(req); err == nil {
		_ = res.Body.Close()
		t.Fatal("expected context error")
	}
}

func TestHeadersAndBaseTransport(t *testing.T) {
	var auth string
	s := server(t, func(_ http.ResponseWriter, r *http.Request) { auth = r.Header.Get("Authorization") })
	var wrapped atomic.Bool
	base := roundTripper(func(r *http.Request) (*http.Response, error) {
		wrapped.Store(true)
		return http.DefaultTransport.RoundTrip(r)
	})
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_HTTPCLIENT_API_HEADERS=Authorization=Bearer abc"))
	get(t, httpclient.New(app, "api", httpclient.WithTransport(base)), s.URL)
	if auth != "Bearer abc" || !wrapped.Load() {
		t.Fatalf("auth %q wrapped %v", auth, wrapped.Load())
	}
}

// Configured headers (API keys) go only to the host the call started at,
// never along a redirect to another host.
func TestHeadersStayOnTheFirstHost(t *testing.T) {
	var other atomic.Value
	elsewhere := server(t, func(_ http.ResponseWriter, r *http.Request) { other.Store(r.Header.Get("X-Api-Key")) })
	var same atomic.Value
	api := server(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/same":
			http.Redirect(w, r, "/landed", http.StatusFound)
		case "/landed":
			same.Store(r.Header.Get("X-Api-Key"))
		default:
			// The same server under another host name.
			http.Redirect(w, r, strings.Replace(elsewhere.URL, "127.0.0.1", "localhost", 1)+"/x", http.StatusFound)
		}
	})
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_HTTPCLIENT_API_HEADERS=X-Api-Key=s3cret"))
	c := httpclient.New(app, "api")
	get(t, c, api.URL+"/away")
	get(t, c, api.URL+"/same")
	if got := other.Load(); got != "" {
		t.Errorf("redirect target got %q", got)
	}
	if got := same.Load(); got != "s3cret" {
		t.Errorf("same-host redirect got %q", got)
	}
}

func TestTimeout(t *testing.T) {
	s := server(t, func(http.ResponseWriter, *http.Request) { time.Sleep(200 * time.Millisecond) })
	c := httpclient.New(tegeltest.New(t, tegeltest.WithEnv("TEGEL_HTTPCLIENT_API_TIMEOUT=50ms", "TEGEL_HTTPCLIENT_API_RETRIES=0")), "api")
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, s.URL, nil)
	if res, err := c.Do(req); err == nil {
		_ = res.Body.Close()
		t.Fatal("expected timeout")
	}
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
