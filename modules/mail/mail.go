// Package mail sends email from a durable queue: queued in the caller's
// transaction, retried with backoff, and logged per tenant. SMTP is built
// in; other providers implement Sender. See ADR-0022.
package mail

import (
	"context"
	"crypto/rand"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/jobs"
	"github.com/iszla/tegel/modules/tenant"
)

// Errors returned by the package.
var (
	ErrInvalid   = errors.New("mail: invalid message")
	ErrNotFound  = errors.New("mail: message not found")
	ErrNotFailed = errors.New("mail: only a failed message can be sent again")
)

// Config is the section mail.
type Config struct {
	// From is the sender: "Acme <hello@acme.example>".
	From string     `config:"from"`
	SMTP SMTPConfig `config:"smtp"`
	// RetryFor is how long a message is tried.
	RetryFor time.Duration `config:"retry_for"`
	// Retention is how long the log keeps a message.
	Retention   time.Duration `config:"retention"`
	Concurrency int           `config:"concurrency"`
	// MaxAttachments is the most bytes of attachments in one message.
	MaxAttachments int64 `config:"max_attachments"`
}

// Validate checks the configuration.
func (c Config) Validate() error {
	var errs []error
	if c.From != "" {
		if _, err := ParseAddress(c.From); err != nil {
			errs = append(errs, fmt.Errorf("mail: from %q isn't an address", c.From))
		}
	} else if c.SMTP.Host != "" {
		errs = append(errs, errors.New("mail: from is required to send"))
	}
	if c.RetryFor <= 0 || c.Retention <= 0 || c.Concurrency < 1 || c.MaxAttachments < 1 {
		errs = append(errs, errors.New("mail: retry_for, retention, concurrency and max_attachments must be positive"))
	}
	return errors.Join(append(errs, c.SMTP.validate())...)
}

// Option configures New.
type Option func(*Mail)

// WithSender replaces SMTP (nil: use SMTP).
func WithSender(s Sender) Option { return func(m *Mail) { m.sender = s } }

// WithAttachments sets where Attachment.File is read from, such as a
// storage directory's FS.
func WithAttachments(fsys fs.FS) Option { return func(m *Mail) { m.files = fsys } }

// WithQueueOptions adds options to the queue, after the module's own.
func WithQueueOptions(opts ...jobs.QueueOption) Option {
	return func(m *Mail) { m.queueOpts = append(m.queueOpts, opts...) }
}

// QueueName is the jobs queue messages wait on.
const QueueName = "mail.send"

// maxBackoff is the longest wait between attempts.
const maxBackoff = 2 * time.Hour

// Migrations are the module's SQL (table tegel_mail_messages). The service
// applies them through its migrations/ folder; see modules/migrate.
//
//go:embed migrations/*.sql
var Migrations embed.FS

// Mail queues, sends and logs messages.
type Mail struct {
	db        *db.DB
	sender    Sender // nil: nothing configured
	files     fs.FS
	queue     *jobs.Queue[sendArgs]
	queueOpts []jobs.QueueOption
	cfg       Config
	from      Address
	log       *slog.Logger
	now       func() time.Time
	out       io.Writer
}

type sendArgs struct {
	Tenant string `json:"tenant"`
	ID     string `json:"id"`
}

// New sets up mail. Construct it after database and j. Its table comes
// from Migrations and is checked at start.
func New(app *core.App, database *db.DB, j *jobs.Jobs, opts ...Option) *Mail {
	m := &Mail{
		db: database, log: app.Logger("mail"), now: time.Now, out: app.Stdout(),
		cfg: Config{
			SMTP:     SMTPConfig{TLS: TLSStart, Timeout: 30 * time.Second},
			RetryFor: 24 * time.Hour, Retention: 90 * 24 * time.Hour, Concurrency: 2, MaxAttachments: 15 << 20,
		},
	}
	for _, o := range opts {
		o(m)
	}
	if app.Bind("mail", &m.cfg) != nil {
		return m
	}
	if m.cfg.From != "" {
		m.from, _ = ParseAddress(m.cfg.From) // checked by Validate
	}
	if m.sender == nil && m.cfg.SMTP.Host != "" {
		m.sender = newSMTP(m.cfg.SMTP)
	}
	app.Hook(core.Hook{Name: "mail", Start: m.start})
	m.queue = jobs.NewQueue(j, database, QueueName, m.deliver, append([]jobs.QueueOption{
		jobs.Concurrency(m.cfg.Concurrency), jobs.MaxAttempts(0),
		// deliver gives up itself, so the log says so. The queue must
		// allow the attempt on which it does.
		jobs.MaxAge(m.cfg.RetryFor + 2*maxBackoff),
		jobs.Backoff(time.Minute, maxBackoff), jobs.Timeout(5 * time.Minute),
	}, m.queueOpts...)...)
	j.Every("mail.prune", time.Hour, func(ctx context.Context) error {
		_, err := m.Prune(ctx)
		return err
	})
	app.Command(core.Command{Name: "mail", Usage: "mail test <address>: send a test message now", Run: m.command})
	return m
}

