// Package webhooks delivers signed events to subscribers' URLs (ADR-0016).
// Consumers emit events inside their own transaction; each matching
// subscription gets a payload built for its owner, delivered from the
// durable jobs queue with retries. Access is checked when emitting and
// again before every attempt.
package webhooks

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/httpclient"
	"github.com/iszla/tegel/modules/jobs"
	"github.com/iszla/tegel/modules/keyring"
	"github.com/iszla/tegel/modules/tenant"
)

// Errors.
var (
	ErrInvalid  = errors.New("webhooks: invalid")
	ErrNotFound = errors.New("webhooks: not found")
)

// Why a subscription is disabled.
const (
	ReasonManual  = "manual"
	ReasonFailing = "failing" // no success within disable_after
)

// Config is the "webhooks" section.
type Config struct {
	// DisableAfter disables a subscription that has failed for this long
	// without a single success.
	DisableAfter time.Duration `koanf:"disable_after"`
	// RetryFor is how long a delivery is retried before it is given up.
	RetryFor time.Duration `koanf:"retry_for"`
	// Retention is how long deliveries and attempts are kept.
	Retention time.Duration `koanf:"retention"`
	// AllowHTTP accepts http:// URLs; otherwise they must be https.
	AllowHTTP bool `koanf:"allow_http"`
	// Concurrency is how many deliveries run at once on each instance.
	Concurrency int `koanf:"concurrency"`
}

// Validate checks the configuration.
func (c Config) Validate() error {
	if c.DisableAfter <= 0 || c.RetryFor <= 0 || c.Retention <= 0 || c.Concurrency < 1 {
		return errors.New("webhooks: disable_after, retry_for, retention and concurrency must be positive")
	}
	return nil
}

// Access reports whether owner (an authz subject such as "user:<id>" or
// "app:<id>") may see what scope names, in the tenant of ctx. It runs when
// emitting and before every attempt.
type Access func(ctx context.Context, owner, scope string) (bool, error)

// AuthzAccess is the usual Access: owner needs perm on the scope.
func AuthzAccess(az *authz.Authz, perm string) Access {
	return func(ctx context.Context, owner, scope string) (bool, error) {
		return az.For(tenant.From(ctx), owner).Can(ctx, perm, scope)
	}
}

// Event is what happened, as the consumer emits it.
type Event struct {
	// Name is matched against subscriptions' filters ("task.updated").
	Name string
	// Scope is what the event is about, for the access check
	// ("project:<id>").
	Scope string
	// Sequence is the consumer's order of events, passed on to receivers
	// (deliveries aren't ordered).
	Sequence int64
}

// Builder returns the payload's data for one subscription owner: only
// what owner may see. Returning nil sends that owner nothing.
type Builder func(ctx context.Context, owner string) (any, error)

// Subscription is a URL that receives events.
type Subscription struct {
	ID, URL string
	// Owner is the authz subject whose access decides what is sent.
	Owner string
	// Events are names, or prefixes ending in "*" ("task.*", "*").
	Events         []string
	Enabled        bool
	DisabledReason string // ReasonManual, ReasonFailing, or ""
	// FailingSince is the first failure since the last success (zero when
	// not failing).
	FailingSince     time.Time
	LastSuccess      time.Time
	Created, Updated time.Time
}

// NewSubscription is what Subscribe takes.
type NewSubscription struct {
	URL, Owner string
	Events     []string
}

// Option configures New.
type Option func(*Webhooks)

// WithClient replaces the HTTP client (default: httpclient "webhooks" with
// the SSRF guard on, no retries of its own and a 10s timeout).
func WithClient(c *http.Client) Option { return func(w *Webhooks) { w.client = c } }

// WithQueueOptions adds options to the delivery queue, after the ones
// webhooks sets from its config.
func WithQueueOptions(opts ...jobs.QueueOption) Option {
	return func(w *Webhooks) { w.queueOpts = append(w.queueOpts, opts...) }
}

// QueueName is the jobs queue deliveries run on.
const QueueName = "webhooks.deliver"

// Webhooks stores subscriptions and delivers events to them.
type Webhooks struct {
	db        *db.DB
	keys      *keyring.Keyring
	access    Access
	client    *http.Client
	queue     *jobs.Queue[deliverArgs]
	queueOpts []jobs.QueueOption
	cfg       Config
	log       *slog.Logger
	now       func() time.Time

	mu         sync.RWMutex
	onDisabled []func(context.Context, Subscription)
}

