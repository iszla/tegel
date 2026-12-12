package mail_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/jobs"
	"github.com/iszla/tegel/modules/mail"
	"github.com/iszla/tegel/modules/mail/mailtest"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/tenant"
	"github.com/iszla/tegel/modules/tenant/tenanttest"
	"github.com/iszla/tegel/tegeltest"
)

type env struct {
	t    testing.TB
	db   *db.DB
	mail *mail.Mail
	out  *mailtest.Outbox
	now  atomic.Int64 // unix ms; 0: real time
}

func acme() context.Context { return tenant.With(context.Background(), "acme") }

func setup(t testing.TB, vars ...string) *env {
	t.Helper()
	app := tegeltest.New(t, tegeltest.WithEnv(append([]string{"TEGEL_MAIL_FROM=Acme <hello@acme.example>"}, vars...)...))
	return setupWith(t, app, sqlite.New(app, sqlite.WithPath(filepath.Join(t.TempDir(), "mail.db"))))
}

func setupWith(t testing.TB, app *core.App, d *db.DB, opts ...mail.Option) *env {
	t.Helper()
	e := &env{t: t, db: d, out: mailtest.New()}
	migrate.New(app, d, migrate.MustMerge(jobs.Migrations, mail.Migrations))
	files := fstest.MapFS{"acme/invoice.pdf": {Data: []byte("%PDF-1")}}
	e.mail = mail.New(app, d, jobs.New(app), append([]mail.Option{
		mail.WithSender(e.out), mail.WithAttachments(files),
		mail.WithQueueOptions(jobs.PollInterval(5*time.Millisecond), jobs.Backoff(time.Millisecond, 5*time.Millisecond)),
	}, opts...)...)
	mail.SetClock(e.mail, func() time.Time {
		if ms := e.now.Load(); ms != 0 {
			return time.UnixMilli(ms)
		}
		return time.Now()
	})
	tegeltest.Start(t, app)
	return e
}

func (e *env) send(ctx context.Context, m mail.Message) string {
	e.t.Helper()
	id, err := e.mail.Send(ctx, nil, m)
	if err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e *env) get(ctx context.Context, id string) mail.Entry {
	e.t.Helper()
	got, err := e.mail.Get(ctx, id)
	if err != nil {
		e.t.Fatal(err)
	}
	return got
}

func (e *env) waitFor(ctx context.Context, id string, want mail.Status) mail.Entry {
	e.t.Helper()
	var got mail.Entry
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(3 * time.Millisecond) {
		if got = e.get(ctx, id); got.Status == want {
			return got
		}
	}
	e.t.Fatalf("still %s (%s), want %s", got.Status, got.Error, want)
	return got
}

func hello() mail.Message {
	return mail.Message{To: []mail.Address{{Name: "Åsa Ek", Email: "asa@customer.example"}}, Subject: "Hej Åsa", Text: "Välkommen", HTML: "<p>Välkommen</p>", Ref: "customer:1"}
}

func TestSendsAndLogs(t *testing.T) {
	e := setup(t)
	ctx := acme()
	m := hello()
	m.Attachments = []mail.Attachment{{Name: "Faktura 1.pdf", File: "acme/invoice.pdf"}}
	id := e.send(ctx, m)
	got := e.waitFor(ctx, id, mail.Sent)
	if got.Subject != "Hej Åsa" || got.Ref != "customer:1" || got.Attempts != 1 || got.SentAt.IsZero() || len(got.To) != 1 || got.To[0] != "asa@customer.example" {
		t.Fatalf("log %+v", got)
	}
	sent := e.out.Messages()
	if len(sent) != 1 {
		t.Fatalf("%d sent", len(sent))
	}
	s := sent[0]
	if s.From.String() != `"Acme" <hello@acme.example>` || s.Text != "Välkommen" || !strings.HasSuffix(s.MessageID, "@acme.example") || string(s.Files[0].Data) != "%PDF-1" || s.Files[0].Name != "Faktura 1.pdf" {
		t.Fatalf("sent %+v", s)
	}
}

