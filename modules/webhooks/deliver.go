package webhooks

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/iszla/tegel/modules/httpclient"
	"github.com/iszla/tegel/modules/jobs"
	"github.com/iszla/tegel/modules/tenant"
	"github.com/iszla/tegel/modules/webhooks/signature"
)

// errHeld keeps a delivery to a subscription disabled for failing in the
// queue, so it is sent if the subscription is enabled within retry_for.
var errHeld = errors.New("subscription disabled after failing; held until it is enabled")

// errBlocked is what the attempt log says about a destination the client
// refuses to dial (a private or loopback address).
var errBlocked = errors.New("destination address not allowed")

// Outcomes of an attempt.
const (
	Succeeded = "succeeded"
	Failed    = "failed"
	// Dropped means nothing was sent: the owner lost access, or the
	// subscription is disabled.
	Dropped = "dropped"
)

// Attempt is one try at a delivery, as logged.
type Attempt struct {
	ID, DeliveryID, SubscriptionID, Event string
	Attempt                               int // 1 for the first
	Status                                string
	ResponseCode                          int // 0 without a response
	Latency                               time.Duration
	Response                              string // the start of the response body
	Error                                 string
	At                                    time.Time
}

// AttemptFilter selects attempts, newest first.
type AttemptFilter struct {
	Subscription, Delivery string
	// Limit defaults to 50, at most 200.
	Limit int
}

// Delivery is one event for one subscription, with the payload sent on
// every attempt.
type Delivery struct {
	ID, SubscriptionID, Event, Scope string
	Sequence                         int64
	Payload                          json.RawMessage
	Created                          time.Time
}

type envelope struct {
	ID        string    `json:"id"`
	Type      string    `json:"type"`
	Timestamp time.Time `json:"timestamp"`
	Sequence  int64     `json:"sequence"`
	Data      any       `json:"data"`
}

type deliverArgs struct {
	Tenant   string `json:"tenant"`
	Delivery string `json:"delivery"`
}

// responseLimit is how much of a response body the attempt log keeps.
const responseLimit = 1024

// Emit enqueues ev for every enabled subscription in the tenant of ctx
// whose filter matches and whose owner may see ev.Scope, inside tx, the
// caller's transaction: a rolled-back change sends nothing. build makes
// each owner's payload; like the access check, it must read through tx
// (from its closure), never the pool.
func (w *Webhooks) Emit(ctx context.Context, tx *sql.Tx, ev Event, build Builder) error {
	if ev.Name == "" || ev.Scope == "" || build == nil {
		return fmt.Errorf("%w: an event needs a name, a scope and a builder", ErrInvalid)
	}
	tenantID := tenant.From(ctx)
	type sub struct{ id, owner string }
	var subs []sub
	rows, err := tx.QueryContext(ctx, w.q(`SELECT id, events, owner FROM tegel_webhook_subscriptions
WHERE tenant_id = $1 AND enabled = 1 ORDER BY created_ms, id`), tenantID)
	if err != nil {
		return fmt.Errorf("webhooks: %w", err)
	}
	for rows.Next() {
		var s sub
		var events string
		if err := rows.Scan(&s.id, &events, &s.owner); err != nil {
			_ = rows.Close()
			return fmt.Errorf("webhooks: %w", err)
		}
		if matches(strings.Fields(events), ev.Name) {
			subs = append(subs, s)
		}
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("webhooks: %w", err)
	}
	now := w.now()
	for _, s := range subs {
		ok, err := w.access(ctx, tx, s.owner, ev.Scope)
		if err != nil {
			return fmt.Errorf("webhooks: checking access: %w", err)
		}
		if !ok {
			continue
		}
		data, err := build(ctx, s.owner)
		if err != nil {
			return fmt.Errorf("webhooks: building payload: %w", err)
		}
		if data == nil {
			continue
		}
		id := newID("msg_")
		payload, err := json.Marshal(envelope{ID: id, Type: ev.Name, Timestamp: now.UTC(), Sequence: ev.Sequence, Data: data})
		if err != nil {
			return fmt.Errorf("webhooks: encoding payload: %w", err)
		}
		if _, err := tx.ExecContext(ctx, w.q(`INSERT INTO tegel_webhook_deliveries
	(tenant_id, id, subscription_id, event, scope, sequence, payload, created_ms) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`),
			tenantID, id, s.id, ev.Name, ev.Scope, ev.Sequence, string(payload), now.UnixMilli()); err != nil {
			return fmt.Errorf("webhooks: %w", err)
		}
		if _, err := w.queue.Enqueue(ctx, tx, deliverArgs{Tenant: tenantID, Delivery: id}); err != nil {
			return err
		}
	}
	return nil
}

