// Package audit keeps an append-only record of security-relevant events:
// logins, credential changes, admin actions. Events recorded during a
// request carry its client IP, user agent and request ID automatically.
package audit

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/core/requestid"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/tenant"
)

// ErrNoAction is returned by Record for an event without an action.
var ErrNoAction = errors.New("audit: event has no action")

// Event is one audit record.
type Event struct {
	ID   string
	Time time.Time
	// Tenant the event belongs to. Filled from the tenant in ctx when
	// empty; stays empty for system events outside any tenant.
	Tenant string
	// Action is a dotted name, for example "login.failed" or "app.created".
	Action string
	// Actor did it (a user ID, "system"). Filled by WithActor when empty.
	Actor string
	// Target is what it was done to (a user, an app).
	Target    string
	IP        string
	UserAgent string
	RequestID string
	// Data holds details. Never put secrets here.
	Data map[string]any
}

// Config is the audit config section.
type Config struct {
	// Retention deletes events older than this (0 keeps them forever).
	Retention time.Duration `koanf:"retention"`
	// PruneInterval is how often old events are deleted.
	PruneInterval time.Duration `koanf:"prune_interval"`
}

// Validate checks the config.
func (c Config) Validate() error {
	if c.Retention < 0 {
		return errors.New("retention must not be negative")
	}
	if c.PruneInterval <= 0 {
		return errors.New("prune_interval must be positive")
	}
	return nil
}

// Option configures New.
type Option func(*Log)

// WithClock replaces time.Now, for tests.
func WithClock(now func() time.Time) Option { return func(l *Log) { l.now = now } }

// WithTable stores events in table instead of tegel_audit.
func WithTable(name string) Option { return func(l *Log) { l.table = name } }

// WithActor fills Event.Actor when it is empty, typically from the
// authenticated principal in ctx.
func WithActor(fn func(ctx context.Context) string) Option { return func(l *Log) { l.actor = fn } }

// Log records and queries audit events.
type Log struct {
	db    *db.DB
	cfg   Config
	log   *slog.Logger
	table string
	now   func() time.Time
	actor func(context.Context) string
}

var (
	identifier  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	placeholder = regexp.MustCompile(`\$\d+`)
)

// New stores events in database (table created at start) and deletes
// events older than audit.retention (default 365 days).
func New(app *core.App, database *db.DB, opts ...Option) *Log {
	l := &Log{db: database, cfg: Config{Retention: 365 * 24 * time.Hour, PruneInterval: time.Hour}, log: app.Logger("audit"), table: "tegel_audit", now: time.Now}
	for _, o := range opts {
		o(l)
	}
	if !identifier.MatchString(l.table) {
		app.AddError(fmt.Errorf("audit: table %q is not a valid identifier", l.table))
		return l
	}
	if err := app.Bind("audit", &l.cfg); err != nil {
		return l
	}
	app.Use(origin)
	stop, done := make(chan struct{}), make(chan struct{})
	app.Hook(core.Hook{
		Name: "audit",
		Start: func(ctx context.Context) error {
			if err := l.start(ctx); err != nil {
				return err
			}
			go l.pruneLoop(context.WithoutCancel(ctx), stop, done)
			return nil
		},
		Stop: func(context.Context) error {
			close(stop)
			<-done
			return nil
		},
	})
	return l
}

func (l *Log) q(query string) string {
	query = strings.ReplaceAll(query, "{table}", l.table)
	if l.db.Dialect() == db.Postgres {
		return query
	}
	return placeholder.ReplaceAllString(query, "?")
}

