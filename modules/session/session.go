// Package session provides server-side sessions with an opaque, HttpOnly
// cookie, plus CSRF protection for cookie-authenticated requests.
package session

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/core/problem"
)

// Config is the session config section.
type Config struct {
	Cookie          CookieConfig  `config:"cookie"`
	IdleTimeout     time.Duration `config:"idle_timeout"`
	MaxLifetime     time.Duration `config:"max_lifetime"`
	CleanupInterval time.Duration `config:"cleanup_interval"`
	CSRF            CSRFConfig    `config:"csrf"`
}

// CookieConfig controls the session cookie.
type CookieConfig struct {
	Name       string `config:"name"`
	Secure     bool   `config:"secure"`
	SameSite   string `config:"same_site"`
	Persistent bool   `config:"persistent"`
}

// CSRFConfig controls cross-origin request protection.
type CSRFConfig struct {
	Enabled        bool     `config:"enabled"`
	TrustedOrigins []string `config:"trusted_origins"`
	// Bypass lists ServeMux patterns (e.g. "POST /oauth/token") that skip
	// the check: endpoints called cross-origin by design that don't rely
	// on the session cookie.
	Bypass []string `config:"bypass"`
}

// DefaultConfig is the zero-config setup.
func DefaultConfig() Config {
	return Config{
		Cookie:          CookieConfig{Name: "__Host-session", Secure: true, SameSite: "lax", Persistent: true},
		IdleTimeout:     7 * 24 * time.Hour,
		MaxLifetime:     30 * 24 * time.Hour,
		CleanupInterval: 10 * time.Minute,
		CSRF:            CSRFConfig{Enabled: true},
	}
}

func sameSiteMode(s string) (http.SameSite, bool) {
	switch s {
	case "lax":
		return http.SameSiteLaxMode, true
	case "strict":
		return http.SameSiteStrictMode, true
	case "none":
		return http.SameSiteNoneMode, true
	}
	return 0, false
}

// Validate checks the config.
func (c Config) Validate() error {
	var errs []error
	if c.Cookie.Name == "" {
		errs = append(errs, errors.New("cookie.name must not be empty"))
	}
	if strings.HasPrefix(c.Cookie.Name, "__Host-") && !c.Cookie.Secure {
		errs = append(errs, fmt.Errorf("cookie.name %q: the __Host- prefix requires cookie.secure; pick another name for plain HTTP", c.Cookie.Name))
	}
	if _, ok := sameSiteMode(c.Cookie.SameSite); !ok {
		errs = append(errs, fmt.Errorf("cookie.same_site %q must be lax, strict or none", c.Cookie.SameSite))
	}
	if c.Cookie.SameSite == "none" && !c.Cookie.Secure {
		errs = append(errs, errors.New("cookie.same_site none requires cookie.secure"))
	}
	if c.IdleTimeout <= 0 {
		errs = append(errs, errors.New("idle_timeout must be positive"))
	}
	if c.MaxLifetime < c.IdleTimeout {
		errs = append(errs, errors.New("max_lifetime must be at least idle_timeout"))
	}
	if c.CleanupInterval <= 0 {
		errs = append(errs, errors.New("cleanup_interval must be positive"))
	}
	cop := http.NewCrossOriginProtection()
	for _, o := range c.CSRF.TrustedOrigins {
		if err := cop.AddTrustedOrigin(o); err != nil {
			errs = append(errs, fmt.Errorf("csrf.trusted_origins: %w", err))
		}
	}
	for _, p := range c.CSRF.Bypass {
		if err := validPattern(p); err != nil {
			errs = append(errs, fmt.Errorf("csrf.bypass %q: %w", p, err))
		}
	}
	return errors.Join(errs...)
}

// validPattern reports whether p is a ServeMux pattern, which
// AddInsecureBypassPattern would otherwise panic on.
func validPattern(p string) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("not a ServeMux pattern: %v", r)
		}
	}()
	http.NewServeMux().Handle(p, http.NotFoundHandler())
	return nil
}

// WithCSRFBypass exempts ServeMux patterns (e.g. "POST /oauth/token") from
// the cross-origin check, adding to csrf.bypass.
func WithCSRFBypass(patterns ...string) Option {
	return func(m *Manager) { m.cfg.CSRF.Bypass = append(m.cfg.CSRF.Bypass, patterns...) }
}

// Option changes the defaults in code; config still overrides them.
type Option func(*Manager)

