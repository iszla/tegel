// Package live pushes notifications to browsers over server-sent events.
// Publishers write events inside their own transaction; every instance
// polls the events table and fans them out to the streams subscribed to
// each topic, checking every event's scope against the stream's user.
// Events say what changed ({type, id, version}); clients refetch the data
// through their API. See ADR-0015.
package live

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/tenant"
)

// Config is the "live" section.
type Config struct {
	// Path serves the streams.
	Path string `config:"path"`
	// Poll is how often each instance reads new events.
	Poll time.Duration `config:"poll"`
	// Window is how long events stay for replay.
	Window time.Duration `config:"window"`
	// MaxStream is a stream's lifetime; the client then reconnects and is
	// authenticated again.
	MaxStream time.Duration `config:"max_stream"`
	// Heartbeat is the interval of keep-alive comments.
	Heartbeat time.Duration `config:"heartbeat"`
	// WriteTimeout ends a stream whose client stops reading: a write that
	// can't finish in time.
	WriteTimeout time.Duration `config:"write_timeout"`
	// Recheck is how often a stream checks that its user is still signed
	// in and hasn't been disabled.
	Recheck time.Duration `config:"recheck"`
	// ScopeTTL is how long a stream trusts its user's scopes without an
	// Invalidate.
	ScopeTTL time.Duration `config:"scope_ttl"`
	// MaxStreamsPerUser limits open streams per user and instance.
	MaxStreamsPerUser int `config:"max_streams_per_user"`
}

// Validate checks the configuration.
func (c Config) Validate() error {
	var errs []error
	if !strings.HasPrefix(c.Path, "/") {
		errs = append(errs, fmt.Errorf("live.path %q must start with /", c.Path))
	}
	for name, d := range map[string]time.Duration{"poll": c.Poll, "window": c.Window, "max_stream": c.MaxStream, "heartbeat": c.Heartbeat, "write_timeout": c.WriteTimeout, "recheck": c.Recheck, "scope_ttl": c.ScopeTTL} {
		if d <= 0 {
			errs = append(errs, fmt.Errorf("live.%s must be positive", name))
		}
	}
	if c.MaxStreamsPerUser < 1 {
		errs = append(errs, errors.New("live.max_streams_per_user must be at least 1"))
	}
	return errors.Join(errs...)
}

// Event is a notification: what changed, never its data.
type Event struct {
	Type    string `json:"type"`
	ID      string `json:"id"`
	Version int64  `json:"version,omitempty"`
}

// TopicFunc decides whether the user in ctx may subscribe to topic.
type TopicFunc func(ctx context.Context, topic string) (bool, error)

// Family is a set of topics a consumer publishes on. Prefix "tasks"
// matches that topic only; a prefix ending in ":" ("task:") matches every
// topic starting with it.
type Family struct {
	Prefix string
	// Check decides who may subscribe; nil allows every signed-in member.
	Check TopicFunc
	// ViewPermission checks the scopes of the family's events: an event
	// scoped to anything but "" or "user:<id>" reaches a stream only if its
	// user has this permission on the scope. Empty: only those two.
	ViewPermission string
	// Guests lets guests (ADR-0029) subscribe, through Check, which is then
	// required and must accept only a guest's own resource. A guest gets
	// only the events scoped "" or to its own "user:<id>".
	Guests bool
	// AllowEphemeral lets PublishEphemeral send events on the family's
	// topics that aren't stored. Nobody knows if a page missed one, so a
	// page that connects again is told to fetch these topics' data again.
	AllowEphemeral bool
}

func (f Family) matches(topic string) bool {
	if strings.HasSuffix(f.Prefix, ":") {
		return len(topic) > len(f.Prefix) && strings.HasPrefix(topic, f.Prefix)
	}
	return topic == f.Prefix
}

// Option configures New.
type Option func(*Live)

const (
	maxTopics  = 50
	bufferSize = 256
	pruneEvery = time.Minute
)

var placeholder = regexp.MustCompile(`\$\d+`)

// Live publishes events and serves streams.
type Live struct {
	app    *core.App
	db     *db.DB
	access Access
	cfg    Config
	log    *slog.Logger
	now    func() time.Time

	famMu    sync.RWMutex
	families []Family

	mu      sync.Mutex
	hubs    map[string]*hub // by tenant
	perUser map[string]int  // tenant + "\x00" + user -> open streams
	stop    chan struct{}
	stopped chan struct{}
}

type hub struct {
	cursor  int64
	streams map[*stream]struct{}
}

// Migrations are the module's SQL (tables tegel_live_seq and
// tegel_live_events). The service applies them through its migrations/
// folder; see modules/migrate.
//
//go:embed migrations/*.sql
var Migrations embed.FS

// Browser has browser/live.js, which listens for a whole page on one stream,
// and its types. It needs browser/sse.js of modules/sse beside it.
//
//go:embed browser/live.js browser/live.d.ts
var Browser embed.FS

