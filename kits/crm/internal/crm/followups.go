package crm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/iszla/tegel/kits/crm/internal/workspace"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/inbox"
	"github.com/iszla/tegel/modules/mail"
	"github.com/iszla/tegel/modules/tenant"
)

// Kinds of notifications.
const (
	kindAssigned = "crm.assigned"
	kindDue      = "crm.due"
)

// FollowUp is something a member will do about a customer, or about one of
// the customer's deals. There can be any number of them.
type FollowUp struct {
	ID, Customer, Deal string
	What               string
	Due                string // 2026-12-31
	Person             string // who does it
	Created            time.Time
	Done               time.Time // zero until it is
	// CustomerName and DealName are filled in when read.
	CustomerName, DealName string
}

const followUpColumns = `id, customer_id, deal_id, what, due, person_id, created_ms, done_ms`

func scanFollowUp(row scanner) (FollowUp, error) {
	var f FollowUp
	var created, done int64
	err := row.Scan(&f.ID, &f.Customer, &f.Deal, &f.What, &f.Due, &f.Person, &created, &done)
	if errors.Is(err, sql.ErrNoRows) {
		err = workspace.ErrNotFound
	}
	f.Created = time.UnixMilli(created)
	if done > 0 {
		f.Done = time.UnixMilli(done)
	}
	return f, err
}

// FollowUpFilter chooses follow-ups. Empty fields don't limit.
type FollowUpFilter struct {
	Person, Customer, Deal string
	// Done lists those that are done, the latest first, instead of those
	// that aren't.
	Done  bool
	Limit int // defaults to 200
}

// FollowUps lists follow-ups by when they are due.
func (c *CRM) FollowUps(ctx context.Context, f FollowUpFilter) ([]FollowUp, error) {
	if err := c.may(ctx, PermView); err != nil {
		return nil, err
	}
	where, args := `tenant_id = $1 AND done_ms = 0`, []any{tenantOf(ctx)}
	order := `due, created_ms, id`
	if f.Done {
		where, order = `tenant_id = $1 AND done_ms > 0`, `done_ms DESC, id`
	}
	add := func(column, v string) {
		if v != "" {
			args = append(args, v)
			where += ` AND ` + column + ` = $` + strconv.Itoa(len(args))
		}
	}
	add("person_id", f.Person)
	add("customer_id", f.Customer)
	add("deal_id", f.Deal)
	if f.Limit <= 0 {
		f.Limit = 200
	}
	return c.followUps(ctx, `WHERE `+where+` ORDER BY `+order+` LIMIT `+strconv.Itoa(f.Limit), args)
}

func (c *CRM) followUps(ctx context.Context, where string, args []any) ([]FollowUp, error) {
	out := []FollowUp{}
	if err := c.scan(ctx, c.db, `SELECT `+followUpColumns+` FROM crm_followups `+where, args, func(rows *sql.Rows) error {
		f, err := scanFollowUp(rows)
		out = append(out, f)
		return err
	}); err != nil {
		return nil, err
	}
	ids, deals := map[string]bool{}, map[string]bool{}
	for _, f := range out {
		ids[f.Customer] = true
		if f.Deal != "" {
			deals[f.Deal] = true
		}
	}
	names, err := c.cust.Names(ctx, slices.Collect(maps.Keys(ids)))
	if err != nil {
		return nil, err
	}
	dealNames := map[string]string{}
	for part := range slices.Chunk(slices.Collect(maps.Keys(deals)), 500) {
		in, args := c.in([]any{tenantOf(ctx)}, part)
		if err := c.scan(ctx, c.db, `SELECT id, name FROM crm_deals WHERE tenant_id = $1 AND id IN (`+in+`)`, args, func(rows *sql.Rows) error {
			var id, name string
			err := rows.Scan(&id, &name)
			dealNames[id] = name
			return err
		}); err != nil {
			return nil, err
		}
	}
	for i := range out {
		out[i].CustomerName, out[i].DealName = names[out[i].Customer], dealNames[out[i].Deal]
	}
	return out, nil
}

// DueCount is how many of the caller's follow-ups are due today or late.
func (c *CRM) DueCount(ctx context.Context) (int, error) {
	if err := c.may(ctx, PermView); err != nil {
		return 0, err
	}
	var n int
	err := c.db.QueryRowContext(ctx, c.q(`SELECT COUNT(*) FROM crm_followups WHERE tenant_id = $1 AND done_ms = 0 AND due <= $2 AND person_id = $3`), tenantOf(ctx), c.today(), workspace.UserID(ctx)).Scan(&n)
	return n, err
}