// WithStore sets where sessions are kept (default: NewMemoryStore()).
func WithStore(s Store) Option { return func(m *Manager) { m.store = s } }

// WithClock replaces time.Now, for tests.
func WithClock(now func() time.Time) Option { return func(m *Manager) { m.now = now } }

// WithIdleTimeout sets how long an unused session lives.
func WithIdleTimeout(d time.Duration) Option { return func(m *Manager) { m.cfg.IdleTimeout = d } }

// WithMaxLifetime caps a session's total lifetime, however active it is.
func WithMaxLifetime(d time.Duration) Option { return func(m *Manager) { m.cfg.MaxLifetime = d } }

// WithCookieName sets the cookie name.
func WithCookieName(name string) Option { return func(m *Manager) { m.cfg.Cookie.Name = name } }

// Manager loads and saves sessions around every request.
type Manager struct {
	cfg   Config
	store Store
	now   func() time.Time
	log   *slog.Logger
}

// touchAfter is how stale the stored expiry may get before a read-only
// request slides it forward, so reads don't write on every request.
const touchAfter = time.Minute

// New installs session handling on app: CSRF protection and the session
// middleware for every route. Construct it after the database its store
// uses.
func New(app *core.App, opts ...Option) *Manager {
	m := &Manager{cfg: DefaultConfig(), store: NewMemoryStore(), now: time.Now, log: app.Logger("session")}
	for _, o := range opts {
		o(m)
	}
	if err := app.Bind("session", &m.cfg); err != nil {
		return m
	}

	if m.cfg.CSRF.Enabled {
		cop := http.NewCrossOriginProtection()
		for _, o := range m.cfg.CSRF.TrustedOrigins {
			_ = cop.AddTrustedOrigin(o) // validated by Config.Validate
		}
		for _, p := range m.cfg.CSRF.Bypass {
			if validPattern(p) == nil { // invalid ones are reported by Config.Validate
				cop.AddInsecureBypassPattern(p)
			}
		}
		cop.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			problem.Write(w, r, problem.New(http.StatusForbidden, "cross-origin request blocked"))
		}))
		app.Use(cop.Handler)
	}
	app.Use(m.Middleware)

	var stop context.CancelFunc
	var done chan struct{}
	app.Hook(core.Hook{
		Name: "session",
		Start: func(ctx context.Context) error {
			if s, ok := m.store.(interface{ init(context.Context) error }); ok {
				if err := s.init(ctx); err != nil {
					return fmt.Errorf("session store: %w", err)
				}
			}
			var loopCtx context.Context
			loopCtx, stop = context.WithCancel(context.WithoutCancel(ctx)) //nolint:gosec // stop is called by the Stop hook

			done = make(chan struct{})
			go m.cleanup(loopCtx, done)
			return nil
		},
		Stop: func(context.Context) error {
			if stop != nil {
				stop()
				<-done
			}
			return nil
		},
	})
	return m
}

// CookieName is the configured session cookie name.
func (m *Manager) CookieName() string { return m.cfg.Cookie.Name }

// SameSite is the session cookie's SameSite mode.
func (m *Manager) SameSite() http.SameSite {
	mode, _ := sameSiteMode(m.cfg.Cookie.SameSite)
	return mode
}

// ErrNoOwnerIndex means the store can't find sessions by owner.
var ErrNoOwnerIndex = errors.New("session: store does not implement OwnerStore")

// DestroyOwner ends every session of owner ("log out everywhere"), except
// keep when it isn't nil (typically session.From(ctx), for "log out my
// other devices"). It returns how many sessions it ended.
func (m *Manager) DestroyOwner(ctx context.Context, owner string, keep *Session) (int, error) {
	os, ok := m.store.(OwnerStore)
	if !ok {
		return 0, ErrNoOwnerIndex
	}
	except := ""
	if keep != nil {
		except = keep.key()
	}
	return os.DeleteOwner(ctx, owner, except)
}

func (m *Manager) cleanup(ctx context.Context, done chan struct{}) {
	defer close(done)
	t := time.NewTicker(m.cfg.CleanupInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			n, err := m.store.DeleteExpired(ctx, m.now())
			if err != nil {
				m.log.ErrorContext(ctx, "deleting expired sessions", "err", err)
			} else if n > 0 {
				m.log.DebugContext(ctx, "deleted expired sessions", "count", n)
			}
		}
	}
}

type ctxKey struct{}