func TestARolledBackChangeSendsNothing(t *testing.T) {
	e := setup(t)
	ctx := acme()
	boom := errors.New("boom")
	err := e.db.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := e.mail.Send(ctx, tx, hello()); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatal(err)
	}
	e.waitFor(ctx, e.send(ctx, hello()), mail.Sent)
	if n := len(e.out.Messages()); n != 1 {
		t.Fatalf("%d sent", n)
	}
}

func TestRetriesKeepTheMessageID(t *testing.T) {
	e := setup(t)
	ctx := acme()
	e.out.Fail(2, errors.New("421 try later"))
	got := e.waitFor(ctx, e.send(ctx, hello()), mail.Sent)
	if got.Attempts != 3 || got.Error != "" {
		t.Fatalf("%+v", got)
	}
	tried := e.out.Attempts()
	if len(tried) != 3 || tried[0].MessageID != tried[2].MessageID {
		t.Fatalf("%d attempts", len(tried))
	}
}

func TestARefusedMessageFailsAtOnceAndCanBeSentAgain(t *testing.T) {
	e := setup(t)
	ctx := acme()
	e.out.Fail(1, mail.Permanent(errors.New("550 no such user")))
	id := e.send(ctx, hello())
	got := e.waitFor(ctx, id, mail.Failed)
	if got.Attempts != 1 || !strings.Contains(got.Error, "no such user") {
		t.Fatalf("%+v", got)
	}
	if err := e.mail.Retry(ctx, id); err != nil {
		t.Fatal(err)
	}
	e.waitFor(ctx, id, mail.Sent)
	if err := e.mail.Retry(ctx, id); !errors.Is(err, mail.ErrNotFailed) {
		t.Fatalf("retried a sent message: %v", err)
	}
}

func TestGivesUpAfterRetryFor(t *testing.T) {
	e := setup(t, "TEGEL_MAIL_RETRY_FOR=1h")
	ctx := acme()
	e.out.Fail(1000, errors.New("down"))
	id := e.send(ctx, hello())
	for e.get(ctx, id).Attempts == 0 {
		time.Sleep(time.Millisecond)
	}
	e.now.Store(time.Now().Add(61 * time.Minute).UnixMilli())
	if got := e.waitFor(ctx, id, mail.Failed); got.Error != "down" {
		t.Fatalf("%+v", got)
	}
}

// The log keeps no content of what was sent: it may hold private links.
func TestContentIsDroppedOnceSent(t *testing.T) {
	e := setup(t)
	ctx := acme()
	m := hello()
	m.Text = "https://acme.example/secret-link"
	id := e.send(ctx, m)
	e.waitFor(ctx, id, mail.Sent)
	var content string
	if err := e.db.QueryRowContext(ctx, `SELECT content FROM tegel_mail_messages WHERE id = '`+id+`'`).Scan(&content); err != nil || content != "" {
		t.Fatalf("content %q, %v", content, err)
	}
}