func (l *Log) start(ctx context.Context) error {
	for _, stmt := range []string{
		`CREATE TABLE IF NOT EXISTS {table} (
	id         TEXT PRIMARY KEY,
	time_ms    BIGINT NOT NULL,
	action     TEXT NOT NULL,
	actor      TEXT NOT NULL,
	target     TEXT NOT NULL,
	ip         TEXT NOT NULL,
	user_agent TEXT NOT NULL,
	request_id TEXT NOT NULL,
	data       TEXT NOT NULL,
	tenant_id  TEXT NOT NULL DEFAULT ''
)`,
		`CREATE INDEX IF NOT EXISTS {table}_time ON {table} (time_ms)`,
		`CREATE INDEX IF NOT EXISTS {table}_actor ON {table} (actor, id)`,
		`CREATE INDEX IF NOT EXISTS {table}_target ON {table} (target, id)`,
	} {
		if _, err := l.db.ExecContext(ctx, l.q(stmt)); err != nil {
			return fmt.Errorf("audit: creating table: %w", err)
		}
	}
	// Tables created before tenant_id existed get the column; their events
	// have no tenant.
	if _, err := l.db.ExecContext(ctx, l.q(`SELECT tenant_id FROM {table} WHERE 1 = 0`)); err != nil {
		if _, err := l.db.ExecContext(ctx, l.q(`ALTER TABLE {table} ADD COLUMN tenant_id TEXT NOT NULL DEFAULT ''`)); err != nil {
			return fmt.Errorf("audit: adding tenant_id: %w", err)
		}
	}
	if _, err := l.db.ExecContext(ctx, l.q(`CREATE INDEX IF NOT EXISTS {table}_tenant ON {table} (tenant_id, id)`)); err != nil {
		return fmt.Errorf("audit: creating table: %w", err)
	}
	return nil
}

type originKey struct{}

type requestOrigin struct{ ip, userAgent string }

// origin remembers the request's client in its context. core's ClientIP
// middleware has already resolved trusted proxies into RemoteAddr.
func origin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			ip = r.RemoteAddr
		}
		ua := r.UserAgent()
		if len(ua) > 512 {
			ua = ua[:512]
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), originKey{}, requestOrigin{ip, ua})))
	})
}

// Record stores e. Time, ID, and the request's IP, user agent and request
// ID are filled in when empty.
func (l *Log) Record(ctx context.Context, e Event) error {
	if e.Action == "" {
		return ErrNoAction
	}
	if e.Time.IsZero() {
		e.Time = l.now()
	}
	e.Time = e.Time.UTC().Truncate(time.Millisecond)
	if e.Tenant == "" {
		e.Tenant, _ = tenant.Lookup(ctx)
	}
	if e.Actor == "" && l.actor != nil {
		e.Actor = l.actor(ctx)
	}
	if o, ok := ctx.Value(originKey{}).(requestOrigin); ok {
		e.IP = cmp(e.IP, o.ip)
		e.UserAgent = cmp(e.UserAgent, o.userAgent)
	}
	e.RequestID = cmp(e.RequestID, requestid.From(ctx))
	// IDs sort by time, so they double as paging cursors.
	e.ID = fmt.Sprintf("evt_%013d%s", e.Time.UnixMilli(), strings.ToLower(rand.Text()[:10]))
	data := []byte("{}")
	if len(e.Data) > 0 {
		var err error
		if data, err = json.Marshal(e.Data); err != nil {
			return fmt.Errorf("audit: data: %w", err)
		}
	}
	_, err := l.db.ExecContext(ctx, l.q(`INSERT INTO {table} (id, time_ms, action, actor, target, ip, user_agent, request_id, data, tenant_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`), e.ID, e.Time.UnixMilli(), e.Action, e.Actor, e.Target, e.IP, e.UserAgent, e.RequestID, string(data), e.Tenant)
	if err != nil {
		l.log.ErrorContext(ctx, "recording audit event", "action", e.Action, "err", err)
		return fmt.Errorf("audit: %w", err)
	}
	return nil
}

