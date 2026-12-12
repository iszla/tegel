package workspace

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// Posting is something one kit does that belongs in the books: an invoice,
// a payment. It names roles, not accounts, so neither kit knows the other.
type Posting struct {
	// ID is the posting's own, unique in the company and the same if it is
	// sent again: "invoice:inv_1".
	ID string
	// Settles is the ID of the posting a payment is for, so that books
	// kept by the cash method know what was sold.
	Settles string
	// Reverses is the ID of a posting this one takes back entirely.
	Reverses string
	// Date is the day it happened: 2026-12-31.
	Date string
	// Text is what it was, in the company's language.
	Text string
	// Path is the record's page inside the workspace: "invoices/inv_1".
	Path  string
	Lines []PostingLine
}

// PostingLine is an amount in the company's currency, in its smallest unit:
// debit positive, credit negative.
type PostingLine struct {
	Role   string
	Amount int64
	Text   string
}

// PostingRole is what a line can be for. The books decide its account.
type PostingRole struct {
	ID string
	// Label is one of the service's texts.
	Label string
	// Kind is asset, liability, income or cost, and Box where it belongs in
	// the VAT report, or "". The books suggest accounts from them.
	Kind, Box string
}

// PostingRoles adds the roles a kit's postings use. Call it from its New.
func (w *Workspace) PostingRoles(roles ...PostingRole) { w.roles = append(w.roles, roles...) }

// Roles are the roles of every kit, in the order they were added.
func (w *Workspace) Roles() []PostingRole { return w.roles }

// OnPost calls fn for every posting, inside its transaction: the
// bookkeeping kit's part. An error undoes what the posting is about, so fn
// must keep what it can't book, not refuse it.
func (w *Workspace) OnPost(fn func(ctx context.Context, tx *sql.Tx, p Posting) error) {
	w.books = append(w.books, fn)
}

// Post hands a posting to the books, in tx, the transaction of the change.
// Without a kit that keeps books it does nothing.
func (w *Workspace) Post(ctx context.Context, tx *sql.Tx, p Posting) error {
	var sum int64
	for _, l := range p.Lines {
		sum += l.Amount
	}
	if p.ID == "" || p.Date == "" || strings.TrimSpace(p.Text) == "" || len(p.Lines) == 0 || sum != 0 {
		return fmt.Errorf("workspace: posting %q needs an id, a date, a text and lines that add up to zero, not %d", p.ID, sum)
	}
	for _, fn := range w.books {
		if err := fn(ctx, tx, p); err != nil {
			return err
		}
	}
	return nil
}
