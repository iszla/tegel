package crm

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/iszla/tegel/kits/crm/internal/customers"
	"github.com/iszla/tegel/kits/crm/internal/workspace"
	"github.com/iszla/tegel/modules/mail"
)

// Letter is an email to a customer.
type Letter struct {
	Customer, Deal string
	// Contact is the contact person it is to, if it is to one.
	Contact           string
	To, Subject, Text string
}

// SendEmail sends an email and puts it in the customer's timeline. Answers
// go to the address the sender has given in their settings, if any.
func (c *CRM) SendEmail(ctx context.Context, l Letter) (string, error) {
	if err := c.may(ctx, PermEdit); err != nil {
		return "", err
	}
	if !c.mail.Configured() {
		return "", workspace.Refuse(workspace.ErrConflict, "crm.no_mail")
	}
	to, err := mail.ParseAddress(strings.TrimSpace(l.To))
	if err != nil {
		return "", refuse("crm.email")
	}
	l.Subject, l.Text = strings.Join(strings.Fields(l.Subject), " "), strings.TrimSpace(l.Text)
	if l.Subject == "" || l.Text == "" {
		return "", refuse("crm.empty_email")
	}
	if utf8.RuneCountInString(l.Subject) > 200 || utf8.RuneCountInString(l.Text) > maxText {
		return "", refuse("crm.too_long", "Max", maxText)
	}
	if l.Customer, err = c.place(ctx, l.Customer, l.Deal); err != nil {
		return "", err
	}
	if l.Contact != "" {
		x, err := c.cust.Get(ctx, l.Customer)
		if err != nil {
			return "", err
		}
		i := slices.IndexFunc(x.Contacts, func(p customers.Contact) bool { return p.ID == l.Contact })
		if i < 0 {
			return "", workspace.ErrNotFound
		}
		to.Name = x.Contacts[i].Name
	}
	me, err := c.ws.Person(ctx, workspace.UserID(ctx))
	if err != nil {
		return "", err
	}
	id := newID("ent_")
	msg := mail.Message{To: []mail.Address{to}, Subject: l.Subject, Text: l.Text, Ref: "crm:" + id}
	if me.Email != "" {
		msg.ReplyTo = &mail.Address{Name: me.Name, Email: me.Email}
	}
	return id, c.db.Tx(ctx, func(tx *sql.Tx) error {
		message, err := c.mail.Send(ctx, tx, msg)
		if err != nil {
			return err
		}
		if err := c.insertEntry(ctx, tx, Entry{
			ID: id, Customer: l.Customer, Deal: l.Deal, Contact: l.Contact, Kind: Email, Text: l.Text, Author: workspace.UserID(ctx), At: c.now(),
			Data: map[string]string{"to": to.Email, "subject": l.Subject, "message": message},
		}); err != nil {
			return err
		}
		return c.tell(ctx, tx, "entry.changed", l.Customer, "activity.created", map[string]any{"id": id, "customer": l.Customer, "deal": l.Deal, "kind": Email, "text": l.Subject})
	})
}

// RetryEmail sends an email that failed again.
func (c *CRM) RetryEmail(ctx context.Context, id string) error {
	if err := c.may(ctx, PermEdit); err != nil {
		return err
	}
	e, err := c.own(ctx, id)
	if err != nil {
		return err
	}
	err = c.mail.Retry(ctx, e.Data["message"])
	if errors.Is(err, mail.ErrNotFound) || errors.Is(err, mail.ErrNotFailed) {
		return workspace.Refuse(workspace.ErrConflict, "crm.no_retry")
	}
	return err
}