func cmp(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// Filter selects events. Zero fields don't filter.
type Filter struct {
	// Tenant limits events to one tenant. Empty means the tenant in ctx,
	// if there is one, so a tenant's admins only ever see their own.
	Tenant string
	// AllTenants lists every tenant's events even inside a tenant (an
	// operator's view).
	AllTenants bool
	// Action matches exactly, or as a prefix when it ends with ".".
	Action string
	Actor  string
	Target string
	// Subject matches events where it is the actor or the target.
	Subject string
	Since   time.Time // inclusive
	Until   time.Time // exclusive
	// Before is a cursor from Page.Next.
	Before string
	// Limit defaults to 50, at most 500.
	Limit int
}

// Page is a page of events, newest first.
type Page struct {
	Events []Event
	// Next is the cursor for the following (older) page; empty at the end.
	Next string
}

// List returns events matching f, newest first.
func (l *Log) List(ctx context.Context, f Filter) (Page, error) {
	var where []string
	var args []any
	add := func(cond string, vals ...any) {
		for range vals {
			cond = strings.Replace(cond, "?", fmt.Sprintf("$%d", len(args)+1), 1)
			args = append(args, vals[0])
			vals = vals[1:]
		}
		where = append(where, cond)
	}
	if f.Tenant == "" && !f.AllTenants {
		f.Tenant, _ = tenant.Lookup(ctx)
	}
	if f.Tenant != "" {
		add("tenant_id = ?", f.Tenant)
	}
	if f.Action != "" {
		if strings.HasSuffix(f.Action, ".") {
			add("action >= ? AND action < ?", f.Action, f.Action[:len(f.Action)-1]+"/") // '/' sorts right after '.'
		} else {
			add("action = ?", f.Action)
		}
	}
	if f.Actor != "" {
		add("actor = ?", f.Actor)
	}
	if f.Target != "" {
		add("target = ?", f.Target)
	}
	if f.Subject != "" {
		add("(actor = ? OR target = ?)", f.Subject, f.Subject)
	}
	if !f.Since.IsZero() {
		add("time_ms >= ?", f.Since.UnixMilli())
	}
	if !f.Until.IsZero() {
		add("time_ms < ?", f.Until.UnixMilli())
	}
	if f.Before != "" {
		add("id < ?", f.Before)
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, 500)
	query := `SELECT id, time_ms, action, actor, target, ip, user_agent, request_id, data, tenant_id FROM {table}`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += fmt.Sprintf(" ORDER BY id DESC LIMIT %d", limit+1)
	rows, err := l.db.QueryContext(ctx, l.q(query), args...)
	if err != nil {
		return Page{}, err
	}
	defer rows.Close()
	var p Page
	for rows.Next() {
		e, err := scan(rows)
		if err != nil {
			return Page{}, err
		}
		p.Events = append(p.Events, e)
	}
	if err := rows.Err(); err != nil {
		return Page{}, err
	}
	if len(p.Events) > limit {
		p.Events = p.Events[:limit]
		p.Next = p.Events[limit-1].ID
	}
	return p, nil
}

func scan(rows *sql.Rows) (Event, error) {
	var e Event
	var ms int64
	var data string
	if err := rows.Scan(&e.ID, &ms, &e.Action, &e.Actor, &e.Target, &e.IP, &e.UserAgent, &e.RequestID, &data, &e.Tenant); err != nil {
		return e, err
	}
	e.Time = time.UnixMilli(ms).UTC()
	if data != "{}" {
		if err := json.Unmarshal([]byte(data), &e.Data); err != nil {
			return e, err
		}
	}
	return e, nil
}

// Prune deletes events older than the retention, returning how many.
func (l *Log) Prune(ctx context.Context) (int64, error) {
	if l.cfg.Retention == 0 {
		return 0, nil
	}
	res, err := l.db.ExecContext(ctx, l.q(`DELETE FROM {table} WHERE time_ms < $1`), l.now().Add(-l.cfg.Retention).UnixMilli())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (l *Log) pruneLoop(ctx context.Context, stop, done chan struct{}) {
	defer close(done)
	t := time.NewTicker(l.cfg.PruneInterval)
	defer t.Stop()
	for {
		if n, err := l.Prune(ctx); err != nil {
			l.log.ErrorContext(ctx, "pruning audit events", "err", err)
		} else if n > 0 {
			l.log.InfoContext(ctx, "pruned audit events", "count", n)
		}
		select {
		case <-stop:
			return
		case <-t.C:
		}
	}
}
