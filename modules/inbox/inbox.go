// Package inbox stores in-app notifications and delivers them live
// (ADR-0017). Consumers decide who is notified about what: they call
// Notify inside their own transaction with a reference, never content, and
// register a batched resolver that turns references into display data
// under the reader's current permissions.
package inbox

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/live"
	"github.com/iszla/tegel/modules/tenant"
)

// Errors.
var (
	ErrInvalid  = errors.New("inbox: invalid")
	ErrNotFound = errors.New("inbox: not found")
	ErrNoUser   = errors.New("inbox: no signed-in user")
)

// Config is the "inbox" section.
type Config struct {
	// Retention is how long notifications are kept after their last update.
	Retention time.Duration `koanf:"retention"`
}

// Validate checks the configuration.
func (c Config) Validate() error {
	if c.Retention <= 0 {
		return errors.New("inbox.retention must be positive")
	}
	return nil
}

// Kind is a kind of notification a consumer sends. Users turn kinds on and
// off; Off kinds start turned off.
type Kind struct {
	ID, Name string
	Off      bool
}

// Item is what a reference shows as, for one reader.
type Item struct {
	Title string
	Link  string
	// Text is optional detail, such as an excerpt the reader may see.
	Text string
}

// Resolver turns references into items for the reader in ctx. References
// the reader can't see, or that are gone, are left out of the map.
type Resolver func(ctx context.Context, refs []string) (map[string]Item, error)

// Notification is what Notify sends.
type Notification struct {
	// Recipients are user ids. Those without Perm on Scope, or who turned
	// Kind off, are dropped.
	Recipients  []string
	Kind        string
	Ref         string // what it is about, such as "task:<id>"
	Perm, Scope string
	// Group collapses unread notifications with the same key, such as
	// "task:<id>", into one entry with a count. "" never collapses.
	Group string
	Actor string // the user who caused it, if any
}

// Entry is a notification as listed.
type Entry struct {
	ID, Kind, Ref, Actor string
	Count                int // notifications collapsed into this one
	Created, Updated     time.Time
	Read                 bool
	// Available is false when no resolver knows Ref for this reader any
	// more; Item is then empty.
	Available bool
	Item      Item
}

// ListOptions select a page.
type ListOptions struct {
	Unread bool
	// After is a page's Next.
	After string
	// Limit defaults to 50, at most 200.
	Limit int
}

// Page is a page of entries, newest first.
type Page struct {
	Entries []Entry
	Next    string // "" on the last page
	Unread  int    // all unread entries, not only this page's
}

// Pref is a kind and whether the user receives it.
type Pref struct {
	ID, Name string
	On       bool
}

// Option configures New.
type Option func(*Inbox)

// WithLive publishes every notification on "user:<id>", so badges update
// without reloading.
func WithLive(l *live.Live) Option { return func(i *Inbox) { i.live = l } }

const pruneEvery = time.Hour

var placeholder = regexp.MustCompile(`\$\d+`)

// Inbox stores and lists notifications.
type Inbox struct {
	db   *db.DB
	az   *authz.Authz
	live *live.Live
	cfg  Config
	log  *slog.Logger
	now  func() time.Time

	mu      sync.RWMutex
	kinds   []Kind
	sources map[string]Resolver

	stop, stopped chan struct{}
}

// New creates the inbox. Its tables are created at start; old entries are
// pruned hourly.
func New(app *core.App, database *db.DB, az *authz.Authz, opts ...Option) *Inbox {
	i := &Inbox{
		db: database, az: az, log: app.Logger("inbox"), now: time.Now,
		cfg:     Config{Retention: 90 * 24 * time.Hour},
		sources: map[string]Resolver{},
	}
	for _, o := range opts {
		o(i)
	}
	if app.Bind("inbox", &i.cfg) != nil {
		return i
	}
	app.Hook(core.Hook{Name: "inbox", Start: i.start, Stop: i.shutdown})
	return i
}

// Kinds declares kinds of notifications. Call it before start.
func (i *Inbox) Kinds(kinds ...Kind) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.kinds = append(i.kinds, kinds...)
}

// Source registers the resolver of references starting with prefix, such
// as "task:".
func (i *Inbox) Source(prefix string, r Resolver) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.sources[prefix] = r
}

func (i *Inbox) kind(id string) (Kind, bool) {
	i.mu.RLock()
	defer i.mu.RUnlock()
	for _, k := range i.kinds {
		if k.ID == id {
			return k, true
		}
	}
	return Kind{}, false
}