// Configured reports whether messages can be sent.
func (m *Mail) Configured() bool { return m.sender != nil }

var errNotConfigured = errors.New("no mail server: set mail.smtp.host and mail.from")

func (m *Mail) start(ctx context.Context) error {
	if !m.Configured() {
		m.log.WarnContext(ctx, "messages won't be sent", "reason", errNotConfigured.Error())
	}
	return m.db.CheckTables(ctx, "mail", map[string][]string{
		"tegel_mail_messages": {"tenant_id", "id", "ref", "recipients", "subject", "content", "status", "attempts", "last_error", "created_ms", "queued_ms", "sent_ms"},
	})
}

func (m *Mail) command(ctx context.Context, args []string) error {
	if len(args) != 2 || args[0] != "test" {
		return errors.New("usage: mail test <address>")
	}
	if !m.Configured() {
		return errNotConfigured
	}
	to, err := ParseAddress(args[1])
	if err != nil {
		return err
	}
	if err := m.sender.Send(ctx, Outgoing{
		From: m.from, To: []Address{to}, Subject: "Test message", Text: "Mail works.", MessageID: m.messageID(newID(), m.from), Date: m.now(),
	}); err != nil {
		return err
	}
	_, err = fmt.Fprintf(m.out, "sent to %s\n", to.Email)
	return err
}

var numbered = regexp.MustCompile(`\$(\d+)`)

// q adapts $n placeholders: SQLite takes ?n, which keeps the numbering.
func (m *Mail) q(query string) string {
	if m.db.Dialect() == db.Postgres {
		return query
	}
	return numbered.ReplaceAllString(query, "?$1")
}

func newID() string { return "mail_" + strings.ToLower(rand.Text()) }

func (m *Mail) messageID(id string, from Address) string {
	return id + from.Email[strings.LastIndex(from.Email, "@"):]
}

// tenantOf is the tenant of ctx, or "" for mail that belongs to none.
func tenantOf(ctx context.Context) string {
	id, _ := tenant.Lookup(ctx)
	return id
}

func withTenant(ctx context.Context, id string) context.Context {
	if id == "" {
		return ctx
	}
	return tenant.With(ctx, id)
}

// Send queues msg in tx, the caller's transaction, and returns its ID. A
// rolled-back change sends nothing. With tx nil it is queued at once.
// Without a mail server the message is logged as failed; that isn't an
// error, so it doesn't undo the caller's change.
func (m *Mail) Send(ctx context.Context, tx *sql.Tx, msg Message) (string, error) {
	if err := msg.validate(); err != nil {
		return "", err
	}
	if tx == nil {
		var id string
		err := m.db.Tx(ctx, func(tx *sql.Tx) (err error) {
			id, err = m.Send(ctx, tx, msg)
			return err
		})
		return id, err
	}
	content, err := json.Marshal(msg)
	if err != nil {
		return "", fmt.Errorf("mail: %w", err)
	}
	var emails []string
	for _, a := range msg.recipients() {
		emails = append(emails, a.Email)
	}
	recipients, err := json.Marshal(emails)
	if err != nil {
		return "", fmt.Errorf("mail: %w", err)
	}
	id, tenantID, now := newID(), tenantOf(ctx), m.now().UnixMilli()
	status, reason := Queued, ""
	if !m.Configured() {
		status, reason = Failed, errNotConfigured.Error()
		m.log.WarnContext(ctx, "message not sent", "message", id, "reason", reason)
	}
	if _, err := tx.ExecContext(ctx, m.q(`INSERT INTO tegel_mail_messages
	(tenant_id, id, ref, recipients, subject, content, status, attempts, last_error, created_ms, queued_ms, sent_ms)
VALUES ($1, $2, $3, $4, $5, $6, $7, 0, $8, $9, $9, 0)`),
		tenantID, id, msg.Ref, string(recipients), msg.Subject, string(content), string(status), reason, now); err != nil {
		return "", fmt.Errorf("mail: %w", err)
	}
	if status == Failed {
		return id, nil
	}
	if _, err := m.queue.Enqueue(ctx, tx, sendArgs{Tenant: tenantID, ID: id}); err != nil {
		return "", fmt.Errorf("mail: %w", err)
	}
	return id, nil
}

