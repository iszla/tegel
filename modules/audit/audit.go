// Package audit keeps an append-only record of security-relevant events:
// logins, credential changes, admin actions. Events recorded during a
// request carry its client IP, user agent and request ID automatically.
package audit

import (
	"context"
	"crypto/rand"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync/atomic"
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
	Retention time.Duration `config:"retention"`
	// PruneInterval is how often old events are deleted.
	PruneInterval time.Duration `config:"prune_interval"`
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

// WithActor fills Event.Actor when it is empty, typically from the
// authenticated principal in ctx.
func WithActor(fn func(ctx context.Context) string) Option { return func(l *Log) { l.actor = fn } }

// Log records and queries audit events.
type Log struct {
	db    *db.DB
	cfg   Config
	log   *slog.Logger
	now   func() time.Time
	actor func(context.Context) string
	// seq counts events, to keep those of one millisecond in order.
	seq atomic.Uint32
}

var placeholder = regexp.MustCompile(`\$\d+`)

// Migrations are the module's SQL (table tegel_audit). The service applies
// them through its migrations/ folder; see modules/migrate.
//
//go:embed migrations/*.sql
var Migrations embed.FS

// New stores events in database (table tegel_audit, from Migrations; checked
// at start) and deletes
// events older than audit.retention (default 365 days).
func New(app *core.App, database *db.DB, opts ...Option) *Log {
	l := &Log{db: database, cfg: Config{Retention: 365 * 24 * time.Hour, PruneInterval: time.Hour}, log: app.Logger("audit"), now: time.Now}
	for _, o := range opts {
		o(l)
	}
	if err := app.Bind("audit", &l.cfg); err != nil {
		return l
	}
	app.Use(origin)
	// Each Start gets its own channels: an App may be started again after
	// Stop. core runs a hook's Start and Stop one after the other.
	var stop, done chan struct{}
	app.Hook(core.Hook{
		Name: "audit",
		Start: func(ctx context.Context) error {
			if err := l.start(ctx); err != nil {
				return err
			}
			stop, done = make(chan struct{}), make(chan struct{})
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
	if l.db.Dialect() == db.Postgres {
		return query
	}
	return placeholder.ReplaceAllString(query, "?")
}

func (l *Log) start(ctx context.Context) error {
	return l.db.CheckTables(ctx, "audit", map[string][]string{
		"tegel_audit": {"id", "time_ms", "action", "actor", "target", "ip", "user_agent", "request_id", "data", "tenant_id"},
	})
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
		ua := text(r.UserAgent())
		if len(ua) > 512 {
			ua = strings.ToValidUTF8(ua[:512], "")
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
	for _, s := range []*string{&e.Action, &e.Actor, &e.Target, &e.IP, &e.UserAgent, &e.RequestID, &e.Tenant} {
		*s = text(*s)
	}
	// IDs sort by time and then by the order they were recorded in, so they
	// double as paging cursors. The random part keeps those of several
	// instances of a service apart.
	e.ID = fmt.Sprintf("evt_%013d%08x%s", e.Time.UnixMilli(), l.seq.Add(1), strings.ToLower(rand.Text()[:10]))
	data := []byte("{}")
	if len(e.Data) > 0 {
		var err error
		if data, err = json.Marshal(e.Data); err != nil {
			return fmt.Errorf("audit: data: %w", err)
		}
	}
	_, err := l.db.ExecContext(ctx, l.q(`INSERT INTO tegel_audit (id, time_ms, action, actor, target, ip, user_agent, request_id, data, tenant_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`), e.ID, e.Time.UnixMilli(), e.Action, e.Actor, e.Target, e.IP, e.UserAgent, e.RequestID, string(data), e.Tenant)
	if err != nil {
		l.log.ErrorContext(ctx, "recording audit event", "action", e.Action, "err", err)
		return fmt.Errorf("audit: %w", err)
	}
	return nil
}

// RecordChange is Record for modules that report changes, such as authz,
// without having to import this one.
func (l *Log) RecordChange(ctx context.Context, action, actor, target string, data map[string]any) error {
	return l.Record(ctx, Event{Action: action, Actor: actor, Target: target, Data: data})
}

// text makes s storable in a text column: Postgres rejects invalid UTF-8
// and NUL bytes, which would drop the whole event.
func text(s string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(s, "�"), "\x00", "�")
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
	query := `SELECT id, time_ms, action, actor, target, ip, user_agent, request_id, data, tenant_id FROM tegel_audit`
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
	res, err := l.db.ExecContext(ctx, l.q(`DELETE FROM tegel_audit WHERE time_ms < $1`), l.now().Add(-l.cfg.Retention).UnixMilli())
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