// New sets up webhooks. Construct it after database, keys and j. Its
// tables are created at start; deliveries and attempts are pruned hourly.
func New(app *core.App, database *db.DB, j *jobs.Jobs, keys *keyring.Keyring, access Access, opts ...Option) *Webhooks {
	w := &Webhooks{
		db: database, keys: keys, access: access, log: app.Logger("webhooks"), now: time.Now,
		cfg: Config{DisableAfter: 5 * 24 * time.Hour, RetryFor: 24 * time.Hour, Retention: 30 * 24 * time.Hour, Concurrency: 4},
	}
	for _, o := range opts {
		o(w)
	}
	if access == nil {
		app.AddError(errors.New("webhooks: needs an access check"))
	}
	if app.Bind("webhooks", &w.cfg) != nil {
		return w
	}
	if w.client == nil {
		w.client = httpclient.New(app, "webhooks", httpclient.WithBlockPrivate(), httpclient.WithRetries(0), httpclient.WithTimeout(10*time.Second))
	}
	// Tables first: the queue's workers start right after.
	app.Hook(core.Hook{Name: "webhooks", Start: w.start})
	w.queue = jobs.NewQueue(j, database, QueueName, w.deliver, append([]jobs.QueueOption{
		jobs.Concurrency(w.cfg.Concurrency), jobs.MaxAttempts(0), jobs.MaxAge(w.cfg.RetryFor),
		jobs.Backoff(30*time.Second, 2*time.Hour), jobs.Timeout(time.Minute), jobs.Retention(7 * 24 * time.Hour),
	}, w.queueOpts...)...)
	j.Every("webhooks.prune", time.Hour, func(ctx context.Context) error {
		_, err := w.Prune(ctx)
		return err
	})
	return w
}

// OnDisabled registers fn to run when a subscription is disabled for
// failing, so the consumer can tell its owner. ctx carries the tenant.
func (w *Webhooks) OnDisabled(fn func(ctx context.Context, s Subscription)) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.onDisabled = append(w.onDisabled, fn)
}

var numbered = regexp.MustCompile(`\$(\d+)`)

// q adapts $n placeholders: SQLite takes ?n, which keeps the numbering.
func (w *Webhooks) q(query string) string {
	if w.db.Dialect() == db.Postgres {
		return query
	}
	return numbered.ReplaceAllString(query, "?$1")
}

func (w *Webhooks) start(ctx context.Context) error {
	for _, stmt := range []string{
		`CREATE TABLE IF NOT EXISTS tegel_webhook_subscriptions (
	tenant_id        TEXT NOT NULL,
	id               TEXT NOT NULL,
	url              TEXT NOT NULL,
	events           TEXT NOT NULL,
	owner            TEXT NOT NULL,
	secret           TEXT NOT NULL,
	enabled          INTEGER NOT NULL,
	disabled_reason  TEXT NOT NULL,
	failing_since_ms BIGINT NOT NULL,
	last_success_ms  BIGINT NOT NULL,
	created_ms       BIGINT NOT NULL,
	updated_ms       BIGINT NOT NULL,
	PRIMARY KEY (tenant_id, id)
)`,
		`CREATE TABLE IF NOT EXISTS tegel_webhook_deliveries (
	tenant_id       TEXT NOT NULL,
	id              TEXT NOT NULL,
	subscription_id TEXT NOT NULL,
	event           TEXT NOT NULL,
	scope           TEXT NOT NULL,
	sequence        BIGINT NOT NULL,
	payload         TEXT NOT NULL,
	created_ms      BIGINT NOT NULL,
	PRIMARY KEY (tenant_id, id)
)`,
		`CREATE INDEX IF NOT EXISTS tegel_webhook_deliveries_created ON tegel_webhook_deliveries (created_ms)`,
		`CREATE TABLE IF NOT EXISTS tegel_webhook_attempts (
	tenant_id       TEXT NOT NULL,
	id              TEXT NOT NULL,
	delivery_id     TEXT NOT NULL,
	subscription_id TEXT NOT NULL,
	event           TEXT NOT NULL,
	attempt         INTEGER NOT NULL,
	status          TEXT NOT NULL,
	response_code   INTEGER NOT NULL,
	latency_ms      BIGINT NOT NULL,
	response        TEXT NOT NULL,
	error           TEXT NOT NULL,
	created_ms      BIGINT NOT NULL,
	PRIMARY KEY (tenant_id, id)
)`,
		`CREATE INDEX IF NOT EXISTS tegel_webhook_attempts_delivery ON tegel_webhook_attempts (tenant_id, delivery_id)`,
		`CREATE INDEX IF NOT EXISTS tegel_webhook_attempts_subscription ON tegel_webhook_attempts (tenant_id, subscription_id, created_ms)`,
		`CREATE INDEX IF NOT EXISTS tegel_webhook_attempts_created ON tegel_webhook_attempts (created_ms)`,
	} {
		if _, err := w.db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("webhooks: %w", err)
		}
	}
	return nil
}