func (i *Inbox) q(query string) string {
	if i.db.Dialect() == db.Postgres {
		return query
	}
	return placeholder.ReplaceAllString(query, "?")
}

func (i *Inbox) start(ctx context.Context) error {
	for _, stmt := range []string{
		`CREATE TABLE IF NOT EXISTS tegel_inbox (
	tenant_id  TEXT NOT NULL,
	id         TEXT NOT NULL,
	user_id    TEXT NOT NULL,
	kind       TEXT NOT NULL,
	ref        TEXT NOT NULL,
	scope      TEXT NOT NULL,
	group_key  TEXT NOT NULL,
	actor_id   TEXT NOT NULL,
	count      INTEGER NOT NULL,
	created_ms BIGINT NOT NULL,
	updated_ms BIGINT NOT NULL,
	read_ms    BIGINT NOT NULL,
	PRIMARY KEY (tenant_id, id)
)`,
		`CREATE INDEX IF NOT EXISTS tegel_inbox_user ON tegel_inbox (tenant_id, user_id, updated_ms)`,
		`CREATE INDEX IF NOT EXISTS tegel_inbox_updated ON tegel_inbox (updated_ms)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS tegel_inbox_group ON tegel_inbox (tenant_id, user_id, group_key) WHERE read_ms = 0 AND group_key <> ''`,
		`CREATE TABLE IF NOT EXISTS tegel_inbox_prefs (
	tenant_id TEXT NOT NULL,
	user_id   TEXT NOT NULL,
	kind      TEXT NOT NULL,
	enabled   INTEGER NOT NULL,
	PRIMARY KEY (tenant_id, user_id, kind)
)`,
	} {
		if _, err := i.db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("inbox: %w", err)
		}
	}
	i.stop, i.stopped = make(chan struct{}), make(chan struct{})
	go i.pruneLoop(context.WithoutCancel(ctx))
	return nil
}

func (i *Inbox) shutdown(context.Context) error {
	if i.stop == nil {
		return nil
	}
	close(i.stop)
	<-i.stopped
	return nil
}

func (i *Inbox) pruneLoop(ctx context.Context) {
	defer close(i.stopped)
	t := time.NewTicker(pruneEvery)
	defer t.Stop()
	for {
		select {
		case <-i.stop:
			return
		case <-t.C:
			if _, err := i.Prune(ctx); err != nil {
				i.log.WarnContext(ctx, "pruning", "error", err)
			}
		}
	}
}

// Prune deletes entries not updated within the retention, in every tenant,
// and returns how many.
func (i *Inbox) Prune(ctx context.Context) (int64, error) {
	res, err := i.db.ExecContext(ctx, i.q(`DELETE FROM tegel_inbox WHERE updated_ms < $1`), i.now().Add(-i.cfg.Retention).UnixMilli())
	if err != nil {
		return 0, fmt.Errorf("inbox: %w", err)
	}
	return res.RowsAffected()
}

