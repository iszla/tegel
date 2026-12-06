// Package ratelimit limits how often a key (client IP, username, API token)
// may do something: login attempts, expensive endpoints, outbound calls.
package ratelimit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"strconv"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/core/problem"
)

// Rate allows Limit events per Period, refilled evenly, with bursts of up
// to Limit.
type Rate struct {
	Limit  int           `config:"limit"`
	Period time.Duration `config:"period"`
}

// Config is the ratelimit_<name> config section.
type Config struct {
	Rate
	Enabled bool `config:"enabled"`
	// MaxKeys bounds memory: beyond it, new keys share one bucket.
	MaxKeys int `config:"max_keys"`
}

// Validate checks the config.
func (c Config) Validate() error {
	if c.Limit < 1 || c.Period <= 0 {
		return errors.New("limit must be at least 1 and period positive")
	}
	if c.MaxKeys < 1 {
		return errors.New("max_keys must be at least 1")
	}
	return nil
}

// Option configures a Limiter.
type Option func(*Limiter)

// Store keeps buckets shared by all replicas (e.g. redis.NewRateStore).
type Store interface {
	// Take takes one event from key's bucket (Limit per Period, bursts up
	// to Limit) at now, or reports how long until one is available.
	Take(ctx context.Context, key string, r Rate, now time.Time) (ok bool, retry time.Duration, err error)
	Reset(ctx context.Context, key string) error
}

// WithStore shares buckets between replicas. When the store fails,
// requests are allowed (fail open) and the error is logged.
func WithStore(s Store) Option { return func(l *Limiter) { l.store = s } }

// WithClock sets the time source (tests).
func WithClock(now func() time.Time) Option { return func(l *Limiter) { l.now = now } }

type entry struct {
	lim  *rate.Limiter
	seen time.Time
}

// Limiter is an in-memory token bucket per key. Each replica counts on its
// own.
type Limiter struct {
	name  string
	cfg   Config
	now   func() time.Time
	store Store
	log   *slog.Logger

	mu       sync.Mutex
	keys     map[string]*entry
	overflow *entry
	swept    time.Time // when a full table last forgot idle keys
}

// maxKeyLen bounds the keys a limiter keeps: longer ones are replaced by
// their SHA-256.
const maxKeyLen = 128

func boundKey(key string) string {
	if len(key) <= maxKeyLen {
		return key
	}
	sum := sha256.Sum256([]byte(key))
	return "sha256:" + hex.EncodeToString(sum[:])
}

var validName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// New creates a limiter whose settings live in section ratelimit_<name>,
// with def as the default rate.
func New(app *core.App, name string, def Rate, opts ...Option) *Limiter {
	l := &Limiter{name: name, cfg: Config{Rate: def, Enabled: true, MaxKeys: 100_000}, now: time.Now, keys: map[string]*entry{}, log: app.Logger("ratelimit").With("limiter", name)}
	for _, o := range opts {
		o(l)
	}
	if !validName.MatchString(name) {
		app.AddError(fmt.Errorf("ratelimit: name %q must be lowercase letters, digits and _", name))
		return l
	}
	if err := app.Bind("ratelimit_"+name, &l.cfg); err != nil {
		return l
	}
	if l.store != nil {
		return l
	}
	// Each Start gets its own channel: an App may be started again after
	// Stop. core runs a hook's Start and Stop one after the other.
	var stop chan struct{}
	app.Hook(core.Hook{
		Name: "ratelimit_" + name,
		Start: func(context.Context) error {
			stop = make(chan struct{})
			go l.sweeper(stop)
			return nil
		},
		Stop: func(context.Context) error { close(stop); return nil },
	})
	return l
}

func (l *Limiter) sweeper(stop <-chan struct{}) {
	t := time.NewTicker(max(l.cfg.Period, time.Minute))
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			l.Sweep()
		}
	}
}