// New serves streams at the configured path to those access lets in: Grants
// or SignedIn. Its tables come from
// Migrations and are checked at start.
func New(app *core.App, database *db.DB, access Access, opts ...Option) *Live {
	l := &Live{
		app: app, db: database, access: access, log: app.Logger("live"), now: time.Now,
		cfg: Config{
			Path: "/live", Poll: 250 * time.Millisecond, Window: 5 * time.Minute, MaxStream: 15 * time.Minute,
			Heartbeat: 25 * time.Second, WriteTimeout: 10 * time.Second, Recheck: 30 * time.Second, ScopeTTL: time.Minute, MaxStreamsPerUser: 10,
		},
		hubs: map[string]*hub{}, perUser: map[string]int{},
	}
	l.families = []Family{{Prefix: "user:", Check: ownUserTopic, Guests: true}}
	for _, o := range opts {
		o(l)
	}
	if app.Bind("live", &l.cfg) != nil {
		return l
	}
	if v, ok := access.(interface{ validate() error }); ok {
		if err := v.validate(); err != nil {
			app.AddError(err)
			return l
		}
	}
	app.Routes(func(r chi.Router) { r.Get(l.cfg.Path, l.serve) })
	app.Hook(core.Hook{Name: "live", Start: l.start, Stop: l.shutdown})
	return l
}

// Topics registers topic families. Register them before the app starts,
// in the consumer's constructor; topics no family matches are refused.
// "user:<id>" is built in: only that user may subscribe.
func (l *Live) Topics(families ...Family) {
	for _, f := range families {
		if f.Guests && f.Check == nil {
			l.app.AddError(fmt.Errorf("live: topic family %q lets guests in without a Check", f.Prefix))
		}
	}
	l.famMu.Lock()
	defer l.famMu.Unlock()
	l.families = append(l.families, families...)
}

func (l *Live) family(topic string) (Family, bool) {
	l.famMu.RLock()
	defer l.famMu.RUnlock()
	for _, f := range l.families {
		if f.matches(topic) {
			return f, true
		}
	}
	return Family{}, false
}

func ownUserTopic(ctx context.Context, topic string) (bool, error) {
	p, ok := auth.From(ctx)
	return ok && topic == "user:"+p.Subject, nil
}

func (l *Live) q(query string) string {
	if l.db.Dialect() == db.Postgres {
		return query
	}
	return placeholder.ReplaceAllString(query, "?")
}

func (l *Live) start(ctx context.Context) error {
	if err := l.db.CheckTables(ctx, "live", map[string][]string{
		"tegel_live_seq":    {"tenant_id", "seq"},
		"tegel_live_events": {"tenant_id", "seq", "topic", "scope", "payload", "time_ms"},
	}); err != nil {
		return err
	}
	// Only serving has streams to feed; CLI commands can still publish.
	if l.app.CommandName() != "serve" {
		return nil
	}
	l.stop, l.stopped = make(chan struct{}), make(chan struct{})
	go l.poll(context.WithoutCancel(ctx))
	return nil
}

func (l *Live) shutdown(context.Context) error {
	if l.stop == nil {
		return nil
	}
	close(l.stop)
	<-l.stopped
	return nil
}

// Publish records event on topic for the tenant in ctx, inside tx: it is
// sent once tx commits, and never if it rolls back. scope decides who
// receives it: "" everyone subscribed to the topic, "user:<id>" only that
// user, anything else users with the view permission on it. It returns
// the event's sequence number.
func (l *Live) Publish(ctx context.Context, tx *sql.Tx, topic, scope string, e Event) (int64, error) {
	if err := l.checkEvent(topic, scope); err != nil {
		return 0, err
	}
	tenantID := tenant.From(ctx)
	payload, err := json.Marshal(e)
	if err != nil {
		return 0, err
	}
	var seq int64
	if err := tx.QueryRowContext(ctx, l.q(`INSERT INTO tegel_live_seq (tenant_id, seq) VALUES ($1, 1)
ON CONFLICT (tenant_id) DO UPDATE SET seq = tegel_live_seq.seq + 1 RETURNING seq`), tenantID).Scan(&seq); err != nil {
		return 0, fmt.Errorf("live: %w", err)
	}
	if _, err := tx.ExecContext(ctx, l.q(`INSERT INTO tegel_live_events (tenant_id, seq, topic, scope, payload, time_ms) VALUES ($1, $2, $3, $4, $5, $6)`),
		tenantID, seq, topic, scope, string(payload), l.now().UnixMilli()); err != nil {
		return 0, fmt.Errorf("live: %w", err)
	}
	return seq, nil
}

// Seq returns the tenant's latest sequence number. Views return it with
// their data, so the client connects with since=<seq> and misses nothing.
func (l *Live) Seq(ctx context.Context) (int64, error) {
	return l.seq(ctx, tenant.From(ctx))
}