func TestRefusesBadMessages(t *testing.T) {
	e := setup(t)
	for name, change := range map[string]func(*mail.Message){
		"no recipient":      func(m *mail.Message) { m.To = nil },
		"bad address":       func(m *mail.Message) { m.To[0].Email = "nobody" },
		"two addresses":     func(m *mail.Message) { m.To[0].Email = "a@x.example, b@x.example" },
		"header in address": func(m *mail.Message) { m.To[0].Email = "a@x.example\r\nBcc: b@x.example" },
		"header in name":    func(m *mail.Message) { m.To[0].Name = "A\r\nBcc: b@x.example" },
		"header in subject": func(m *mail.Message) { m.Subject = "Hi\nBcc: b@x.example" },
		"header in filename": func(m *mail.Message) {
			m.Attachments = []mail.Attachment{{Name: "a\r\nX: y", File: "acme/invoice.pdf"}}
		},
		"no subject":    func(m *mail.Message) { m.Subject = " " },
		"no content":    func(m *mail.Message) { m.Text, m.HTML = "", "" },
		"bad file name": func(m *mail.Message) { m.Attachments = []mail.Attachment{{Name: "x", File: "../etc/passwd"}} },
	} {
		m := hello()
		change(&m)
		if _, err := e.mail.Send(acme(), nil, m); !errors.Is(err, mail.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAMissingAttachmentFails(t *testing.T) {
	e := setup(t)
	m := hello()
	m.Attachments = []mail.Attachment{{Name: "x.pdf", File: "acme/gone.pdf"}}
	if got := e.waitFor(acme(), e.send(acme(), m), mail.Failed); !strings.Contains(got.Error, "x.pdf") {
		t.Fatalf("%+v", got)
	}
}

func TestAttachmentsHaveASizeLimit(t *testing.T) {
	e := setup(t, "TEGEL_MAIL_MAX_ATTACHMENTS=3")
	m := hello()
	m.Attachments = []mail.Attachment{{Name: "x.pdf", File: "acme/invoice.pdf"}}
	if got := e.waitFor(acme(), e.send(acme(), m), mail.Failed); !strings.Contains(got.Error, "too large") {
		t.Fatalf("%+v", got)
	}
}

// Without a server nothing is lost silently, and the caller's change stays.
func TestWithoutAServerMessagesFailVisibly(t *testing.T) {
	app := tegeltest.New(t)
	e := setupWith(t, app, sqlite.New(app, sqlite.WithPath(filepath.Join(t.TempDir(), "mail.db"))), mail.WithSender(nil))
	if e.mail.Configured() {
		t.Fatal("configured")
	}
	if got := e.waitFor(acme(), e.send(acme(), hello()), mail.Failed); !strings.Contains(got.Error, "mail.smtp.host") {
		t.Fatalf("%+v", got)
	}
}

func TestListFiltersAndKeepsTenantsApart(t *testing.T) {
	e := setup(t)
	a, b := tenanttest.A(context.Background()), tenanttest.B(context.Background())
	first := e.send(a, hello())
	other := hello()
	other.Ref = "customer:2"
	second := e.send(a, other)
	e.waitFor(a, first, mail.Sent)
	e.waitFor(a, second, mail.Sent)
	list := func(ctx context.Context, f mail.Filter) []mail.Entry {
		got, err := e.mail.List(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := list(a, mail.Filter{}); len(got) != 2 {
		t.Fatalf("%d entries", len(got))
	}
	if got := list(a, mail.Filter{Ref: "customer:2"}); len(got) != 1 || got[0].ID != second {
		t.Fatalf("by ref: %+v", got)
	}
	if got := list(a, mail.Filter{Status: mail.Failed}); len(got) != 0 {
		t.Fatalf("by status: %+v", got)
	}
	if got := list(b, mail.Filter{}); len(got) != 0 {
		t.Fatalf("other tenant: %+v", got)
	}
	if _, err := e.mail.Get(b, first); !errors.Is(err, mail.ErrNotFound) {
		t.Fatalf("other tenant's message: %v", err)
	}
	if err := e.mail.Retry(b, first); !errors.Is(err, mail.ErrNotFound) {
		t.Fatalf("other tenant's retry: %v", err)
	}
	tenanttest.Schema(t, e.db, "tegel_mail_messages")
}

// Mail about no tenant, such as a password reset, works too.
func TestWithoutATenant(t *testing.T) {
	e := setup(t)
	e.waitFor(context.Background(), e.send(context.Background(), hello()), mail.Sent)
}

func TestPruneKeepsWhatIsStillWaiting(t *testing.T) {
	e := setup(t)
	ctx := acme()
	sent := e.send(ctx, hello())
	e.waitFor(ctx, sent, mail.Sent)
	e.out.Fail(100000, errors.New("down"))
	waiting := e.send(ctx, hello())
	if n, err := e.mail.Prune(ctx); err != nil || n != 0 {
		t.Fatalf("too early: %d, %v", n, err)
	}
	if _, err := e.db.ExecContext(ctx, `UPDATE tegel_mail_messages SET created_ms = 1`); err != nil {
		t.Fatal(err)
	}
	if n, err := e.mail.Prune(ctx); err != nil || n != 1 {
		t.Fatalf("%d, %v", n, err)
	}
	e.get(ctx, waiting)
}