// Notify notifies the recipients inside tx, the caller's transaction, in
// the tenant of ctx. Recipients are checked here: who lacks n.Perm on
// n.Scope, or turned n.Kind off, gets nothing.
func (i *Inbox) Notify(ctx context.Context, tx *sql.Tx, n Notification) error {
	kind, ok := i.kind(n.Kind)
	switch {
	case !ok:
		return fmt.Errorf("%w: unknown kind %q", ErrInvalid, n.Kind)
	case n.Ref == "", n.Perm == "", n.Scope == "":
		return fmt.Errorf("%w: a notification needs a ref, a permission and a scope", ErrInvalid)
	}
	tenantID := tenant.From(ctx)
	now := i.now().UnixMilli()
	seen := map[string]bool{}
	for _, user := range n.Recipients {
		if user == "" || seen[user] {
			continue
		}
		seen[user] = true
		on, err := i.enabled(ctx, tx, tenantID, user, kind)
		if err != nil {
			return err
		}
		if !on {
			continue
		}
		if ok, err := i.az.For(tenantID, "user:"+user).Can(ctx, n.Perm, n.Scope); err != nil {
			return fmt.Errorf("inbox: %w", err)
		} else if !ok {
			continue
		}
		var id string
		if err := tx.QueryRowContext(ctx, i.q(`INSERT INTO tegel_inbox
	(tenant_id, id, user_id, kind, ref, scope, group_key, actor_id, count, created_ms, updated_ms, read_ms)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 1, $9, $10, 0)
ON CONFLICT (tenant_id, user_id, group_key) WHERE read_ms = 0 AND group_key <> '' DO UPDATE SET
	kind = excluded.kind, ref = excluded.ref, scope = excluded.scope, actor_id = excluded.actor_id,
	count = tegel_inbox.count + 1, updated_ms = excluded.updated_ms
RETURNING id`), tenantID, newID(), user, n.Kind, n.Ref, n.Scope, n.Group, n.Actor, now, now).Scan(&id); err != nil {
			return fmt.Errorf("inbox: %w", err)
		}
		if i.live != nil {
			if _, err := i.live.Publish(ctx, tx, "user:"+user, "user:"+user, live.Event{Type: "inbox", ID: id}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (i *Inbox) enabled(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, tenantID, user string, k Kind,
) (bool, error) {
	var on int
	err := q.QueryRowContext(ctx, i.q(`SELECT enabled FROM tegel_inbox_prefs WHERE tenant_id = $1 AND user_id = $2 AND kind = $3`),
		tenantID, user, k.ID).Scan(&on)
	if errors.Is(err, sql.ErrNoRows) {
		return !k.Off, nil
	}
	if err != nil {
		return false, fmt.Errorf("inbox: %w", err)
	}
	return on != 0, nil
}

// reader returns the tenant and user of ctx.
func reader(ctx context.Context) (string, string, error) {
	p, ok := auth.From(ctx)
	if !ok || p.Subject == "" {
		return "", "", ErrNoUser
	}
	return tenant.From(ctx), p.Subject, nil
}

// List lists the reader's entries, newest first, with items resolved for
// them.
func (i *Inbox) List(ctx context.Context, o ListOptions) (Page, error) {
	tenantID, user, err := reader(ctx)
	if err != nil {
		return Page{}, err
	}
	limit := o.Limit
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, 200)
	query := `SELECT id, kind, ref, actor_id, count, created_ms, updated_ms, read_ms FROM tegel_inbox WHERE tenant_id = $1 AND user_id = $2`
	args := []any{tenantID, user}
	if o.Unread {
		query += ` AND read_ms = 0`
	}
	if o.After != "" {
		ms, id, err := parseCursor(o.After)
		if err != nil {
			return Page{}, err
		}
		query += ` AND (updated_ms < $3 OR (updated_ms = $4 AND id < $5))`
		args = append(args, ms, ms, id)
	}
	query += ` ORDER BY updated_ms DESC, id DESC LIMIT ` + strconv.Itoa(limit+1)
	rows, err := i.db.QueryContext(ctx, i.q(query), args...)
	if err != nil {
		return Page{}, fmt.Errorf("inbox: %w", err)
	}
	defer func() { _ = rows.Close() }()
	page := Page{Entries: []Entry{}}
	for rows.Next() {
		var e Entry
		var created, updated, read int64
		if err := rows.Scan(&e.ID, &e.Kind, &e.Ref, &e.Actor, &e.Count, &created, &updated, &read); err != nil {
			return Page{}, fmt.Errorf("inbox: %w", err)
		}
		e.Created, e.Updated, e.Read = time.UnixMilli(created).UTC(), time.UnixMilli(updated).UTC(), read != 0
		page.Entries = append(page.Entries, e)
	}
	if err := rows.Err(); err != nil {
		return Page{}, fmt.Errorf("inbox: %w", err)
	}
	if len(page.Entries) > limit {
		page.Entries = page.Entries[:limit]
		last := page.Entries[limit-1]
		page.Next = strconv.FormatInt(last.Updated.UnixMilli(), 10) + "." + last.ID
	}
	if err := i.resolve(ctx, page.Entries); err != nil {
		return Page{}, err
	}
	page.Unread, err = i.Unread(ctx)
	return page, err
}

func parseCursor(s string) (int64, string, error) {
	ms, id, ok := strings.Cut(s, ".")
	n, err := strconv.ParseInt(ms, 10, 64)
	if !ok || err != nil || id == "" {
		return 0, "", fmt.Errorf("%w: cursor %q", ErrInvalid, s)
	}
	return n, id, nil
}

// resolve fills the entries' items, one resolver call per source.
func (i *Inbox) resolve(ctx context.Context, entries []Entry) error {
	i.mu.RLock()
	prefixes := make([]string, 0, len(i.sources))
	for p := range i.sources {
		prefixes = append(prefixes, p)
	}
	sources := i.sources
	i.mu.RUnlock()
	// The longest prefix wins.
	slices.SortFunc(prefixes, func(a, b string) int { return len(b) - len(a) })
	batches := map[string][]string{}
	for _, e := range entries {
		for _, p := range prefixes {
			if strings.HasPrefix(e.Ref, p) {
				if !slices.Contains(batches[p], e.Ref) {
					batches[p] = append(batches[p], e.Ref)
				}
				break
			}
		}
	}
	items := map[string]Item{}
	for p, refs := range batches {
		i.mu.RLock()
		r := sources[p]
		i.mu.RUnlock()
		got, err := r(ctx, refs)
		if err != nil {
			return fmt.Errorf("inbox: resolving %s: %w", p, err)
		}
		for _, ref := range refs {
			if it, ok := got[ref]; ok {
				items[ref] = it
			}
		}
	}
	for n := range entries {
		entries[n].Item, entries[n].Available = items[entries[n].Ref]
	}
	return nil
}

// Unread counts the reader's unread entries.
func (i *Inbox) Unread(ctx context.Context) (int, error) {
	tenantID, user, err := reader(ctx)
	if err != nil {
		return 0, err
	}
	var n int
	if err := i.db.QueryRowContext(ctx, i.q(`SELECT COUNT(*) FROM tegel_inbox WHERE tenant_id = $1 AND user_id = $2 AND read_ms = 0`),
		tenantID, user).Scan(&n); err != nil {
		return 0, fmt.Errorf("inbox: %w", err)
	}
	return n, nil
}

// MarkRead marks one of the reader's entries read.
func (i *Inbox) MarkRead(ctx context.Context, id string) error {
	tenantID, user, err := reader(ctx)
	if err != nil {
		return err
	}
	var exists int
	err = i.db.QueryRowContext(ctx, i.q(`SELECT 1 FROM tegel_inbox WHERE tenant_id = $1 AND user_id = $2 AND id = $3`), tenantID, user, id).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("inbox: %w", err)
	}
	if _, err := i.db.ExecContext(ctx, i.q(`UPDATE tegel_inbox SET read_ms = $1 WHERE tenant_id = $2 AND user_id = $3 AND id = $4 AND read_ms = 0`),
		i.now().UnixMilli(), tenantID, user, id); err != nil {
		return fmt.Errorf("inbox: %w", err)
	}
	return nil
}

// MarkAllRead marks all the reader's entries read.
func (i *Inbox) MarkAllRead(ctx context.Context) error {
	tenantID, user, err := reader(ctx)
	if err != nil {
		return err
	}
	if _, err := i.db.ExecContext(ctx, i.q(`UPDATE tegel_inbox SET read_ms = $1 WHERE tenant_id = $2 AND user_id = $3 AND read_ms = 0`),
		i.now().UnixMilli(), tenantID, user); err != nil {
		return fmt.Errorf("inbox: %w", err)
	}
	return nil
}

// Prefs lists every kind and whether the reader receives it.
func (i *Inbox) Prefs(ctx context.Context) ([]Pref, error) {
	tenantID, user, err := reader(ctx)
	if err != nil {
		return nil, err
	}
	i.mu.RLock()
	kinds := slices.Clone(i.kinds)
	i.mu.RUnlock()
	out := make([]Pref, 0, len(kinds))
	for _, k := range kinds {
		on, err := i.enabled(ctx, i.db, tenantID, user, k)
		if err != nil {
			return nil, err
		}
		out = append(out, Pref{ID: k.ID, Name: k.Name, On: on})
	}
	return out, nil
}

// SetPref turns a kind on or off for the reader.
func (i *Inbox) SetPref(ctx context.Context, kind string, on bool) error {
	tenantID, user, err := reader(ctx)
	if err != nil {
		return err
	}
	if _, ok := i.kind(kind); !ok {
		return fmt.Errorf("%w: unknown kind %q", ErrInvalid, kind)
	}
	enabled := 0
	if on {
		enabled = 1
	}
	if _, err := i.db.ExecContext(ctx, i.q(`INSERT INTO tegel_inbox_prefs (tenant_id, user_id, kind, enabled) VALUES ($1, $2, $3, $4)
ON CONFLICT (tenant_id, user_id, kind) DO UPDATE SET enabled = excluded.enabled`), tenantID, user, kind, enabled); err != nil {
		return fmt.Errorf("inbox: %w", err)
	}
	return nil
}

func newID() string {
	b := make([]byte, 10)
	_, _ = rand.Read(b)
	return "inb_" + hex.EncodeToString(b)
}