// Redeliver sends a delivery again, with the same id and payload. Access
// is checked again first.
func (w *Webhooks) Redeliver(ctx context.Context, id string) error {
	if _, err := w.Delivery(ctx, id); err != nil {
		return err
	}
	_, err := w.queue.Enqueue(ctx, nil, deliverArgs{Tenant: tenant.From(ctx), Delivery: id})
	return err
}

// Delivery returns a delivery of the tenant of ctx.
func (w *Webhooks) Delivery(ctx context.Context, id string) (Delivery, error) {
	d := Delivery{ID: id}
	var payload string
	var created int64
	err := w.db.QueryRowContext(ctx, w.q(`SELECT subscription_id, event, scope, sequence, payload, created_ms FROM tegel_webhook_deliveries
WHERE tenant_id = $1 AND id = $2`), tenant.From(ctx), id).Scan(&d.SubscriptionID, &d.Event, &d.Scope, &d.Sequence, &payload, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return Delivery{}, ErrNotFound
	}
	if err != nil {
		return Delivery{}, fmt.Errorf("webhooks: %w", err)
	}
	d.Payload, d.Created = json.RawMessage(payload), msTime(created)
	return d, nil
}

// Attempts lists attempts in the tenant of ctx, newest first.
func (w *Webhooks) Attempts(ctx context.Context, f AttemptFilter) ([]Attempt, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, 200)
	query := `SELECT id, delivery_id, subscription_id, event, attempt, status, response_code, latency_ms, response, error, created_ms
FROM tegel_webhook_attempts WHERE tenant_id = $1`
	args := []any{tenant.From(ctx)}
	if f.Subscription != "" {
		args = append(args, f.Subscription)
		query += ` AND subscription_id = $` + strconv.Itoa(len(args))
	}
	if f.Delivery != "" {
		args = append(args, f.Delivery)
		query += ` AND delivery_id = $` + strconv.Itoa(len(args))
	}
	query += ` ORDER BY created_ms DESC, attempt DESC, id DESC LIMIT ` + strconv.Itoa(limit)
	rows, err := w.db.QueryContext(ctx, w.q(query), args...)
	if err != nil {
		return nil, fmt.Errorf("webhooks: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Attempt{}
	for rows.Next() {
		var a Attempt
		var latency, created int64
		if err := rows.Scan(&a.ID, &a.DeliveryID, &a.SubscriptionID, &a.Event, &a.Attempt, &a.Status, &a.ResponseCode, &latency, &a.Response, &a.Error, &created); err != nil {
			return nil, fmt.Errorf("webhooks: %w", err)
		}
		a.Latency, a.At = time.Duration(latency)*time.Millisecond, msTime(created)
		out = append(out, a)
	}
	return out, rows.Err()
}

// Prune deletes deliveries and attempts older than the retention, in
// every tenant, and returns how many rows.
func (w *Webhooks) Prune(ctx context.Context) (int64, error) {
	cutoff := w.now().Add(-w.cfg.Retention).UnixMilli()
	var total int64
	for _, table := range []string{"tegel_webhook_attempts", "tegel_webhook_deliveries"} {
		res, err := w.db.ExecContext(ctx, w.q(`DELETE FROM `+table+` WHERE created_ms < $1`), cutoff)
		if err != nil {
			return total, fmt.Errorf("webhooks: %w", err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}

type target struct {
	event, scope, payload, url, owner, secret string
	subscription, disabledReason              string
	enabled                                   bool
	failingSince                              int64
}

// deliver is the queue's handler: one attempt at one delivery.
func (w *Webhooks) deliver(ctx context.Context, it jobs.Item[deliverArgs]) error {
	ctx = tenant.With(ctx, it.Args.Tenant)
	log := w.log.With("tenant", it.Args.Tenant, "delivery", it.Args.Delivery)
	var t target
	var enabled int
	err := w.db.QueryRowContext(ctx, w.q(`SELECT d.event, d.scope, d.payload, d.subscription_id, s.url, s.owner, s.secret, s.enabled, s.disabled_reason, s.failing_since_ms
FROM tegel_webhook_deliveries d JOIN tegel_webhook_subscriptions s ON s.tenant_id = d.tenant_id AND s.id = d.subscription_id
WHERE d.tenant_id = $1 AND d.id = $2`), it.Args.Tenant, it.Args.Delivery).
		Scan(&t.event, &t.scope, &t.payload, &t.subscription, &t.url, &t.owner, &t.secret, &enabled, &t.disabledReason, &t.failingSince)
	if errors.Is(err, sql.ErrNoRows) {
		log.InfoContext(ctx, "delivery or subscription gone, not sending")
		return nil
	}
	if err != nil {
		return err
	}
	t.enabled = enabled != 0
	if !t.enabled && t.disabledReason == ReasonFailing {
		// Not logged as an attempt: nothing was tried. The queue retries it
		// with backoff until it is enabled again or MaxAge (retry_for).
		return errHeld
	}
	attempt, err := w.nextAttempt(ctx, it.Args.Tenant, it.Args.Delivery)
	if err != nil {
		return err
	}
	rec := attemptRow{delivery: it.Args.Delivery, subscription: t.subscription, event: t.event, attempt: attempt}
	if !t.enabled {
		rec.status, rec.err = Dropped, "subscription disabled"
		log.InfoContext(ctx, "subscription disabled, dropping delivery")
		return w.record(ctx, rec)
	}
	ok, err := w.access(ctx, w.db, t.owner, t.scope)
	if err != nil {
		return fmt.Errorf("checking access: %w", err)
	}
	if !ok {
		rec.status, rec.err = Dropped, "owner no longer has access to "+t.scope
		log.WarnContext(ctx, "owner lost access, dropping delivery", "owner", t.owner, "scope", t.scope)
		return w.record(ctx, rec)
	}
	secret, err := w.keys.Open(t.secret, w.aad(it.Args.Tenant, t.subscription))
	if err != nil {
		return jobs.Permanent(fmt.Errorf("opening secret: %w", err))
	}
	previous, err := w.lastAttempt(ctx, it.Args.Tenant, t.subscription)
	if err != nil {
		return err
	}
	sendErr := w.send(ctx, &rec, t.url, it.Args.Delivery, string(secret), []byte(t.payload))
	if err := w.record(ctx, rec); err != nil {
		return err
	}
	if sendErr == nil {
		return w.succeeded(ctx, it.Args.Tenant, t.subscription)
	}
	if err := w.failed(ctx, it.Args.Tenant, t.subscription, previous); err != nil {
		return errors.Join(sendErr, err)
	}
	// Even when this failure disabled the subscription, the delivery stays
	// queued (held, see errHeld) so that enabling it again sends it.
	return sendErr
}

// lastAttempt is when the subscription's latest attempt that sent
// something was made, in unix ms; 0 without one.
func (w *Webhooks) lastAttempt(ctx context.Context, tenantID, sub string) (int64, error) {
	var ms int64
	if err := w.db.QueryRowContext(ctx, w.q(`SELECT COALESCE(MAX(created_ms), 0) FROM tegel_webhook_attempts
WHERE tenant_id = $1 AND subscription_id = $2 AND status <> $3`), tenantID, sub, Dropped).Scan(&ms); err != nil {
		return 0, fmt.Errorf("webhooks: %w", err)
	}
	return ms, nil
}

func (w *Webhooks) nextAttempt(ctx context.Context, tenantID, delivery string) (int, error) {
	var n int
	if err := w.db.QueryRowContext(ctx, w.q(`SELECT COUNT(*) FROM tegel_webhook_attempts WHERE tenant_id = $1 AND delivery_id = $2`),
		tenantID, delivery).Scan(&n); err != nil {
		return 0, err
	}
	return n + 1, nil
}

// send POSTs the payload and fills rec with the outcome.
func (w *Webhooks) send(ctx context.Context, rec *attemptRow, url, id, secret string, body []byte) error {
	ts := w.now()
	sig, err := signature.Sign(secret, id, ts, body)
	if err != nil {
		rec.status, rec.err = Failed, err.Error()
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		rec.status, rec.err = Failed, err.Error()
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(signature.HeaderID, id)
	req.Header.Set(signature.HeaderTimestamp, strconv.FormatInt(ts.Unix(), 10))
	req.Header.Set(signature.HeaderSignature, sig)
	start := time.Now()
	res, err := w.client.Do(req)
	rec.latency = time.Since(start)
	if errors.Is(err, httpclient.ErrBlocked) {
		// The error names the address the host resolved to: subscription
		// owners read the log, so keep the network's layout out of it. The
		// destination won't become public by retrying.
		rec.status, rec.err = Failed, errBlocked.Error()
		return jobs.Permanent(errBlocked)
	}
	if err != nil {
		rec.status, rec.err = Failed, err.Error()
		return err
	}
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(io.LimitReader(res.Body, responseLimit))
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
	rec.code, rec.response = res.StatusCode, text(b)
	if res.StatusCode < 200 || res.StatusCode > 299 {
		rec.status = Failed
		return fmt.Errorf("receiver answered %d", res.StatusCode)
	}
	rec.status = Succeeded
	return nil
}

// text makes a response body storable: valid UTF-8 without NULs.
func text(b []byte) string {
	if !utf8.Valid(b) {
		b = bytes.ToValidUTF8(b, []byte("?"))
	}
	return strings.ReplaceAll(string(b), "\x00", "")
}

type attemptRow struct {
	delivery, subscription, event string
	attempt                       int
	status                        string
	code                          int
	latency                       time.Duration
	response, err                 string
}

func (w *Webhooks) record(ctx context.Context, a attemptRow) error {
	if len(a.err) > responseLimit {
		a.err = a.err[:responseLimit]
	}
	_, err := w.db.ExecContext(ctx, w.q(`INSERT INTO tegel_webhook_attempts
	(tenant_id, id, delivery_id, subscription_id, event, attempt, status, response_code, latency_ms, response, error, created_ms)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`),
		tenant.From(ctx), newID("wha_"), a.delivery, a.subscription, a.event, a.attempt, a.status, a.code, a.latency.Milliseconds(),
		a.response, text([]byte(a.err)), w.now().UnixMilli())
	if err != nil {
		return fmt.Errorf("webhooks: logging attempt: %w", err)
	}
	return nil
}

func (w *Webhooks) succeeded(ctx context.Context, tenantID, sub string) error {
	_, err := w.db.ExecContext(ctx, w.q(`UPDATE tegel_webhook_subscriptions SET last_success_ms = $1, failing_since_ms = 0
WHERE tenant_id = $2 AND id = $3`), w.now().UnixMilli(), tenantID, sub)
	return err
}

// failed notes a failure, and disables the subscription when it has
// failed for disable_after without a success. previous is when the
// attempt before this one was made: after a quiet gap longer than
// retry_for, nothing shows the receiver was down in between, so the
// failure starts a new failing spell.
func (w *Webhooks) failed(ctx context.Context, tenantID, sub string, previous int64) error {
	now := w.now().UnixMilli()
	spell := ` AND failing_since_ms = 0`
	if previous < now-w.cfg.RetryFor.Milliseconds() {
		spell = ``
	}
	if _, err := w.db.ExecContext(ctx, w.q(`UPDATE tegel_webhook_subscriptions SET failing_since_ms = $1
WHERE tenant_id = $2 AND id = $3`+spell), now, tenantID, sub); err != nil {
		return err
	}
	res, err := w.db.ExecContext(ctx, w.q(`UPDATE tegel_webhook_subscriptions SET enabled = 0, disabled_reason = $1, updated_ms = $2
WHERE tenant_id = $3 AND id = $4 AND enabled = 1 AND failing_since_ms > 0 AND failing_since_ms <= $5`),
		ReasonFailing, now, tenantID, sub, now-w.cfg.DisableAfter.Milliseconds())
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err
	}
	s, err := w.Get(ctx, sub)
	if err != nil {
		return err
	}
	w.log.WarnContext(ctx, "subscription disabled after failing", "subscription", sub, "failing_since", s.FailingSince)
	for _, fn := range w.disabledHooks() {
		fn(ctx, s)
	}
	return nil
}