func (l *Limiter) limit() rate.Limit {
	return rate.Every(l.cfg.Period / time.Duration(l.cfg.Limit))
}

// Allow takes one event for key. When denied it returns how long until the
// next event would be allowed.
func (l *Limiter) Allow(ctx context.Context, key string) (bool, time.Duration) {
	if !l.cfg.Enabled {
		return true, 0
	}
	key = boundKey(key)
	now := l.now()
	if l.store != nil {
		ok, retry, err := l.store.Take(ctx, "ratelimit:"+l.name+":"+key, l.cfg.Rate, now)
		if err != nil {
			l.log.WarnContext(ctx, "rate limit store failed; allowing", "err", err)
			return true, 0
		}
		return ok, retry
	}
	l.mu.Lock()
	e, ok := l.keys[key]
	if !ok {
		e = &entry{lim: rate.NewLimiter(l.limit(), l.cfg.Limit)}
		if len(l.keys) >= l.cfg.MaxKeys && now.Sub(l.swept) >= time.Second {
			// Full: forget idle keys (their buckets are full again) before
			// sharing the overflow bucket. At most once a second, so a
			// flood can't make every request scan the table.
			l.sweepLocked(now)
			l.swept = now
		}
		if len(l.keys) >= l.cfg.MaxKeys {
			if l.overflow == nil {
				l.overflow = e
			}
			e = l.overflow
		} else {
			l.keys[key] = e
		}
	}
	e.seen = now
	l.mu.Unlock()

	r := e.lim.ReserveN(now, 1)
	if d := r.DelayFrom(now); d > 0 {
		r.CancelAt(now)
		return false, d
	}
	return true, 0
}

// Reset forgets key, e.g. after a successful login.
func (l *Limiter) Reset(ctx context.Context, key string) {
	key = boundKey(key)
	if l.store != nil {
		if err := l.store.Reset(ctx, "ratelimit:"+l.name+":"+key); err != nil {
			l.log.WarnContext(ctx, "rate limit store reset", "err", err)
		}
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.keys, key)
}

// Len is the number of tracked keys.
func (l *Limiter) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.keys)
}

// Sweep forgets keys idle for a full period: their buckets are full again.
// It runs periodically while the app runs.
func (l *Limiter) Sweep() {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sweepLocked(now)
}

func (l *Limiter) sweepLocked(now time.Time) {
	for k, e := range l.keys {
		if now.Sub(e.seen) >= l.cfg.Period {
			delete(l.keys, k)
		}
	}
	// The shared bucket follows the same rule: dropping it while in use
	// would hand every key outside the table a fresh burst.
	if l.overflow != nil && now.Sub(l.overflow.seen) >= l.cfg.Period {
		l.overflow = nil
	}
}

// KeyFunc derives the limiter key from a request. An empty key skips
// limiting.
type KeyFunc func(r *http.Request) string

// ByIP keys by client IP. Behind a proxy, set server.trusted_proxies so
// r.RemoteAddr is the client's.
//
// IPv6 clients are keyed by their /64: one subscriber usually gets a whole
// /64, and could otherwise use a new address for every request.
func ByIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	ip = ip.Unmap()
	if ip.Is4() {
		return ip.String()
	}
	return netip.PrefixFrom(ip, 64).Masked().String()
}

// Middleware answers 429 (problem+json, Retry-After) when the request's key
// is over the limit.
func (l *Limiter) Middleware(key KeyFunc) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			k := key(r)
			if k == "" {
				next.ServeHTTP(w, r)
				return
			}
			if ok, retry := l.Allow(r.Context(), k); !ok {
				TooMany(w, r, retry)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// TooMany writes a 429 problem with Retry-After.
func TooMany(w http.ResponseWriter, r *http.Request, retry time.Duration) {
	w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
	problem.Write(w, r, problem.New(http.StatusTooManyRequests, "too many requests, retry in "+retry.Round(time.Second).String()))
}
