package mail_test

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/jobs"
	"github.com/iszla/tegel/modules/mail"
	"github.com/iszla/tegel/tegeltest"
)

// server is an SMTP server that answers from a script.
type server struct {
	addr string
	mu   sync.Mutex
	got  []string // what DATA carried
	// rcpt answers RCPT TO; hangUp drops the connection after accepting.
	rcpt   string
	hangUp bool
}

func newServer(t *testing.T) *server {
	t.Helper()
	l, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	s := &server{addr: l.Addr().String(), rcpt: "250 ok"}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go s.serve(c)
		}
	}()
	return s
}

func (s *server) serve(c net.Conn) {
	defer func() { _ = c.Close() }()
	r := bufio.NewReader(c)
	say := func(line string) { _, _ = fmt.Fprintf(c, "%s\r\n", line) }
	say("220 test")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		switch cmd := strings.ToUpper(strings.TrimSpace(line)); {
		case strings.HasPrefix(cmd, "EHLO"):
			say("250-test")
			say("250 8BITMIME")
		case strings.HasPrefix(cmd, "RCPT"):
			s.mu.Lock()
			answer := s.rcpt
			s.mu.Unlock()
			say(answer)
		case cmd == "DATA":
			say("354 go on")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				b.WriteString(l)
			}
			s.mu.Lock()
			s.got = append(s.got, b.String())
			s.mu.Unlock()
			say("250 accepted")
			if s.hangUp {
				return
			}
		case cmd == "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

func (s *server) messages() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.got...)
}

func smtpEnv(addr string) []string {
	host, port, _ := net.SplitHostPort(addr)
	return []string{"TEGEL_MAIL_FROM=Acme <hello@acme.example>", "TEGEL_MAIL_SMTP_HOST=" + host, "TEGEL_MAIL_SMTP_PORT=" + port, "TEGEL_MAIL_SMTP_TLS=none"}
}

// overSMTP uses the built-in sender against addr.
func overSMTP(t *testing.T, vars []string) *env {
	t.Helper()
	app := tegeltest.New(t, tegeltest.WithEnv(vars...))
	return setupWith(t, app, sqlite.New(app, sqlite.WithPath(filepath.Join(t.TempDir(), "mail.db"))), mail.WithSender(nil))
}

func TestSMTP(t *testing.T) {
	s := newServer(t)
	e := overSMTP(t, smtpEnv(s.addr))
	m := hello()
	m.ReplyTo = &mail.Address{Email: "staff@acme.example"}
	m.Attachments = []mail.Attachment{{Name: "Faktura.pdf", File: "acme/invoice.pdf"}}
	e.waitFor(acme(), e.send(acme(), m), mail.Sent)
	got := s.messages()
	if len(got) != 1 {
		t.Fatalf("%d messages", len(got))
	}
	for _, want := range []string{"From: \"Acme\" <hello@acme.example>", "Reply-To: <staff@acme.example>", "Message-ID: <", "text/plain", "text/html", "Faktura.pdf", "Auto-Submitted: auto-generated"} {
		if !strings.Contains(got[0], want) {
			t.Errorf("no %q in\n%s", want, got[0])
		}
	}
}

// The server has the message: an error after that must not send it twice.
func TestAConnectionLostAfterAcceptanceCountsAsSent(t *testing.T) {
	s := newServer(t)
	s.hangUp = true
	e := overSMTP(t, smtpEnv(s.addr))
	if got := e.waitFor(acme(), e.send(acme(), hello()), mail.Sent); got.Attempts != 1 || len(s.messages()) != 1 {
		t.Fatalf("%d attempts, %d messages", got.Attempts, len(s.messages()))
	}
}

func TestSMTPErrors(t *testing.T) {
	s := newServer(t)
	s.rcpt = "550 no such user"
	e := overSMTP(t, smtpEnv(s.addr))
	if got := e.waitFor(acme(), e.send(acme(), hello()), mail.Failed); got.Attempts != 1 || !strings.Contains(got.Error, "no such user") {
		t.Fatalf("%+v", got)
	}
	s.mu.Lock()
	s.rcpt = "451 busy"
	s.mu.Unlock()
	id := e.send(acme(), hello())
	for e.get(acme(), id).Attempts < 2 { // retried
		time.Sleep(time.Millisecond)
	}
	s.mu.Lock()
	s.rcpt = "250 ok"
	s.mu.Unlock()
	e.waitFor(acme(), id, mail.Sent)
}

func TestConfigErrors(t *testing.T) {
	for name, tc := range map[string]struct{ vars, want string }{
		"password in the clear": {"TEGEL_MAIL_FROM=a@x.example TEGEL_MAIL_SMTP_HOST=x.example TEGEL_MAIL_SMTP_TLS=none TEGEL_MAIL_SMTP_USERNAME=u TEGEL_MAIL_SMTP_PASSWORD=p", "unencrypted"},
		"no from":               {"TEGEL_MAIL_SMTP_HOST=x.example", "from"},
		"bad from":              {"TEGEL_MAIL_FROM=nobody TEGEL_MAIL_SMTP_HOST=x.example", "from"},
		"bad tls":               {"TEGEL_MAIL_FROM=a@x.example TEGEL_MAIL_SMTP_TLS=maybe", "tls"},
	} {
		app := tegeltest.New(t, tegeltest.WithEnv(strings.Fields(tc.vars)...), tegeltest.WithCoreOptions(core.WithArgs([]string{"config"})))
		d := sqlite.New(app, sqlite.WithPath(filepath.Join(t.TempDir(), "mail.db")))
		mail.New(app, d, jobs.New(app))
		if err := app.Err(); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// By default a server that can't encrypt gets nothing.
func TestRefusesToSendInTheClear(t *testing.T) {
	s := newServer(t)
	e := overSMTP(t, append(smtpEnv(s.addr), "TEGEL_MAIL_SMTP_TLS=starttls"))
	id := e.send(acme(), hello())
	for e.get(acme(), id).Attempts == 0 {
		time.Sleep(time.Millisecond)
	}
	if got := e.get(acme(), id); got.Status != mail.Queued || !strings.Contains(strings.ToUpper(got.Error), "STARTTLS") || len(s.messages()) != 0 {
		t.Fatalf("%+v, %d messages", got, len(s.messages()))
	}
}

func TestTheTestCommand(t *testing.T) {
	s := newServer(t)
	var out strings.Builder
	app := tegeltest.New(t, tegeltest.WithEnv(smtpEnv(s.addr)...), tegeltest.WithCoreOptions(core.WithArgs([]string{"mail", "test", "me@acme.example"}), core.WithStdout(&out)))
	mail.New(app, sqlite.New(app, sqlite.WithPath(filepath.Join(t.TempDir(), "mail.db"))), jobs.New(app))
	if err := app.RunContext(context.Background()); err != nil || len(s.messages()) != 1 || !strings.Contains(out.String(), "sent to me@acme.example") {
		t.Fatalf("%v, %d messages, %q", err, len(s.messages()), out.String())
	}
}
