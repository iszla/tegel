package mail

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	netmail "net/mail"
	"strings"
	"time"
)

// Address is a mailbox with an optional name.
type Address struct {
	Name  string `json:"name,omitempty"`
	Email string `json:"email"`
}

// String is the address as it appears in a header.
func (a Address) String() string {
	return (&netmail.Address{Name: a.Name, Address: a.Email}).String()
}

func (a Address) validate() error {
	p, err := netmail.ParseAddress(a.Email)
	if err != nil || p.Address != a.Email || hasNewline(a.Email) {
		return fmt.Errorf("address %q", a.Email)
	}
	if hasNewline(a.Name) {
		return fmt.Errorf("name %q", a.Name)
	}
	return nil
}

// ParseAddress reads "Name <mailbox>" or a bare mailbox.
func ParseAddress(s string) (Address, error) {
	p, err := netmail.ParseAddress(s)
	if err != nil {
		return Address{}, fmt.Errorf("%w: address %q", ErrInvalid, s)
	}
	return Address{Name: p.Name, Email: p.Address}, nil
}

// Attachment is a file sent along. It is opened when the message is sent,
// so it must stay in place until then.
type Attachment struct {
	// Name is what the recipient sees.
	Name string `json:"name"`
	// File is the path in the file system given with WithAttachments.
	File string `json:"file"`
}

// Message is what Send takes. Text or HTML is required; give both so every
// mail program can show it.
type Message struct {
	// From replaces the configured sender. The server must be allowed to
	// send for its domain.
	From       *Address  `json:"from,omitempty"`
	ReplyTo    *Address  `json:"reply_to,omitempty"`
	To         []Address `json:"to"`
	Cc         []Address `json:"cc,omitempty"`
	Bcc        []Address `json:"bcc,omitempty"`
	Subject    string    `json:"-"`
	Text, HTML string

	Attachments []Attachment `json:"attachments,omitempty"`
	// Ref is what the message is about ("invoice:42"), for List.
	Ref string `json:"-"`
}

// maxRecipients keeps this to mail between people; mass mailings need
// unsubscribing and bounce handling, which this module doesn't have.
const maxRecipients = 50

func hasNewline(s string) bool { return strings.ContainsAny(s, "\r\n\x00") }

func (m Message) recipients() []Address {
	out := make([]Address, 0, len(m.To)+len(m.Cc)+len(m.Bcc))
	return append(append(append(out, m.To...), m.Cc...), m.Bcc...)
}

func (m Message) validate() error {
	all := m.recipients()
	if m.From != nil {
		all = append(all, *m.From)
	}
	if m.ReplyTo != nil {
		all = append(all, *m.ReplyTo)
	}
	for _, a := range all {
		if err := a.validate(); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalid, err)
		}
	}
	switch {
	case len(m.To) == 0:
		return fmt.Errorf("%w: no recipient", ErrInvalid)
	case len(m.recipients()) > maxRecipients:
		return fmt.Errorf("%w: more than %d recipients", ErrInvalid, maxRecipients)
	case strings.TrimSpace(m.Subject) == "" || hasNewline(m.Subject):
		return fmt.Errorf("%w: subject %q", ErrInvalid, m.Subject)
	case m.Text == "" && m.HTML == "":
		return fmt.Errorf("%w: no content", ErrInvalid)
	}
	for _, a := range m.Attachments {
		if strings.TrimSpace(a.Name) == "" || hasNewline(a.Name) || !fs.ValidPath(a.File) || a.File == "." {
			return fmt.Errorf("%w: attachment %q (%q)", ErrInvalid, a.Name, a.File)
		}
	}
	return nil
}

// File is an attachment as a Sender gets it.
type File struct {
	Name string
	Data []byte
}

// Outgoing is a message ready to be sent.
type Outgoing struct {
	From        Address
	ReplyTo     *Address
	To, Cc, Bcc []Address
	Subject     string
	Text, HTML  string
	Files       []File
	// MessageID (without angle brackets) and Date stay the same on every
	// attempt, so receivers can recognise a repeat.
	MessageID string
	Date      time.Time
}

// Sender hands a message to a mail server or provider. Return an error
// marked with Permanent when trying again can't help; others are retried.
type Sender interface {
	Send(ctx context.Context, m Outgoing) error
}

type permanent struct{ error }

func (p permanent) Unwrap() error { return p.error }

// Permanent marks an error that trying again can't fix.
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return permanent{err}
}

func isPermanent(err error) bool {
	var p permanent
	return errors.As(err, &p)
}