func newID(prefix string) string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

var ownerPattern = regexp.MustCompile(`^[a-z]+:[^\s]+$`)

func (w *Webhooks) validate(rawURL string, events []string) error {
	u, err := url.Parse(rawURL)
	switch {
	case err != nil || u.Host == "":
		return fmt.Errorf("%w: url %q", ErrInvalid, rawURL)
	case u.Scheme != "https" && (u.Scheme != "http" || !w.cfg.AllowHTTP):
		return fmt.Errorf("%w: url must be https", ErrInvalid)
	case len(events) == 0:
		return fmt.Errorf("%w: a subscription needs events", ErrInvalid)
	}
	for _, ev := range events {
		if ev == "" || strings.ContainsAny(ev, " \t\n") || strings.Contains(strings.TrimSuffix(ev, "*"), "*") {
			return fmt.Errorf("%w: event filter %q (names, or a prefix ending in *)", ErrInvalid, ev)
		}
	}
	return nil
}

func matches(filters []string, name string) bool {
	for _, f := range filters {
		if prefix, ok := strings.CutSuffix(f, "*"); ok && strings.HasPrefix(name, prefix) || f == name {
			return true
		}
	}
	return false
}

func (w *Webhooks) aad(tenantID, id string) []byte {
	return []byte("webhooks:" + tenantID + ":" + id)
}

// Subscribe adds a subscription in the tenant of ctx and returns it with
// its signing secret, which is shown only now.
func (w *Webhooks) Subscribe(ctx context.Context, n NewSubscription) (Subscription, string, error) {
	if err := w.validate(n.URL, n.Events); err != nil {
		return Subscription{}, "", err
	}
	if !ownerPattern.MatchString(n.Owner) {
		return Subscription{}, "", fmt.Errorf("%w: owner %q must be a subject such as user:<id> or app:<id>", ErrInvalid, n.Owner)
	}
	tenantID := tenant.From(ctx)
	id := newID("whs_")
	secret := newSecret()
	sealed, err := w.keys.Seal([]byte(secret), w.aad(tenantID, id))
	if err != nil {
		return Subscription{}, "", fmt.Errorf("webhooks: %w", err)
	}
	now := w.now().UnixMilli()
	if _, err := w.db.ExecContext(ctx, w.q(`INSERT INTO tegel_webhook_subscriptions
	(tenant_id, id, url, events, owner, secret, enabled, disabled_reason, failing_since_ms, last_success_ms, created_ms, updated_ms)
VALUES ($1, $2, $3, $4, $5, $6, 1, '', 0, 0, $7, $7)`),
		tenantID, id, n.URL, strings.Join(n.Events, " "), n.Owner, sealed, now); err != nil {
		return Subscription{}, "", fmt.Errorf("webhooks: %w", err)
	}
	s, err := w.Get(ctx, id)
	return s, secret, err
}

const subscriptionColumns = `id, url, events, owner, enabled, disabled_reason, failing_since_ms, last_success_ms, created_ms, updated_ms`

func scanSubscription(row interface{ Scan(...any) error }) (Subscription, error) {
	var s Subscription
	var events string
	var enabled int
	var failing, success, created, updated int64
	if err := row.Scan(&s.ID, &s.URL, &events, &s.Owner, &enabled, &s.DisabledReason, &failing, &success, &created, &updated); err != nil {
		return Subscription{}, err
	}
	s.Events = strings.Fields(events)
	s.Enabled = enabled != 0
	s.FailingSince, s.LastSuccess = msTime(failing), msTime(success)
	s.Created, s.Updated = msTime(created), msTime(updated)
	return s, nil
}

func msTime(ms int64) time.Time {
	if ms == 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms).UTC()
}

