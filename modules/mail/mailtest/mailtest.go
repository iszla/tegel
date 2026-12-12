// Package mailtest collects mail in tests instead of sending it.
package mailtest

import (
	"context"
	"slices"
	"sync"

	"github.com/iszla/tegel/modules/mail"
)

// Outbox is a mail.Sender that keeps what it is given. Use it with
// mail.WithSender.
type Outbox struct {
	mu        sync.Mutex
	attempts  []mail.Outgoing
	delivered []mail.Outgoing
	fail      int
	err       error
}

// New returns an empty outbox.
func New() *Outbox { return &Outbox{} }

// Send implements mail.Sender.
func (o *Outbox) Send(_ context.Context, m mail.Outgoing) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.attempts = append(o.attempts, m)
	if o.fail > 0 {
		o.fail--
		return o.err
	}
	o.delivered = append(o.delivered, m)
	return nil
}

// Fail makes the next n attempts return err.
func (o *Outbox) Fail(n int, err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.fail, o.err = n, err
}

// Messages are the ones that were sent.
func (o *Outbox) Messages() []mail.Outgoing {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Clone(o.delivered)
}

// Attempts are all tries, failed ones included.
func (o *Outbox) Attempts() []mail.Outgoing {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Clone(o.attempts)
}
