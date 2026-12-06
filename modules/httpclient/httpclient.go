// Package httpclient builds outbound HTTP clients with timeouts, a user
// agent, retries with backoff, per-host rate limits and an opt-in guard
// against requests to private addresses (SSRF).
package httpclient

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"regexp"
	"strconv"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/iszla/tegel/core"
)

// RateConfig allows Limit requests per Period to each host (0: no limit).
type RateConfig struct {
	Limit  int           `config:"limit"`
	Period time.Duration `config:"period"`
}

// Config is the httpclient_<name> config section.
type Config struct {
	// Timeout bounds a whole call, retries and rate-limit waits included.
	Timeout      time.Duration     `config:"timeout"`
	UserAgent    string            `config:"user_agent"`
	Headers      map[string]string `config:"headers"`
	Retries      int               `config:"retries"`
	RetryWaitMin time.Duration     `config:"retry_wait_min"`
	RetryWaitMax time.Duration     `config:"retry_wait_max"`
	Rate         RateConfig        `config:"rate"`
	// BlockPrivate refuses to connect to addresses that aren't public
	// (loopback, private, link-local, ...), checked on every dial: after
	// DNS resolution and on every redirect.
	BlockPrivate bool `config:"block_private"`
	// AllowPrivate lists addresses or CIDRs BlockPrivate lets through.
	AllowPrivate []string `config:"allow_private"`
}

