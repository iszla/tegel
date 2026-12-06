package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"regexp"
	"sync"
	"time"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/db"
)

// Item is one unit of work on a queue, as its handler sees it.
type Item[T any] struct {
	ID   string
	Args T
	// Attempt counts from 1 and includes this one.
	Attempt int
	// Tenant is the tenant the item was enqueued in ("" without one). The
	// handler's ctx carries it too, through WithTenant's hook.
	Tenant   string
	Enqueued time.Time
}

// Handler processes an item. A nil error finishes it; an error retries it
// with backoff, and Permanent(err) gives up at once.
type Handler[T any] func(ctx context.Context, item Item[T]) error

type permanent struct{ err error }

func (p permanent) Error() string { return p.err.Error() }
func (p permanent) Unwrap() error { return p.err }

// Permanent marks err as not worth retrying: the item goes straight to
// dead.
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return permanent{err}
}

// IsPermanent reports whether err was marked with Permanent.
func IsPermanent(err error) bool {
	var p permanent
	return errors.As(err, &p)
}

// QueueOption configures a queue.
type QueueOption func(*queueConfig)

type queueConfig struct {
	concurrency            int
	maxAttempts            int
	maxAge                 time.Duration
	backoffMin, backoffMax time.Duration
	timeout                time.Duration
	retention              time.Duration
	poll                   time.Duration
}

// Concurrency sets how many items run at once on each instance (default
// 4).
func Concurrency(n int) QueueOption { return func(c *queueConfig) { c.concurrency = n } }

// MaxAttempts sets the attempts before an item is dead (default 10; 0: no
// limit, use MaxAge).
func MaxAttempts(n int) QueueOption { return func(c *queueConfig) { c.maxAttempts = n } }

// MaxAge stops retrying items whose next attempt would come later than d
// after they were enqueued (default 0: no limit).
func MaxAge(d time.Duration) QueueOption { return func(c *queueConfig) { c.maxAge = d } }

// Backoff sets the wait before the first retry, doubled for each further
// one up to maxWait, with jitter (default 10s, 1h).
func Backoff(minWait, maxWait time.Duration) QueueOption {
	return func(c *queueConfig) { c.backoffMin, c.backoffMax = minWait, maxWait }
}

// Timeout bounds one attempt (default 5m). The item stays locked a little
// longer, then another worker may take it.
func Timeout(d time.Duration) QueueOption { return func(c *queueConfig) { c.timeout = d } }

// Retention sets how long done and dead items are kept (default 7 days).
func Retention(d time.Duration) QueueOption { return func(c *queueConfig) { c.retention = d } }

// PollInterval sets how often idle workers look for due items (default
// 1s). Enqueue on the same instance wakes them sooner.
func PollInterval(d time.Duration) QueueOption { return func(c *queueConfig) { c.poll = d } }

func (c queueConfig) validate() error {
	var errs []error
	if c.concurrency < 1 {
		errs = append(errs, errors.New("concurrency must be at least 1"))
	}
	if c.maxAttempts < 0 || c.maxAge < 0 || (c.maxAttempts == 0 && c.maxAge == 0) {
		errs = append(errs, errors.New("needs max attempts or a max age"))
	}
	if c.backoffMin <= 0 || c.backoffMax < c.backoffMin {
		errs = append(errs, errors.New("backoff must be positive, min at most max"))
	}
	if c.timeout <= 0 || c.retention <= 0 || c.poll <= 0 {
		errs = append(errs, errors.New("timeout, retention and poll interval must be positive"))
	}
	return errors.Join(errs...)
}

// EnqueueOption configures one Enqueue.
type EnqueueOption func(*enqueueOptions)

type enqueueOptions struct {
	at  time.Time
	key string
}

// At runs the item no earlier than t.
func At(t time.Time) EnqueueOption { return func(o *enqueueOptions) { o.at = t } }