// Retry sends a failed message again.
func (m *Mail) Retry(ctx context.Context, id string) error {
	if !m.Configured() {
		return fmt.Errorf("mail: %w", errNotConfigured)
	}
	if _, err := m.Get(ctx, id); err != nil {
		return err
	}
	return m.db.Tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, m.q(`UPDATE tegel_mail_messages SET status = $1, queued_ms = $2, attempts = 0, last_error = ''
WHERE tenant_id = $3 AND id = $4 AND status = $5`), string(Queued), m.now().UnixMilli(), tenantOf(ctx), id, string(Failed))
		if err != nil {
			return fmt.Errorf("mail: %w", err)
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return errors.Join(err, ErrNotFailed)
		}
		_, err = m.queue.Enqueue(ctx, tx, sendArgs{Tenant: tenantOf(ctx), ID: id})
		return err
	})
}

// deliver is one attempt at a message.
func (m *Mail) deliver(ctx context.Context, it jobs.Item[sendArgs]) error {
	ctx = withTenant(ctx, it.Args.Tenant)
	tenantID, id := it.Args.Tenant, it.Args.ID
	var subject, content, status string
	var created, queued int64
	err := m.db.QueryRowContext(ctx, m.q(`SELECT subject, content, status, created_ms, queued_ms FROM tegel_mail_messages WHERE tenant_id = $1 AND id = $2`), tenantID, id).
		Scan(&subject, &content, &status, &created, &queued)
	if errors.Is(err, sql.ErrNoRows) {
		return jobs.Permanent(ErrNotFound)
	}
	if err != nil {
		return fmt.Errorf("mail: %w", err)
	}
	if Status(status) == Sent {
		return nil
	}
	sendErr := m.sendOnce(ctx, id, subject, content, time.UnixMilli(created))
	// The outcome must be recorded even when shutdown ended ctx: a sent
	// message that isn't recorded is sent again.
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if sendErr == nil {
		_, err := m.db.ExecContext(save, m.q(`UPDATE tegel_mail_messages SET status = $1, content = '', attempts = attempts + 1, last_error = '', sent_ms = $2
WHERE tenant_id = $3 AND id = $4`), string(Sent), m.now().UnixMilli(), tenantID, id)
		if err != nil {
			return fmt.Errorf("mail: recording %s as sent: %w", id, err)
		}
		return nil
	}
	final := isPermanent(sendErr) || m.now().Sub(time.UnixMilli(queued)) >= m.cfg.RetryFor
	next := Queued
	if final {
		next = Failed
		m.log.ErrorContext(ctx, "message not sent", "message", id, "err", sendErr)
	}
	if _, err := m.db.ExecContext(save, m.q(`UPDATE tegel_mail_messages SET status = $1, attempts = attempts + 1, last_error = $2
WHERE tenant_id = $3 AND id = $4`), string(next), strings.ToValidUTF8(sendErr.Error(), "?"), tenantID, id); err != nil {
		return fmt.Errorf("mail: %w", errors.Join(sendErr, err))
	}
	if final {
		return jobs.Permanent(sendErr)
	}
	return sendErr
}

func (m *Mail) sendOnce(ctx context.Context, id, subject, content string, created time.Time) error {
	if !m.Configured() {
		return Permanent(errNotConfigured)
	}
	var msg Message
	if err := json.Unmarshal([]byte(content), &msg); err != nil {
		return Permanent(fmt.Errorf("reading the stored message: %w", err))
	}
	out := Outgoing{
		From: m.from, ReplyTo: msg.ReplyTo, To: msg.To, Cc: msg.Cc, Bcc: msg.Bcc,
		Subject: subject, Text: msg.Text, HTML: msg.HTML, Date: created,
	}
	if msg.From != nil {
		out.From = *msg.From
	}
	if out.From.Email == "" {
		return Permanent(errors.New("no sender: set mail.from"))
	}
	out.MessageID = m.messageID(id, out.From)
	left := m.cfg.MaxAttachments
	for _, a := range msg.Attachments {
		data, err := m.read(a.File, left)
		if err != nil {
			err = fmt.Errorf("attachment %s: %w", a.Name, err)
			if errors.Is(err, fs.ErrNotExist) || errors.Is(err, errTooLarge) || m.files == nil {
				err = Permanent(err)
			}
			return err
		}
		left -= int64(len(data))
		out.Files = append(out.Files, File{Name: a.Name, Data: data})
	}
	return m.sender.Send(ctx, out)
}

var errTooLarge = errors.New("too large: raise mail.max_attachments, or send a link")

func (m *Mail) read(name string, limit int64) ([]byte, error) {
	if m.files == nil {
		return nil, errors.New("mail has no attachments: use mail.WithAttachments")
	}
	f, err := m.files.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err == nil && int64(len(data)) > limit {
		err = errTooLarge
	}
	return data, err
}