// Get returns a subscription of the tenant of ctx.
func (w *Webhooks) Get(ctx context.Context, id string) (Subscription, error) {
	s, err := scanSubscription(w.db.QueryRowContext(ctx, w.q(`SELECT `+subscriptionColumns+` FROM tegel_webhook_subscriptions
WHERE tenant_id = $1 AND id = $2`), tenant.From(ctx), id))
	if errors.Is(err, sql.ErrNoRows) {
		return Subscription{}, ErrNotFound
	}
	if err != nil {
		return Subscription{}, fmt.Errorf("webhooks: %w", err)
	}
	return s, nil
}

// Subscriptions lists the tenant's subscriptions, oldest first: all, or
// owner's.
func (w *Webhooks) Subscriptions(ctx context.Context, owner string) ([]Subscription, error) {
	query := `SELECT ` + subscriptionColumns + ` FROM tegel_webhook_subscriptions WHERE tenant_id = $1`
	args := []any{tenant.From(ctx)}
	if owner != "" {
		query += ` AND owner = $2`
		args = append(args, owner)
	}
	rows, err := w.db.QueryContext(ctx, w.q(query+` ORDER BY created_ms, id`), args...)
	if err != nil {
		return nil, fmt.Errorf("webhooks: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Subscription{}
	for rows.Next() {
		s, err := scanSubscription(rows)
		if err != nil {
			return nil, fmt.Errorf("webhooks: %w", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// update runs an UPDATE on one subscription and reports ErrNotFound when
// there is none.
func (w *Webhooks) update(ctx context.Context, set string, id string, args ...any) error {
	args = append([]any{tenant.From(ctx), id, w.now().UnixMilli()}, args...)
	res, err := w.db.ExecContext(ctx, w.q(`UPDATE tegel_webhook_subscriptions SET updated_ms = $3, `+set+` WHERE tenant_id = $1 AND id = $2`), args...)
	if err != nil {
		return fmt.Errorf("webhooks: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("webhooks: %w", err)
	} else if n == 0 {
		return ErrNotFound
	}
	return nil
}

// Update changes a subscription's URL and events.
func (w *Webhooks) Update(ctx context.Context, id, rawURL string, events []string) (Subscription, error) {
	if _, err := w.Get(ctx, id); err != nil {
		return Subscription{}, err
	}
	if err := w.validate(rawURL, events); err != nil {
		return Subscription{}, err
	}
	if err := w.update(ctx, `url = $4, events = $5`, id, rawURL, strings.Join(events, " ")); err != nil {
		return Subscription{}, err
	}
	return w.Get(ctx, id)
}

// RotateSecret replaces a subscription's secret and returns the new one.
// Attempts from now on are signed with it only.
func (w *Webhooks) RotateSecret(ctx context.Context, id string) (string, error) {
	secret := newSecret()
	sealed, err := w.keys.Seal([]byte(secret), w.aad(tenant.From(ctx), id))
	if err != nil {
		return "", fmt.Errorf("webhooks: %w", err)
	}
	return secret, w.update(ctx, `secret = $4`, id, sealed)
}

// Enable turns a subscription on and forgets its failures.
func (w *Webhooks) Enable(ctx context.Context, id string) error {
	return w.update(ctx, `enabled = 1, disabled_reason = '', failing_since_ms = 0`, id)
}

// Disable turns a subscription off. Pending deliveries to it are dropped.
func (w *Webhooks) Disable(ctx context.Context, id string) error {
	return w.update(ctx, `enabled = 0, disabled_reason = $4`, id, ReasonManual)
}

// Delete removes a subscription with its deliveries and attempts.
func (w *Webhooks) Delete(ctx context.Context, id string) error {
	tenantID := tenant.From(ctx)
	return w.db.Tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, w.q(`DELETE FROM tegel_webhook_subscriptions WHERE tenant_id = $1 AND id = $2`), tenantID, id)
		if err != nil {
			return fmt.Errorf("webhooks: %w", err)
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return ErrNotFound
		}
		for _, table := range []string{"tegel_webhook_deliveries", "tegel_webhook_attempts"} {
			if _, err := tx.ExecContext(ctx, w.q(`DELETE FROM `+table+` WHERE tenant_id = $1 AND subscription_id = $2`), tenantID, id); err != nil {
				return fmt.Errorf("webhooks: %w", err)
			}
		}
		return nil
	})
}

func (w *Webhooks) disabledHooks() []func(context.Context, Subscription) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return slices.Clone(w.onDisabled)
}