// Key deduplicates: while an item with the same key waits in the same
// queue and tenant, Enqueue returns that item instead of adding one. An
// item already running doesn't count (it has read its inputs); if it then
// fails while a newer one waits, the newer one supersedes it.
func Key(k string) EnqueueOption { return func(o *enqueueOptions) { o.key = k } }

// QueueStats counts a queue's items in all tenants.
type QueueStats struct {
	Pending int `json:"pending"` // waiting or running
	Done    int `json:"done"`
	Dead    int `json:"dead"`
}

// Queue is a durable queue of items of type T, stored in a database and
// shared by all replicas.
type Queue[T any] struct {
	q *queue
}

type rawItem struct {
	id, tenant string
	args       []byte
	attempts   int
	created    int64
}

type queue struct {
	j      *Jobs
	db     *db.DB
	name   string
	cfg    queueConfig
	log    *slog.Logger
	now    func() time.Time
	handle func(ctx context.Context, it rawItem) error

	wake    chan struct{}
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	running bool

	afterKeyConflict func() // test seam: runs before the twin lookup
}

// NewQueue registers a queue on database, whose items handler processes.
// Workers run under serve. Items live in table tegel_job_items, from
// Migrations, checked at start.
func NewQueue[T any](j *Jobs, database *db.DB, name string, handler Handler[T], opts ...QueueOption) *Queue[T] {
	cfg := queueConfig{
		concurrency: 4, maxAttempts: 10, backoffMin: 10 * time.Second, backoffMax: time.Hour,
		timeout: 5 * time.Minute, retention: 7 * 24 * time.Hour, poll: time.Second,
	}
	for _, o := range opts {
		o(&cfg)
	}
	q := &queue{j: j, db: database, name: name, cfg: cfg, log: j.log.With("queue", name), now: time.Now, wake: make(chan struct{}, 1)}
	q.handle = func(ctx context.Context, it rawItem) error {
		item := Item[T]{ID: it.id, Attempt: it.attempts, Tenant: it.tenant, Enqueued: time.UnixMilli(it.created).UTC()}
		if err := json.Unmarshal(it.args, &item.Args); err != nil {
			return Permanent(fmt.Errorf("decoding args: %w", err))
		}
		return handler(ctx, item)
	}
	var errs []error
	if database == nil {
		errs = append(errs, errors.New("needs a database"))
	}
	if handler == nil {
		errs = append(errs, errors.New("needs a handler"))
	}
	if err := cfg.validate(); err != nil {
		errs = append(errs, err)
	}
	if err := errors.Join(errs...); err != nil {
		j.app.AddError(fmt.Errorf("jobs: queue %q: %w", name, err))
		return &Queue[T]{q: q}
	}
	j.mu.Lock()
	_, dup := j.queues[name]
	if !dup {
		j.queues[name] = q
		j.queueNames = append(j.queueNames, name)
	}
	j.mu.Unlock()
	if dup {
		j.app.AddError(fmt.Errorf("jobs: queue %q is registered twice", name))
		return &Queue[T]{q: q}
	}
	j.app.Hook(core.Hook{Name: "jobs queue " + name, Start: q.start, Stop: q.stop})
	return &Queue[T]{q: q}
}

var numbered = regexp.MustCompile(`\$(\d+)`)

// sql adapts $n placeholders: SQLite takes ?n, which keeps argument
// numbering.
func (q *queue) sql(query string) string {
	if q.db.Dialect() == db.Postgres {
		return query
	}
	return numbered.ReplaceAllString(query, "?$1")
}