// Middleware makes the session available through From. New installs it for
// every route.
func (m *Manager) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := &Session{m: m, ctx: r.Context()}
		if c, err := r.Cookie(m.cfg.Cookie.Name); err == nil {
			s.token = c.Value
		}
		cw := &commitWriter{ResponseWriter: w, s: s, r: r}
		next.ServeHTTP(cw, r.WithContext(context.WithValue(r.Context(), ctxKey{}, s)))
		cw.commit(r.Context())
	})
}

// From returns the request's session. Outside the middleware it returns a
// detached session that is never saved.
func From(ctx context.Context) *Session {
	if s, ok := ctx.Value(ctxKey{}).(*Session); ok {
		return s
	}
	return &Session{loaded: true, values: map[string]json.RawMessage{}}
}

// Detached reports whether s came from outside the middleware, so it is
// never saved.
func (s *Session) Detached() bool { return s.m == nil }

// Session is one client's server-side state. It is loaded on first use, and
// saved just before the response headers are written, so make changes
// before writing the response.
type Session struct {
	m   *Manager
	ctx context.Context

	mu        sync.Mutex
	token     string
	loaded    bool
	exists    bool
	values    map[string]json.RawMessage
	created   time.Time
	expires   time.Time
	owner     string
	modified  bool
	renew     bool
	destroyed bool
	committed bool
	within    time.Duration // caps this request's expiry; 0 means none
}

func hash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (s *Session) load() {
	if s.loaded {
		return
	}
	s.loaded = true
	s.values = map[string]json.RawMessage{}
	if s.token == "" {
		return
	}
	rec, ok, err := s.m.store.Load(s.ctx, hash(s.token))
	if err != nil {
		s.m.log.ErrorContext(s.ctx, "loading session", "err", err)
		return
	}
	if ok {
		s.use(s.m, rec)
	}
}

// use fills s from rec, unless it has expired.
func (s *Session) use(m *Manager, rec Record) {
	if !rec.Expires.After(m.now()) {
		return
	}
	if err := json.Unmarshal(rec.Data, &s.values); err != nil {
		m.log.ErrorContext(s.ctx, "decoding session", "err", err)
		s.values = map[string]json.RawMessage{}
		return
	}
	s.exists, s.created, s.expires, s.owner = true, rec.Created, rec.Expires, rec.Owner
}

// Stored reads the session from its store again, as it is now: empty if it
// was destroyed or has expired since the request began. For requests that
// stay open, such as event streams. The result is detached, and reading it
// doesn't extend the session.
func (s *Session) Stored(ctx context.Context) (*Session, error) {
	now := &Session{ctx: ctx, loaded: true, values: map[string]json.RawMessage{}}
	s.mu.Lock()
	m, token := s.m, s.token
	s.mu.Unlock()
	if m == nil || token == "" {
		return now, nil
	}
	rec, ok, err := m.store.Load(ctx, hash(token))
	if err != nil {
		return nil, fmt.Errorf("session: %w", err)
	}
	if ok {
		now.use(m, rec)
	}
	return now, nil
}

func (s *Session) changed() {
	s.modified = true
	if s.committed && s.m != nil {
		s.m.log.WarnContext(s.ctx, "session changed after the response was written; the change is lost")
	}
}

// Get returns the value stored under key, decoded into T.
func Get[T any](s *Session, key string) (T, bool) {
	var v T
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	raw, ok := s.values[key]
	if !ok || json.Unmarshal(raw, &v) != nil {
		return v, false
	}
	return v, true
}

// Set stores v (JSON-encoded) under key.
func (s *Session) Set(key string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("session value %q: %w", key, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	s.values[key] = raw
	s.changed()
	return nil
}

// Delete removes key.
func (s *Session) Delete(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	if _, ok := s.values[key]; ok {
		delete(s.values, key)
		s.changed()
	}
}

// Renew gives the session a new token and keeps its values. Call it when
// privileges change, such as on login, to prevent session fixation.
func (s *Session) Renew() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	s.renew = true
	s.changed()
}

// ExpireWithin makes the session expire within d when this request saves
// it, instead of after the idle timeout. Use it for short-lived anonymous
// state, such as a login in progress, so abandoned attempts don't occupy
// the store for days. Any later request that uses the session (a login,
// say) gives it the usual expiry again.
func (s *Session) ExpireWithin(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.within = d
}

// Destroy deletes the session and expires the cookie, e.g. on logout.
func (s *Session) Destroy() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	s.destroyed = true
	s.values = map[string]json.RawMessage{}
	s.changed()
}