// PutFollowUp adds a follow-up (without an id) or changes one, and returns
// its id. Somebody who gets one from somebody else is told.
func (c *CRM) PutFollowUp(ctx context.Context, f FollowUp) (string, error) {
	if err := c.may(ctx, PermEdit); err != nil {
		return "", err
	}
	if f.What = strings.Join(strings.Fields(f.What), " "); f.What == "" || utf8.RuneCountInString(f.What) > 300 {
		return "", refuse("crm.what", "Max", 300)
	}
	if err := checkDate(f.Due); err != nil {
		return "", err
	}
	if f.Person == "" {
		f.Person = workspace.UserID(ctx)
	}
	var old FollowUp
	if f.ID != "" {
		var err error
		if old, err = c.followUp(ctx, c.db, f.ID); err != nil {
			return "", err
		}
		f.Customer, f.Deal = old.Customer, old.Deal
	}
	if f.Person != old.Person {
		if err := c.checkPerson(ctx, f.Person); err != nil {
			return "", err
		}
	}
	var err error
	if f.Customer, err = c.place(ctx, f.Customer, f.Deal); err != nil {
		return "", err
	}
	return f.ID, c.db.Tx(ctx, func(tx *sql.Tx) error {
		event := ""
		if f.ID == "" {
			f.ID, event = newID("fol_"), "followup.created"
			err = c.exec(ctx, tx, `INSERT INTO crm_followups (tenant_id, id, customer_id, deal_id, what, due, person_id, created_by, created_ms) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
				tenantOf(ctx), f.ID, f.Customer, f.Deal, f.What, f.Due, f.Person, workspace.UserID(ctx), c.now().UnixMilli())
		} else {
			event = "followup.updated"
			err = c.exec(ctx, tx, `UPDATE crm_followups SET what = $1, due = $2, person_id = $3 WHERE tenant_id = $4 AND id = $5`, f.What, f.Due, f.Person, tenantOf(ctx), f.ID)
		}
		if err != nil {
			return err
		}
		if f.Person != old.Person && f.Person != workspace.UserID(ctx) {
			if err := c.inbox.Notify(ctx, tx, inbox.Notification{Recipients: []string{f.Person}, Kind: kindAssigned, Ref: "followup:" + f.ID, Perm: PermView, Scope: authz.All, Actor: workspace.UserID(ctx)}); err != nil {
				return err
			}
		}
		return c.tellFollowUp(ctx, tx, f, event)
	})
}

func (c *CRM) followUp(ctx context.Context, q querier, id string) (FollowUp, error) {
	return scanFollowUp(q.QueryRowContext(ctx, c.q(`SELECT `+followUpColumns+` FROM crm_followups WHERE tenant_id = $1 AND id = $2`), tenantOf(ctx), id))
}

// SetDone marks a follow-up as done, or as not done after all.
func (c *CRM) SetDone(ctx context.Context, id string, done bool) error {
	if err := c.may(ctx, PermEdit); err != nil {
		return err
	}
	return c.db.Tx(ctx, func(tx *sql.Tx) error {
		f, err := c.followUp(ctx, tx, id)
		if err != nil || done == !f.Done.IsZero() {
			return err
		}
		var at int64
		event := "followup.reopened"
		if done {
			at, event = c.now().UnixMilli(), "followup.done"
		}
		if err := c.exec(ctx, tx, `UPDATE crm_followups SET done_ms = $1 WHERE tenant_id = $2 AND id = $3`, at, tenantOf(ctx), id); err != nil {
			return err
		}
		return c.tellFollowUp(ctx, tx, f, event)
	})
}

// DeleteFollowUp removes a follow-up.
func (c *CRM) DeleteFollowUp(ctx context.Context, id string) error {
	if err := c.may(ctx, PermEdit); err != nil {
		return err
	}
	return c.db.Tx(ctx, func(tx *sql.Tx) error {
		f, err := c.followUp(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := c.exec(ctx, tx, `DELETE FROM crm_followups WHERE tenant_id = $1 AND id = $2`, tenantOf(ctx), id); err != nil {
			return err
		}
		return c.tellFollowUp(ctx, tx, f, "followup.deleted")
	})
}

func (c *CRM) tellFollowUp(ctx context.Context, tx *sql.Tx, f FollowUp, event string) error {
	if err := c.raiseFollowUp(ctx, tx, event, f); err != nil {
		return err
	}
	return c.tell(ctx, tx, "followup.changed", f.ID, event, map[string]any{"id": f.ID, "customer": f.Customer, "deal": f.Deal, "what": f.What, "due": f.Due, "person": f.Person})
}

// page is where a follow-up is shown.
func (f FollowUp) page() string {
	if f.Deal != "" {
		return "deals?deal=" + f.Deal
	}
	return "customers/" + f.Customer
}

// resolveFollowUps shows notifications as the reader may see them.
func (c *CRM) resolveFollowUps(ctx context.Context, refs []string) (map[string]inbox.Item, error) {
	out := map[string]inbox.Item{}
	if err := c.may(ctx, PermView); errors.Is(err, workspace.ErrForbidden) {
		return out, nil
	} else if err != nil {
		return nil, err
	}
	for part := range slices.Chunk(refs, 500) {
		ids := make([]string, len(part))
		for i, r := range part {
			ids[i] = strings.TrimPrefix(r, "followup:")
		}
		in, args := c.in([]any{tenantOf(ctx)}, ids)
		list, err := c.followUps(ctx, `WHERE tenant_id = $1 AND id IN (`+in+`)`, args)
		if err != nil {
			return nil, err
		}
		for _, f := range list {
			out["followup:"+f.ID] = inbox.Item{Title: f.What, Text: f.CustomerName, Link: f.page()}
		}
	}
	return out, nil
}

// Remind tells people, in the inbox and by email if they have given an
// address, about follow-ups that have become due. Each is told of once per
// due date. It runs on its own from RemindAt each day.
func (c *CRM) Remind(ctx context.Context) error {
	if c.now().In(c.zone).Hour() < c.cfg.RemindAt {
		return nil
	}
	var errs []error
	for _, id := range c.ws.Tenants.All() {
		ctx := tenant.With(ctx, id)
		due, err := c.followUps(ctx, `WHERE tenant_id = $1 AND done_ms = 0 AND due <= $2 AND reminded <> due ORDER BY due, created_ms, id LIMIT 5000`, []any{id, c.today()})
		if err != nil {
			errs = append(errs, err)
			continue
		}
		byPerson := map[string][]FollowUp{}
		for _, f := range due {
			byPerson[f.Person] = append(byPerson[f.Person], f)
		}
		for _, person := range slices.Sorted(maps.Keys(byPerson)) {
			if err := c.remind(ctx, person, byPerson[person]); err != nil {
				errs = append(errs, fmt.Errorf("crm: reminding in %s: %w", id, err))
			}
		}
	}
	return errors.Join(errs...)
}

func (c *CRM) remind(ctx context.Context, person string, due []FollowUp) error {
	p, err := c.ws.Person(ctx, person)
	if err != nil {
		return err
	}
	// Somebody who has left, or lost access to the CRM, gets no mail. The
	// inbox checks the same itself.
	allowed, err := c.ws.Authz.For(tenantOf(ctx), "user:"+person).Can(ctx, PermView, authz.All)
	if err != nil {
		return err
	}
	return c.db.Tx(ctx, func(tx *sql.Tx) error {
		var lines []string
		for _, f := range due {
			res, err := tx.ExecContext(ctx, c.q(`UPDATE crm_followups SET reminded = due WHERE tenant_id = $1 AND id = $2 AND due = $3 AND done_ms = 0 AND reminded <> due`), tenantOf(ctx), f.ID, f.Due)
			if err != nil {
				return err
			}
			if n, err := res.RowsAffected(); err != nil {
				return err
			} else if n == 0 {
				continue // done or moved a moment ago
			}
			if err := c.raiseFollowUp(ctx, tx, "followup.due", f); err != nil {
				return err
			}
			if err := c.inbox.Notify(ctx, tx, inbox.Notification{Recipients: []string{person}, Kind: kindDue, Ref: "followup:" + f.ID, Perm: PermView, Scope: authz.All}); err != nil {
				return err
			}
			lines = append(lines, "- "+f.What+" ("+f.CustomerName+")")
		}
		if len(lines) == 0 || !allowed || p.Email == "" || !c.mail.Configured() {
			return nil
		}
		text := p.Texts.N("crm.remind_text", len(lines)) + "\n\n" + strings.Join(lines, "\n")
		if url := c.url(ctx, "followups"); url != "" {
			text += "\n\n" + url
		}
		_, err := c.mail.Send(ctx, tx, mail.Message{To: []mail.Address{{Name: p.Name, Email: p.Email}}, Subject: p.Texts.N("crm.remind_subject", len(lines)), Text: text, Ref: "crm-reminder:" + person})
		return err
	})
}