func (l *Live) seq(ctx context.Context, tenantID string) (int64, error) {
	var seq int64
	err := l.db.QueryRowContext(ctx, l.q(`SELECT seq FROM tegel_live_seq WHERE tenant_id = $1`), tenantID).Scan(&seq)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return seq, err
}

// Invalidate makes the streams of users in tenant reload their scopes
// before the next event; users nil means every user. Wire authz.OnChange
// to it.
func (l *Live) Invalidate(_ context.Context, tenantID string, users []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	h := l.hubs[tenantID]
	if h == nil {
		return
	}
	for s := range h.streams {
		if users == nil || slices.Contains(users, s.user) {
			s.stale.Store(true)
		}
	}
}

// Prune deletes events older than the window. Every instance runs it each
// minute.
func (l *Live) Prune(ctx context.Context) error {
	_, err := l.db.ExecContext(ctx, l.q(`DELETE FROM tegel_live_events WHERE time_ms < $1`), l.now().Add(-l.cfg.Window).UnixMilli())
	return err
}

type row struct {
	tenant, topic, scope, payload string
	seq                           int64
}

// poll reads new events for every tenant with streams here and hands them
// to the streams.
func (l *Live) poll(base context.Context) {
	defer close(l.stopped)
	tick := time.NewTicker(l.cfg.Poll)
	defer tick.Stop()
	lastPrune := l.now()
	for {
		select {
		case <-l.stop:
			return
		case <-tick.C:
		}
		ctx, cancel := context.WithTimeout(base, 10*time.Second)
		if err := l.pollOnce(ctx); err != nil {
			l.log.WarnContext(ctx, "poll failed", "error", err)
		}
		if l.now().Sub(lastPrune) >= pruneEvery {
			lastPrune = l.now()
			if err := l.Prune(ctx); err != nil {
				l.log.WarnContext(ctx, "prune failed", "error", err)
			}
		}
		cancel()
	}
}

func (l *Live) pollOnce(ctx context.Context) error {
	l.mu.Lock()
	var where []string
	var args []any
	for id, h := range l.hubs {
		where = append(where, fmt.Sprintf("(tenant_id = $%d AND seq > $%d)", len(args)+1, len(args)+2))
		args = append(args, id, h.cursor)
	}
	l.mu.Unlock()
	if len(where) == 0 {
		return nil
	}
	rows, err := l.db.QueryContext(ctx, l.q(`SELECT tenant_id, seq, topic, scope, payload FROM tegel_live_events WHERE `+
		strings.Join(where, " OR ")+` ORDER BY tenant_id, seq`), args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	var got []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.tenant, &r.seq, &r.topic, &r.scope, &r.payload); err != nil {
			return err
		}
		got = append(got, r)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, r := range got {
		h := l.hubs[r.tenant]
		if h == nil || r.seq <= h.cursor {
			continue
		}
		h.cursor = r.seq
		for s := range h.streams {
			if !s.topics[r.topic] {
				continue
			}
			select {
			case s.events <- r:
			default:
				s.overflow() // the client reconnects and replays
			}
		}
	}
	return nil
}

// attach registers s with its tenant's hub and returns the sequence the
// hub has delivered up to: s gets every later event through its channel.
func (l *Live) attach(ctx context.Context, s *stream) (int64, error) {
	if cursor, ok, err := l.join(s, nil); ok || err != nil {
		return cursor, err
	}
	// The tenant has no hub here: a new one starts at the tenant's
	// sequence. Read it without the lock, which every tenant's fan-out and
	// disconnects share; the poller catches up on anything committed since.
	seq, err := l.seq(ctx, s.tenant)
	if err != nil {
		return 0, err
	}
	cursor, _, err := l.join(s, &seq)
	return cursor, err
}

// join adds s to its tenant's hub, creating it at *seq if there is none
// and seq is given. It reports whether s joined.
func (l *Live) join(s *stream, seq *int64) (int64, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	key := s.tenant + "\x00" + s.user
	if l.perUser[key] >= l.cfg.MaxStreamsPerUser {
		return 0, false, errTooMany
	}
	h := l.hubs[s.tenant]
	if h == nil {
		if seq == nil {
			return 0, false, nil
		}
		h = &hub{cursor: *seq, streams: map[*stream]struct{}{}}
		l.hubs[s.tenant] = h
	}
	h.streams[s] = struct{}{}
	l.perUser[key]++
	return h.cursor, true, nil
}

func (l *Live) detach(s *stream) {
	l.mu.Lock()
	defer l.mu.Unlock()
	key := s.tenant + "\x00" + s.user
	if l.perUser[key]--; l.perUser[key] <= 0 {
		delete(l.perUser, key)
	}
	h := l.hubs[s.tenant]
	if h == nil {
		return
	}
	delete(h.streams, s)
	if len(h.streams) == 0 {
		delete(l.hubs, s.tenant)
	}
}

var errTooMany = errors.New("too many streams")
