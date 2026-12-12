package mail

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Status is how far a message has come.
type Status string

// Statuses of a message.
const (
	Queued Status = "queued" // waiting, or between attempts
	Sent   Status = "sent"   // the mail server took it
	Failed Status = "failed" // given up; see Retry
)

// Entry is a message in the log, without its content.
type Entry struct {
	ID, Ref, Subject string
	// To are the addresses of all recipients, copies included.
	To       []string
	Status   Status
	Attempts int
	Error    string // of the last attempt
	Created  time.Time
	SentAt   time.Time // zero until sent
}

// Filter selects messages, newest first.
type Filter struct {
	Ref    string
	Status Status
	// Limit defaults to 50, at most 200.
	Limit int
}

const columns = `id, ref, recipients, subject, status, attempts, last_error, created_ms, sent_ms`

func scan(row interface{ Scan(...any) error }) (Entry, error) {
	var e Entry
	var to, status string
	var created, sent int64
	if err := row.Scan(&e.ID, &e.Ref, &to, &e.Subject, &status, &e.Attempts, &e.Error, &created, &sent); err != nil {
		return Entry{}, err
	}
	if err := json.Unmarshal([]byte(to), &e.To); err != nil {
		return Entry{}, err
	}
	e.Status, e.Created = Status(status), time.UnixMilli(created).UTC()
	if sent != 0 {
		e.SentAt = time.UnixMilli(sent).UTC()
	}
	return e, nil
}

// Get returns one message in the tenant of ctx.
func (m *Mail) Get(ctx context.Context, id string) (Entry, error) {
	e, err := scan(m.db.QueryRowContext(ctx, m.q(`SELECT `+columns+` FROM tegel_mail_messages WHERE tenant_id = $1 AND id = $2`), tenantOf(ctx), id))
	if errors.Is(err, sql.ErrNoRows) {
		return Entry{}, ErrNotFound
	}
	if err != nil {
		return Entry{}, fmt.Errorf("mail: %w", err)
	}
	return e, nil
}

// List returns messages in the tenant of ctx, newest first.
func (m *Mail) List(ctx context.Context, f Filter) ([]Entry, error) {
	if f.Limit <= 0 {
		f.Limit = 50
	}
	rows, err := m.db.QueryContext(ctx, m.q(`SELECT `+columns+` FROM tegel_mail_messages
WHERE tenant_id = $1 AND ($2 = '' OR ref = $2) AND ($3 = '' OR status = $3) ORDER BY created_ms DESC, id DESC LIMIT $4`),
		tenantOf(ctx), f.Ref, string(f.Status), min(f.Limit, 200))
	if err != nil {
		return nil, fmt.Errorf("mail: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Entry
	for rows.Next() {
		e, err := scan(rows)
		if err != nil {
			return nil, fmt.Errorf("mail: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// Prune deletes sent and failed messages older than the retention, in all
// tenants, and returns how many. It runs hourly.
func (m *Mail) Prune(ctx context.Context) (int64, error) {
	res, err := m.db.ExecContext(ctx, m.q(`DELETE FROM tegel_mail_messages WHERE created_ms < $1 AND status <> $2`),
		m.now().Add(-m.cfg.Retention).UnixMilli(), string(Queued))
	if err != nil {
		return 0, fmt.Errorf("mail: %w", err)
	}
	return res.RowsAffected()
}