func (q *queue) start(ctx context.Context) error {
	if err := q.db.CheckTables(ctx, "jobs", map[string][]string{
		"tegel_job_items": {"id", "queue", "tenant_id", "dedup_key", "args", "state", "attempts", "run_at_ms", "created_ms", "updated_ms", "locked_until_ms", "locked_by", "last_error"},
	}); err != nil {
		return err
	}
	if !q.j.cfg.Workers || q.j.app.CommandName() != "serve" {
		return nil
	}
	base, cancel := context.WithCancel(context.WithoutCancel(ctx))
	q.cancel, q.running = cancel, true
	q.wg.Go(func() { q.dispatch(base) })
	q.wg.Go(func() { q.cleanup(base) })
	return nil
}

func (q *queue) stop(ctx context.Context) error {
	if !q.running {
		return nil
	}
	q.cancel()
	done := make(chan struct{})
	go func() { q.wg.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("jobs: queue %s still running at shutdown: %w", q.name, ctx.Err())
	}
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Enqueue adds an item inside tx, the caller's transaction, so it exists
// only if the change commits. With a nil tx it is written at once. It
// returns the item's id, or the pending item's with the same Key.
func (qu *Queue[T]) Enqueue(ctx context.Context, tx *sql.Tx, args T, opts ...EnqueueOption) (string, error) {
	q := qu.q
	var o enqueueOptions
	for _, opt := range opts {
		opt(&o)
	}
	body, err := json.Marshal(args)
	if err != nil {
		return "", fmt.Errorf("jobs: queue %s: encoding args: %w", q.name, err)
	}
	var ex execer = q.db
	if tx != nil {
		ex = tx
	}
	tenantID := ""
	if q.j.lookupTenant != nil {
		tenantID, _ = q.j.lookupTenant(ctx)
	}
	now := q.now().UnixMilli()
	runAt := now
	if !o.at.IsZero() {
		runAt = o.at.UnixMilli()
	}
	id := "job_" + newRunID()
	// A worker can claim the waiting twin between the INSERT and the
	// lookup. It is running then, so the key needs a new item: insert again.
	for attempt := 1; ; attempt++ {
		res, err := ex.ExecContext(ctx, q.sql(`INSERT INTO tegel_job_items
	(id, queue, tenant_id, dedup_key, args, state, attempts, run_at_ms, created_ms, updated_ms, locked_until_ms, locked_by, last_error)
VALUES ($1, $2, $3, $4, $5, 'pending', 0, $6, $7, $7, 0, '', '')
ON CONFLICT (queue, tenant_id, dedup_key) WHERE state = 'pending' AND dedup_key <> '' AND locked_by = '' DO NOTHING`),
			id, q.name, tenantID, o.key, string(body), runAt, now)
		if err != nil {
			return "", fmt.Errorf("jobs: queue %s: %w", q.name, err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return "", fmt.Errorf("jobs: queue %s: %w", q.name, err)
		}
		if n > 0 {
			break
		}
		if q.afterKeyConflict != nil {
			q.afterKeyConflict()
		}
		var twin string
		err = ex.QueryRowContext(ctx, q.sql(`SELECT id FROM tegel_job_items
WHERE queue = $1 AND tenant_id = $2 AND dedup_key = $3 AND state = 'pending' AND locked_by = ''`), q.name, tenantID, o.key).Scan(&twin)
		if err == nil {
			return twin, nil
		}
		if !errors.Is(err, sql.ErrNoRows) || attempt == maxEnqueueAttempts {
			return "", fmt.Errorf("jobs: queue %s: %w", q.name, err)
		}
	}
	select {
	case q.wake <- struct{}{}:
	default:
	}
	return id, nil
}

// maxEnqueueAttempts bounds Enqueue's retries when claims keep taking the
// waiting twin between its INSERT and its lookup.
const maxEnqueueAttempts = 5

// RetryDead makes dead items pending again with fresh attempts: the given
// ones, or all of the queue's. An item whose key already waits is skipped,
// and of dead items sharing a key, retrying all retries only the newest. It
// returns how many.
func (qu *Queue[T]) RetryDead(ctx context.Context, ids ...string) (int64, error) {
	return qu.q.retryDead(ctx, ids...)
}

func (q *queue) retryDead(ctx context.Context, ids ...string) (int64, error) {
	now := q.now().UnixMilli()
	query := `UPDATE tegel_job_items SET state = 'pending', attempts = 0, run_at_ms = $1, updated_ms = $1, last_error = ''
WHERE queue = $2 AND state = 'dead'` + noWaitingTwin
	if len(ids) == 0 {
		res, err := q.db.ExecContext(ctx, q.sql(query+noNewerDeadTwin), now, q.name)
		if err != nil {
			return 0, fmt.Errorf("jobs: queue %s: %w", q.name, err)
		}
		return res.RowsAffected()
	}
	var total int64
	for _, id := range ids {
		res, err := q.db.ExecContext(ctx, q.sql(query+` AND id = $3`), now, q.name, id)
		if err != nil {
			return total, fmt.Errorf("jobs: queue %s: %w", q.name, err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}

// Stats counts the queue's items.
func (qu *Queue[T]) Stats(ctx context.Context) (QueueStats, error) { return qu.q.stats(ctx) }

func (q *queue) stats(ctx context.Context) (QueueStats, error) {
	rows, err := q.db.QueryContext(ctx, q.sql(`SELECT state, COUNT(*) FROM tegel_job_items WHERE queue = $1 GROUP BY state`), q.name)
	if err != nil {
		return QueueStats{}, fmt.Errorf("jobs: queue %s: %w", q.name, err)
	}
	defer func() { _ = rows.Close() }()
	var s QueueStats
	for rows.Next() {
		var state string
		var n int
		if err := rows.Scan(&state, &n); err != nil {
			return QueueStats{}, err
		}
		switch state {
		case "pending":
			s.Pending = n
		case "done":
			s.Done = n
		case "dead":
			s.Dead = n
		}
	}
	return s, rows.Err()
}

// Prune deletes done and dead items older than the retention and returns
// how many. Workers run it every 10 minutes.
func (qu *Queue[T]) Prune(ctx context.Context) (int64, error) { return qu.q.prune(ctx) }

func (q *queue) prune(ctx context.Context) (int64, error) {
	res, err := q.db.ExecContext(ctx, q.sql(`DELETE FROM tegel_job_items WHERE queue = $1 AND state IN ('done', 'dead') AND updated_ms < $2`),
		q.name, q.now().Add(-q.cfg.retention).UnixMilli())
	if err != nil {
		return 0, fmt.Errorf("jobs: queue %s: %w", q.name, err)
	}
	return res.RowsAffected()
}

func (q *queue) cleanup(ctx context.Context) {
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if _, err := q.prune(ctx); err != nil {
				q.log.WarnContext(ctx, "pruning queue", "err", err)
			}
		}
	}
}

// lockFor is how long a claim holds an item: the attempt's timeout plus a
// grace period for finishing up.
func (q *queue) lockFor() time.Duration { return q.cfg.timeout + min(q.cfg.timeout, time.Minute) }

// claim takes up to n due items for token.
func (q *queue) claim(ctx context.Context, token string, n int) ([]rawItem, error) {
	now := time.Now()
	query := `UPDATE tegel_job_items SET locked_until_ms = $1, locked_by = $2, attempts = attempts + 1, updated_ms = $3
WHERE id IN (SELECT id FROM tegel_job_items
	WHERE queue = $4 AND state = 'pending' AND run_at_ms <= $3 AND locked_until_ms <= $3
	ORDER BY run_at_ms LIMIT $5`
	if q.db.Dialect() == db.Postgres {
		// Replicas skip each other's rows instead of waiting on them.
		query += ` FOR UPDATE SKIP LOCKED`
	}
	// SQLite runs the statement as one write transaction, which is the
	// claim's lock.
	query += `)
RETURNING id, tenant_id, args, attempts, created_ms`
	rows, err := q.db.QueryContext(ctx, q.sql(query), now.Add(q.lockFor()).UnixMilli(), token, now.UnixMilli(), q.name, n)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var items []rawItem
	for rows.Next() {
		var it rawItem
		var args string
		if err := rows.Scan(&it.id, &it.tenant, &args, &it.attempts, &it.created); err != nil {
			return nil, err
		}
		it.args = []byte(args)
		items = append(items, it)
	}
	return items, rows.Err()
}

func (q *queue) dispatch(ctx context.Context) {
	slots := make(chan struct{}, q.cfg.concurrency)
	freed := make(chan struct{}, 1)
	ticker := time.NewTicker(q.cfg.poll)
	defer ticker.Stop()
	for {
		if free := cap(slots) - len(slots); free > 0 {
			token := newRunID()
			items, err := q.claim(ctx, token, free)
			if err != nil && ctx.Err() == nil {
				q.log.ErrorContext(ctx, "claiming items", "err", err)
			}
			for _, it := range items {
				slots <- struct{}{}
				q.wg.Go(func() {
					defer func() {
						<-slots
						select {
						case freed <- struct{}{}:
						default:
						}
					}()
					q.process(ctx, token, it)
				})
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-q.wake:
		case <-freed:
		}
	}
}

func (q *queue) process(base context.Context, token string, it rawItem) {
	log := q.log.With("item", it.id, "attempt", it.attempts)
	finish := context.WithoutCancel(base)
	if q.cfg.maxAttempts > 0 && it.attempts > q.cfg.maxAttempts {
		// Claimed again after its worker died on the last attempt.
		q.settle(finish, log, token, it, permanent{errors.New("no attempts left")})
		return
	}
	if q.cfg.maxAge > 0 && it.attempts > 1 && q.now().Sub(time.UnixMilli(it.created)) > q.cfg.maxAge {
		// A retry past its max age: its worker died, so settle never
		// checked the age, or the queue fell behind.
		q.settle(finish, log, token, it, permanent{errors.New("older than max age")})
		return
	}
	ctx := base
	if it.tenant != "" && q.j.withTenant != nil {
		ctx = q.j.withTenant(ctx, it.tenant)
	}
	ctx, cancel := context.WithTimeout(ctx, q.cfg.timeout)
	start := time.Now()
	err := func() (err error) {
		defer func() {
			if v := recover(); v != nil {
				err = fmt.Errorf("panic: %v", v)
			}
		}()
		return q.handle(ctx, it)
	}()
	cancel()
	if err != nil && base.Err() != nil {
		// Shutting down: give the item back without counting the attempt.
		res, rerr := q.db.ExecContext(finish, q.sql(`UPDATE tegel_job_items SET attempts = attempts - 1, locked_until_ms = 0, locked_by = ''
WHERE id = $1 AND locked_by = $2`+noWaitingTwin), it.id, token)
		if rerr == nil {
			rerr = q.supersededIfUnchanged(finish, res, it.id, token)
		}
		if rerr != nil {
			log.WarnContext(finish, "releasing item", "err", rerr)
		}
		return
	}
	log = log.With("took", time.Since(start))
	q.settle(finish, log, token, it, err)
}

// settle records an attempt's outcome, if token still holds the item.
func (q *queue) settle(ctx context.Context, log *slog.Logger, token string, it rawItem, err error) {
	now := q.now()
	var res sql.Result
	var dbErr error
	switch err {
	case nil:
		log.DebugContext(ctx, "item done")
		res, dbErr = q.db.ExecContext(ctx, q.sql(`UPDATE tegel_job_items SET state = 'done', locked_until_ms = 0, locked_by = '', updated_ms = $1, last_error = ''
WHERE id = $2 AND locked_by = $3`), now.UnixMilli(), it.id, token)
	default:
		next := now.Add(q.backoff(it.attempts))
		dead := IsPermanent(err) ||
			(q.cfg.maxAttempts > 0 && it.attempts >= q.cfg.maxAttempts) ||
			(q.cfg.maxAge > 0 && next.Sub(time.UnixMilli(it.created)) > q.cfg.maxAge)
		msg := err.Error()
		if len(msg) > 2000 {
			msg = msg[:2000]
		}
		if dead {
			log.ErrorContext(ctx, "item dead", "err", err)
			res, dbErr = q.db.ExecContext(ctx, q.sql(`UPDATE tegel_job_items SET state = 'dead', locked_until_ms = 0, locked_by = '', updated_ms = $1, last_error = $2
WHERE id = $3 AND locked_by = $4`), now.UnixMilli(), msg, it.id, token)
			break
		}
		log.WarnContext(ctx, "item failed, retrying", "err", err, "next", next)
		res, dbErr = q.db.ExecContext(ctx, q.sql(`UPDATE tegel_job_items SET run_at_ms = $1, locked_until_ms = 0, locked_by = '', updated_ms = $2, last_error = $3
WHERE id = $4 AND locked_by = $5`+noWaitingTwin), next.UnixMilli(), now.UnixMilli(), msg, it.id, token)
		if dbErr == nil {
			if n, _ := res.RowsAffected(); n == 0 {
				// A newer item with the key is waiting: it covers this one.
				res, dbErr = q.supersede(ctx, it.id, token)
			}
		}
	}
	if dbErr != nil {
		log.ErrorContext(ctx, "recording item result", "err", dbErr)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		log.WarnContext(ctx, "item lock expired before it finished; another worker may have run it")
	}
}

// noWaitingTwin keeps an item from waiting again (a retry, a release at
// shutdown, a dead item retried) while a newer item with its key waits:
// the key's unique index allows one.
const noWaitingTwin = ` AND (dedup_key = '' OR NOT EXISTS (SELECT 1 FROM tegel_job_items w
WHERE w.queue = tegel_job_items.queue AND w.tenant_id = tegel_job_items.tenant_id AND w.dedup_key = tegel_job_items.dedup_key
AND w.state = 'pending' AND w.locked_by = '' AND w.id <> tegel_job_items.id))`

// noNewerDeadTwin keeps a bulk retry to the newest dead item per key: the
// key's unique index allows only one of them to wait again.
const noNewerDeadTwin = ` AND (dedup_key = '' OR NOT EXISTS (SELECT 1 FROM tegel_job_items d
WHERE d.queue = tegel_job_items.queue AND d.tenant_id = tegel_job_items.tenant_id AND d.dedup_key = tegel_job_items.dedup_key
AND d.state = 'dead' AND (d.created_ms > tegel_job_items.created_ms OR (d.created_ms = tegel_job_items.created_ms AND d.id > tegel_job_items.id))))`

// supersede settles an item that a newer waiting item with its key covers.
func (q *queue) supersede(ctx context.Context, id, token string) (sql.Result, error) {
	return q.db.ExecContext(ctx, q.sql(`UPDATE tegel_job_items SET state = 'done', locked_until_ms = 0, locked_by = '', updated_ms = $1, last_error = 'superseded by a newer item with its key'
WHERE id = $2 AND locked_by = $3`), q.now().UnixMilli(), id, token)
}

// supersededIfUnchanged supersedes id if res (a release) changed nothing.
func (q *queue) supersededIfUnchanged(ctx context.Context, res sql.Result, id, token string) error {
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}
	_, err := q.supersede(ctx, id, token)
	return err
}

// backoff is exponential from the minimum, capped, with jitter in its
// upper half.
func (q *queue) backoff(attempt int) time.Duration {
	d := q.cfg.backoffMin
	for i := 1; i < attempt && d < q.cfg.backoffMax; i++ {
		d *= 2
	}
	d = min(d, q.cfg.backoffMax)
	return d/2 + rand.N(d/2+1) //nolint:gosec // jitter, not security
}