// Validate checks the config.
func (c Config) Validate() error {
	var errs []error
	if c.Timeout < 0 || c.Retries < 0 {
		errs = append(errs, errors.New("timeout and retries must not be negative"))
	}
	if c.RetryWaitMin <= 0 || c.RetryWaitMax < c.RetryWaitMin {
		errs = append(errs, errors.New("retry_wait_min must be positive and at most retry_wait_max"))
	}
	if c.Rate.Limit < 0 || (c.Rate.Limit > 0 && c.Rate.Period <= 0) {
		errs = append(errs, errors.New("rate.limit needs a positive rate.period"))
	}
	if _, err := parseAllow(c.AllowPrivate); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// Option configures a client.
type Option func(*options)

type options struct {
	base http.RoundTripper
	cfg  Config
}

// WithTransport sets the transport requests finally go through, e.g.
// telemetry's tel.Transport(nil) for spans and metrics.
func WithTransport(rt http.RoundTripper) Option { return func(o *options) { o.base = rt } }

// WithRate sets the default per-host rate limit: limit requests per
// period (bursts up to limit).
func WithRate(limit int, period time.Duration) Option {
	return func(o *options) { o.cfg.Rate = RateConfig{Limit: limit, Period: period} }
}

// WithRetries sets the default number of retries.
func WithRetries(n int) Option { return func(o *options) { o.cfg.Retries = n } }

// WithBlockPrivate turns on the SSRF guard by default: use it for clients
// that call URLs users supply, such as webhooks. Config can still allow
// addresses (allow_private) or turn it off.
func WithBlockPrivate() Option { return func(o *options) { o.cfg.BlockPrivate = true } }

// WithTimeout sets the default timeout.
func WithTimeout(d time.Duration) Option { return func(o *options) { o.cfg.Timeout = d } }

var validName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// New returns a client whose settings live in section httpclient_<name>.
// Use one client per external API.
func New(app *core.App, name string, opts ...Option) *http.Client {
	o := options{base: http.DefaultTransport, cfg: Config{
		Timeout: 30 * time.Second, UserAgent: app.Name() + " (tegel)", Headers: map[string]string{},
		Retries: 2, RetryWaitMin: 500 * time.Millisecond, RetryWaitMax: 10 * time.Second,
	}}
	for _, opt := range opts {
		opt(&o)
	}
	if !validName.MatchString(name) {
		app.AddError(fmt.Errorf("httpclient: name %q must be lowercase letters, digits and _", name))
	} else {
		_ = app.Bind("httpclient_"+name, &o.cfg)
	}
	base := o.base
	if o.cfg.BlockPrivate {
		allow, _ := parseAllow(o.cfg.AllowPrivate) // Validate reports errors
		g, err := guarded(o.base, allow)
		if err != nil {
			app.AddError(fmt.Errorf("httpclient %s: %w", name, err))
		} else {
			base = g
		}
	}
	t := &transport{cfg: o.cfg, base: base, log: app.Logger("httpclient").With("client", name), hosts: map[string]*rate.Limiter{}}
	return &http.Client{Transport: t, Timeout: o.cfg.Timeout}
}

type transport struct {
	cfg  Config
	base http.RoundTripper
	log  *slog.Logger

	mu    sync.Mutex
	hosts map[string]*rate.Limiter
}

func (t *transport) limiter(host string) *rate.Limiter {
	if t.cfg.Rate.Limit == 0 {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	l, ok := t.hosts[host]
	if !ok {
		l = rate.NewLimiter(rate.Every(t.cfg.Rate.Period/time.Duration(t.cfg.Rate.Limit)), t.cfg.Rate.Limit)
		t.hosts[host] = l
	}
	return l
}

func retryable(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodPut, http.MethodDelete, http.MethodTrace:
	default:
		if r.Header.Get("Idempotency-Key") == "" {
			return false
		}
	}
	return r.Body == nil || r.Body == http.NoBody || r.GetBody != nil
}

func retryStatus(code int) bool {
	switch code {
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

// backoff is exponential with full jitter between min and max.
func (t *transport) backoff(attempt int) time.Duration {
	d := t.cfg.RetryWaitMin << attempt
	if d > t.cfg.RetryWaitMax || d <= 0 {
		d = t.cfg.RetryWaitMax
	}
	return t.cfg.RetryWaitMin + rand.N(d-t.cfg.RetryWaitMin+1) //nolint:gosec // jitter, not security
}

func retryAfter(res *http.Response) (time.Duration, bool) {
	v := res.Header.Get("Retry-After")
	if v == "" {
		return 0, false
	}
	if s, err := strconv.Atoi(v); err == nil && s >= 0 {
		return time.Duration(s) * time.Second, true
	}
	if when, err := http.ParseTime(v); err == nil {
		return max(time.Until(when), 0), true
	}
	return 0, false
}

// firstHost is the host a call started at: a redirected request carries the
// response that caused it, back to the first request.
func firstHost(req *http.Request) string {
	for req.Response != nil && req.Response.Request != nil {
		req = req.Response.Request
	}
	return req.URL.Host
}

func (t *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	ctx := req.Context()
	req = req.Clone(ctx)
	if req.Header.Get("User-Agent") == "" && t.cfg.UserAgent != "" {
		req.Header.Set("User-Agent", t.cfg.UserAgent)
	}
	if firstHost(req) == req.URL.Host {
		for k, v := range t.cfg.Headers {
			if req.Header.Get(k) == "" {
				req.Header.Set(k, v)
			}
		}
	}
	canRetry := retryable(req)
	lim := t.limiter(req.URL.Host)
	for attempt := 0; ; attempt++ {
		if lim != nil {
			if err := lim.Wait(ctx); err != nil {
				return nil, fmt.Errorf("httpclient: waiting for rate limit: %w", err)
			}
		}
		if attempt > 0 && req.GetBody != nil {
			body, err := req.GetBody()
			if err != nil {
				return nil, err
			}
			req.Body = body
		}
		start := time.Now()
		res, err := t.base.RoundTrip(req)
		last := !canRetry || attempt >= t.cfg.Retries || ctx.Err() != nil
		var wait time.Duration
		switch {
		case err != nil:
			if last || errors.Is(err, ErrBlocked) {
				return nil, err
			}
			wait = t.backoff(attempt)
			t.log.WarnContext(ctx, "request failed, retrying", "method", req.Method, "host", req.URL.Host, "err", err, "attempt", attempt+1, "wait", wait)
		case retryStatus(res.StatusCode) && !last:
			wait = t.backoff(attempt)
			if ra, ok := retryAfter(res); ok {
				if ra > t.cfg.RetryWaitMax {
					return res, nil
				}
				wait = max(ra, wait)
			}
			t.log.WarnContext(ctx, "retrying", "method", req.Method, "host", req.URL.Host, "status", res.StatusCode, "attempt", attempt+1, "wait", wait)
			_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
			_ = res.Body.Close()
		default:
			t.log.DebugContext(ctx, "request", "method", req.Method, "host", req.URL.Host, "path", req.URL.Path, "status", res.StatusCode, "took", time.Since(start))
			return res, nil
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}