// SetOwner records who the session belongs to (auth.Login sets the
// principal's subject), so DestroyOwner can end all of their sessions.
func (s *Session) SetOwner(owner string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	if s.owner != owner {
		s.owner = owner
		s.changed()
	}
}

// Owner returns the session's owner, "" if anonymous.
func (s *Session) Owner() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	return s.owner
}

// key is the store key of the session's current token, "" if it has none.
func (s *Session) key() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.token == "" {
		return ""
	}
	return hash(s.token)
}

// IsNew reports whether the client had no valid session.
func (s *Session) IsNew() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	return !s.exists
}

func newToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// commit saves the session if needed and sets the cookie on w.
func (s *Session) commit(ctx context.Context, w http.ResponseWriter) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.committed || s.m == nil || !s.loaded {
		s.committed = true
		return nil
	}
	s.committed = true
	m, now := s.m, s.m.now()

	if s.destroyed {
		if s.exists {
			if err := m.store.Delete(ctx, hash(s.token)); err != nil {
				return err
			}
		}
		if s.token != "" {
			http.SetCookie(w, m.cookie("", -1))
		}
		return nil
	}
	if !s.exists && !s.modified {
		return nil
	}
	stale := s.exists && now.Sub(s.expires.Add(-m.cfg.IdleTimeout)) >= touchAfter
	if !s.modified && !stale {
		return nil
	}
	if !s.exists || s.renew {
		if s.exists {
			if err := m.store.Delete(ctx, hash(s.token)); err != nil {
				return err
			}
		}
		s.token, s.created = newToken(), now
	}
	s.expires = now.Add(m.cfg.IdleTimeout)
	if limit := s.created.Add(m.cfg.MaxLifetime); limit.Before(s.expires) {
		s.expires = limit
	}
	if limit := now.Add(s.within); s.within > 0 && limit.Before(s.expires) {
		s.expires = limit
	}
	data, err := json.Marshal(s.values)
	if err != nil {
		return err
	}
	rec := Record{Data: data, Created: s.created, Expires: s.expires, Owner: s.owner}
	if s.exists && !s.renew {
		// Only rewrite a session that still exists: one deleted since this
		// request loaded it (a logout elsewhere) stays deleted. The cookie
		// is left alone: a parallel login may have renewed the session, and
		// the browser now holds that token. A dead token is anonymous anyway.
		found, err := m.store.Update(ctx, hash(s.token), rec)
		if err != nil {
			return err
		}
		if !found {
			return nil
		}
	} else if err := m.store.Save(ctx, hash(s.token), rec); err != nil {
		return err
	}
	maxAge := 0
	if m.cfg.Cookie.Persistent {
		maxAge = max(int(s.expires.Sub(now).Seconds()), 1)
	}
	http.SetCookie(w, m.cookie(s.token, maxAge))
	return nil
}

func (m *Manager) cookie(value string, maxAge int) *http.Cookie {
	mode, _ := sameSiteMode(m.cfg.Cookie.SameSite)
	//nolint:gosec // Secure is configurable for plain-HTTP development; Validate enforces it for __Host- names.
	return &http.Cookie{
		Name:     m.cfg.Cookie.Name,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   m.cfg.Cookie.Secure,
		SameSite: mode,
	}
}

// commitWriter saves the session right before the headers go out.
type commitWriter struct {
	http.ResponseWriter
	s      *Session
	r      *http.Request
	done   bool
	failed bool
}

func (c *commitWriter) commit(ctx context.Context) bool {
	if c.done {
		return !c.failed
	}
	c.done = true
	if err := c.s.commit(ctx, c.ResponseWriter); err != nil {
		c.s.m.log.ErrorContext(ctx, "saving session", "err", err)
		c.failed = true
		problem.Write(c.ResponseWriter, c.r, problem.New(http.StatusInternalServerError, ""))
		return false
	}
	return true
}

func (c *commitWriter) WriteHeader(code int) {
	if c.commit(c.r.Context()) {
		c.ResponseWriter.WriteHeader(code)
	}
}

func (c *commitWriter) Write(b []byte) (int, error) {
	if !c.commit(c.r.Context()) {
		return len(b), nil
	}
	return c.ResponseWriter.Write(b)
}

func (c *commitWriter) Flush() {
	if c.commit(c.r.Context()) {
		_ = http.NewResponseController(c.ResponseWriter).Flush()
	}
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (c *commitWriter) Unwrap() http.ResponseWriter { return c.ResponseWriter }
