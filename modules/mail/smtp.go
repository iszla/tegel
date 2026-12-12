package mail

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	netmail "net/mail"
	"time"

	gomail "github.com/wneessen/go-mail"
)

// How the connection to the SMTP server is encrypted.
const (
	TLSStart    = "starttls" // starts in the clear, must be upgraded
	TLSImplicit = "tls"
	TLSNone     = "none"
)

// SMTPConfig is the part mail.smtp of the configuration.
type SMTPConfig struct {
	Host string `config:"host"`
	// Port defaults to 587 with starttls, 465 with tls and 25 with none.
	Port     int           `config:"port"`
	Username string        `config:"username"`
	Password string        `config:"password" secret:"true"`
	TLS      string        `config:"tls"`
	Timeout  time.Duration `config:"timeout"`
}

func (c SMTPConfig) validate() error {
	switch {
	case c.TLS != TLSStart && c.TLS != TLSImplicit && c.TLS != TLSNone:
		return fmt.Errorf("mail: smtp.tls must be %s, %s or %s", TLSStart, TLSImplicit, TLSNone)
	case c.TLS == TLSNone && (c.Username != "" || c.Password != ""):
		return errors.New("mail: smtp.username and smtp.password would be sent unencrypted: use smtp.tls starttls or tls")
	case c.Port < 0 || c.Port > 65535:
		return errors.New("mail: smtp.port must be between 1 and 65535")
	case c.Timeout <= 0:
		return errors.New("mail: smtp.timeout must be positive")
	}
	return nil
}

type smtpSender struct {
	host string
	opts []gomail.Option
}

func newSMTP(c SMTPConfig) smtpSender {
	port, policy := 587, gomail.WithTLSPolicy(gomail.TLSMandatory)
	switch c.TLS {
	case TLSImplicit:
		port, policy = 465, gomail.WithSSL()
	case TLSNone:
		port, policy = 25, gomail.WithTLSPolicy(gomail.NoTLS)
	}
	if c.Port != 0 {
		port = c.Port
	}
	opts := []gomail.Option{policy, gomail.WithPort(port), gomail.WithTimeout(c.Timeout)}
	if c.Username != "" {
		opts = append(opts, gomail.WithSMTPAuth(gomail.SMTPAuthAutoDiscover), gomail.WithUsername(c.Username), gomail.WithPassword(c.Password))
	}
	return smtpSender{host: c.Host, opts: opts}
}

func (s smtpSender) Send(ctx context.Context, m Outgoing) error {
	c, err := gomail.NewClient(s.host, s.opts...)
	if err != nil {
		return Permanent(err)
	}
	msg, err := build(m)
	if err != nil {
		return Permanent(err)
	}
	err = c.DialAndSendWithContext(ctx, msg)
	// The server has it: an error while saying goodbye isn't a reason to
	// send it twice.
	if err == nil || msg.IsDelivered() {
		return nil
	}
	var se *gomail.SendError
	if errors.As(err, &se) && se.ErrorCode() >= 500 {
		return Permanent(err)
	}
	return err
}

func addresses(list []Address) []*netmail.Address {
	out := make([]*netmail.Address, len(list))
	for i, a := range list {
		out[i] = &netmail.Address{Name: a.Name, Address: a.Email}
	}
	return out
}

func build(m Outgoing) (*gomail.Msg, error) {
	msg := gomail.NewMsg(gomail.WithNoDefaultUserAgent())
	msg.FromMailAddress(addresses([]Address{m.From})[0])
	msg.ToMailAddress(addresses(m.To)...)
	if len(m.Cc) > 0 {
		msg.CcMailAddress(addresses(m.Cc)...)
	}
	if len(m.Bcc) > 0 {
		msg.BccMailAddress(addresses(m.Bcc)...)
	}
	if m.ReplyTo != nil {
		msg.ReplyToMailAddress(addresses([]Address{*m.ReplyTo})...)
	}
	msg.Subject(m.Subject)
	msg.SetMessageIDWithValue(m.MessageID)
	msg.SetDateWithValue(m.Date)
	// Keeps out-of-office programs from answering (RFC 3834).
	msg.SetGenHeader("Auto-Submitted", "auto-generated")
	if m.Text == "" {
		msg.SetBodyString(gomail.TypeTextHTML, m.HTML)
	} else {
		msg.SetBodyString(gomail.TypeTextPlain, m.Text)
		if m.HTML != "" {
			msg.AddAlternativeString(gomail.TypeTextHTML, m.HTML)
		}
	}
	for _, f := range m.Files {
		if err := msg.AttachReader(f.Name, bytes.NewReader(f.Data)); err != nil {
			return nil, fmt.Errorf("attachment %s: %w", f.Name, err)
		}
	}
	return msg, nil
}
