package crm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/iszla/tegel/kits/crm/internal/workspace"
)

// Statuses of a deal.
const (
	Open = "open"
	Won  = "won"
	Lost = "lost"
)

// reasons are why a deal can be lost.
func reasons() []string { return []string{"price", "competitor", "not_needed", "no_answer", "other"} }

const (
	maxValue = 1_000_000_000_000_00 // a thousand billion, in öre
	maxBoard = 1000
)

// Deal is something the business may sell to a customer.
type Deal struct {
	ID, Customer, Name string
	// Value is in the currency's smallest unit: öre for SEK.
	Value    int64
	Currency string
	Status   string
	// Stage is the last one the deal was in while open.
	Stage string
	// Reason is why it was lost: price, competitor, not_needed, no_answer
	// or other.
	Reason string
	// Closes is the date it is expected to be decided, or "".
	Closes           string
	Owner            string
	Version          int64
	Created, Updated time.Time
	// Closed is when it was won or lost.
	Closed time.Time
	// CustomerName is filled in when read.
	CustomerName string
	// Next is the open follow-up due first, and More how many others there
	// are.
	Next *FollowUp
	More int
}

const dealColumns = `id, customer_id, name, value, currency, status, stage_id, reason, closes, owner_id, version, created_ms, updated_ms, closed_ms`

func scanDeal(row scanner) (Deal, error) {
	var d Deal
	var created, updated, closed int64
	err := row.Scan(&d.ID, &d.Customer, &d.Name, &d.Value, &d.Currency, &d.Status, &d.Stage, &d.Reason, &d.Closes, &d.Owner, &d.Version, &created, &updated, &closed)
	if errors.Is(err, sql.ErrNoRows) {
		err = workspace.ErrNotFound
	}
	d.Created, d.Updated = time.UnixMilli(created), time.UnixMilli(updated)
	if closed > 0 {
		d.Closed = time.UnixMilli(closed)
	}
	return d, err
}

func (c *CRM) deal(ctx context.Context, q querier, id string) (Deal, error) {
	return scanDeal(q.QueryRowContext(ctx, c.q(`SELECT `+dealColumns+` FROM crm_deals WHERE tenant_id = $1 AND id = $2`), tenantOf(ctx), id))
}

// Deal returns a deal.
func (c *CRM) Deal(ctx context.Context, id string) (Deal, error) {
	if err := c.may(ctx, PermView); err != nil {
		return Deal{}, err
	}
	d, err := c.deal(ctx, c.db, id)
	if err != nil {
		return d, err
	}
	list := []Deal{d}
	err = c.fillDeals(ctx, list)
	return list[0], err
}

// fillDeals adds the customers' names and the next follow-ups.
func (c *CRM) fillDeals(ctx context.Context, list []Deal) error {
	customers := make([]string, len(list))
	at := map[string]int{}
	for i, d := range list {
		customers[i], at[d.ID] = d.Customer, i
	}
	slices.Sort(customers)
	names, err := c.cust.Names(ctx, slices.Compact(customers))
	if err != nil {
		return err
	}
	for i := range list {
		list[i].CustomerName = names[list[i].Customer]
	}
	for part := range slices.Chunk(list, 500) {
		ids := make([]string, len(part))
		for i, d := range part {
			ids[i] = d.ID
		}
		in, args := c.in([]any{tenantOf(ctx)}, ids)
		if err := c.scan(ctx, c.db, `SELECT `+followUpColumns+` FROM crm_followups WHERE tenant_id = $1 AND done_ms = 0 AND deal_id IN (`+in+`) ORDER BY due, created_ms, id`, args, func(rows *sql.Rows) error {
			f, err := scanFollowUp(rows)
			if err != nil {
				return err
			}
			if d := &list[at[f.Deal]]; d.Next == nil {
				d.Next = &f
			} else {
				d.More++
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// DealFilter chooses deals. Empty fields don't limit.
type DealFilter struct {
	Q, Status, Stage, Owner, Customer string
	// ClosesBy is the last expected date, for what is decided this month.
	ClosesBy      string
	Offset, Limit int
}

// Deals returns a page of deals and how many there are in all: open ones
// by expected date, others with the latest decided first.
func (c *CRM) Deals(ctx context.Context, f DealFilter) ([]Deal, int, error) {
	if err := c.may(ctx, PermView); err != nil {
		return nil, 0, err
	}
	where, args := ` FROM crm_deals WHERE tenant_id = $1`, []any{tenantOf(ctx)}
	add := func(cond, v string) {
		if v != "" {
			args = append(args, v)
			where += fmt.Sprintf(cond, "$"+strconv.Itoa(len(args)))
		}
	}
	add(` AND status = %s`, f.Status)
	add(` AND stage_id = %s`, f.Stage)
	add(` AND owner_id = %s`, f.Owner)
	add(` AND customer_id = %s`, f.Customer)
	add(` AND closes <> '' AND closes <= %s`, f.ClosesBy)
	for word := range strings.FieldsSeq(f.Q) {
		add(` AND search LIKE %s ESCAPE '\'`, like(word))
	}
	var total int
	if err := c.db.QueryRowContext(ctx, c.q(`SELECT COUNT(*)`+where), args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if f.Limit <= 0 {
		f.Limit = 50
	}
	out := []Deal{}
	if err := c.scan(ctx, c.db, `SELECT `+dealColumns+where+` ORDER BY closed_ms DESC, CASE WHEN closes = '' THEN 1 ELSE 0 END, closes, created_ms, id LIMIT `+strconv.Itoa(f.Limit)+` OFFSET `+strconv.Itoa(max(f.Offset, 0)), args, func(rows *sql.Rows) error {
		d, err := scanDeal(rows)
		out = append(out, d)
		return err
	}); err != nil {
		return nil, 0, err
	}
	return out, total, c.fillDeals(ctx, out)
}

// Board is the open deals, and how many were decided this month.
type Board struct {
	Stages    []Stage
	Deals     []Deal
	Won, Lost int
}

// Board returns everybody's deals, or owner's.
func (c *CRM) Board(ctx context.Context, owner string) (Board, error) {
	var b Board
	if err := c.may(ctx, PermView); err != nil {
		return b, err
	}
	var err error
	if b.Stages, err = c.stages(ctx, c.db); err != nil {
		return b, err
	}
	if b.Deals, _, err = c.Deals(ctx, DealFilter{Status: Open, Owner: owner, Limit: maxBoard}); err != nil {
		return b, err
	}
	and, args := "", []any{tenantOf(ctx), c.month(0).UnixMilli()}
	if owner != "" {
		and, args = ` AND owner_id = $3`, append(args, owner)
	}
	err = c.scan(ctx, c.db, `SELECT status, COUNT(*) FROM crm_deals WHERE tenant_id = $1 AND closed_ms >= $2`+and+` GROUP BY status`, args, func(rows *sql.Rows) error {
		var status string
		var n int
		err := rows.Scan(&status, &n)
		switch status {
		case Won:
			b.Won = n
		case Lost:
			b.Lost = n
		}
		return err
	})
	return b, err
}

// month is when the month n from now begins.
func (c *CRM) month(n int) time.Time {
	t := c.now().In(c.zone)
	return time.Date(t.Year(), t.Month()+time.Month(n), 1, 0, 0, 0, 0, c.zone)
}

func (c *CRM) checkDeal(d *Deal) error {
	d.Name = strings.Join(strings.Fields(d.Name), " ")
	if d.Name == "" || utf8.RuneCountInString(d.Name) > 200 {
		return refuse("crm.deal_name", "Max", 200)
	}
	if d.Value < 0 || d.Value > maxValue {
		return refuse("crm.value")
	}
	if d.Currency = strings.ToUpper(strings.TrimSpace(d.Currency)); d.Currency == "" {
		d.Currency = c.cfg.Currency
	}
	if !currencyForm.MatchString(d.Currency) {
		return refuse("crm.currency")
	}
	if d.Closes != "" {
		return checkDate(d.Closes)
	}
	return nil
}

// CreateDeal adds an open deal, in the first stage unless d.Stage says
// another, and returns its id.
func (c *CRM) CreateDeal(ctx context.Context, d Deal) (string, error) {
	if err := c.may(ctx, PermEdit); err != nil {
		return "", err
	}
	if err := c.checkDeal(&d); err != nil {
		return "", err
	}
	if d.Owner == "" {
		d.Owner = workspace.UserID(ctx)
	}
	if err := c.checkPerson(ctx, d.Owner); err != nil {
		return "", err
	}
	if err := c.checkCustomer(ctx, d.Customer); err != nil {
		return "", err
	}
	stages, err := c.stages(ctx, c.db)
	if err != nil {
		return "", err
	}
	if d.Stage == "" {
		d.Stage = stages[0].ID
	}
	stage, err := stageIn(stages, d.Stage)
	if err != nil {
		return "", err
	}
	d.ID, d.Status, d.Version = newID("dea_"), Open, 1
	now := c.now().UnixMilli()
	err = c.db.Tx(ctx, func(tx *sql.Tx) error {
		if err := c.exec(ctx, tx, `INSERT INTO crm_deals (tenant_id, id, customer_id, name, search, value, currency, status, stage_id, closes, owner_id, version, created_ms, updated_ms)
VALUES ($1, $2, $3, $4, $5, $6, $7, 'open', $8, $9, $10, 1, $11, $12)`, tenantOf(ctx), d.ID, d.Customer, d.Name, strings.ToLower(d.Name), d.Value, d.Currency, d.Stage, d.Closes, d.Owner, now, now); err != nil {
			return err
		}
		if err := c.happened(ctx, tx, d, map[string]string{"what": "deal_created", "to": stage.Name}); err != nil {
			return err
		}
		return c.tellDeal(ctx, tx, d, "deal.created")
	})
	return d.ID, err
}

// checkCustomer refuses a customer that doesn't exist.
func (c *CRM) checkCustomer(ctx context.Context, id string) error {
	names, err := c.cust.Names(ctx, []string{id})
	if err == nil && names[id] == "" {
		err = refuse("crm.customer")
	}
	return err
}

func stageIn(stages []Stage, id string) (Stage, error) {
	i := slices.IndexFunc(stages, func(s Stage) bool { return s.ID == id })
	if i < 0 {
		return Stage{}, refuse("crm.no_such_stage")
	}
	return stages[i], nil
}

// UpdateDeal changes a deal's name, value, currency, expected date and
// owner. d.Version is the version the change was made from.
func (c *CRM) UpdateDeal(ctx context.Context, d Deal) error {
	if err := c.may(ctx, PermEdit); err != nil {
		return err
	}
	if err := c.checkDeal(&d); err != nil {
		return err
	}
	old, err := c.deal(ctx, c.db, d.ID)
	if err != nil {
		return err
	}
	if d.Owner == "" {
		d.Owner = old.Owner
	}
	if d.Owner != old.Owner {
		if err := c.checkPerson(ctx, d.Owner); err != nil {
			return err
		}
	}
	return c.db.Tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, c.q(`UPDATE crm_deals SET name = $1, search = $2, value = $3, currency = $4, closes = $5, owner_id = $6, updated_ms = $7, version = version + 1 WHERE tenant_id = $8 AND id = $9 AND version = $10`),
			d.Name, strings.ToLower(d.Name), d.Value, d.Currency, d.Closes, d.Owner, c.now().UnixMilli(), tenantOf(ctx), d.ID, d.Version)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return errors.Join(err, workspace.Refuse(workspace.ErrConflict, "crm.changed"))
		}
		now, err := c.deal(ctx, tx, d.ID)
		if err != nil {
			return err
		}
		if old.Value != now.Value || old.Currency != now.Currency {
			if err := c.happened(ctx, tx, now, map[string]string{"what": "value", "from": amount(old), "to": amount(now)}); err != nil {
				return err
			}
		}
		return c.tellDeal(ctx, tx, now, "deal.updated")
	})
}

// amount is "124000000 SEK", which screens write in the reader's way.
func amount(d Deal) string { return strconv.FormatInt(d.Value, 10) + " " + d.Currency }

// Move puts a deal in a stage, or marks it as Won or Lost. An open status
// takes a stage, and Lost a reason.
func (c *CRM) Move(ctx context.Context, id, status, stage, reason string) error {
	if err := c.may(ctx, PermEdit); err != nil {
		return err
	}
	if !slices.Contains([]string{Open, Won, Lost}, status) {
		return refuse("crm.status")
	}
	if status != Lost {
		reason = ""
	} else if !slices.Contains(reasons(), reason) {
		return refuse("crm.reason")
	}
	return c.db.Tx(ctx, func(tx *sql.Tx) error {
		d, err := c.deal(ctx, tx, id)
		if err != nil {
			return err
		}
		stages, err := c.stages(ctx, tx)
		if err != nil {
			return err
		}
		from, _ := stageIn(stages, d.Stage) // a decided deal's may be gone
		what := map[string]string{"what": status, "from": from.Name, "reason": reason}
		event := "deal." + status
		var closed int64
		if status == Open {
			to, err := stageIn(stages, stage)
			if err != nil {
				return err
			}
			if d.Status == Open && d.Stage == stage {
				return nil
			}
			what["what"], what["to"], event = "stage", to.Name, "deal.moved"
			if d.Status != Open {
				what["what"], event = "reopened", "deal.reopened"
			}
			d.Stage = stage
		} else {
			if d.Status == status && d.Reason == reason {
				return nil
			}
			closed = c.now().UnixMilli()
		}
		if err := c.exec(ctx, tx, `UPDATE crm_deals SET status = $1, stage_id = $2, reason = $3, closed_ms = $4, updated_ms = $5, version = version + 1 WHERE tenant_id = $6 AND id = $7`,
			status, d.Stage, reason, closed, c.now().UnixMilli(), tenantOf(ctx), id); err != nil {
			return err
		}
		if d, err = c.deal(ctx, tx, id); err != nil {
			return err
		}
		if err := c.happened(ctx, tx, d, what); err != nil {
			return err
		}
		return c.tellDeal(ctx, tx, d, event)
	})
}

// DeleteDeal removes a deal. Its follow-ups and what was written stay with
// the customer.
func (c *CRM) DeleteDeal(ctx context.Context, id string) error {
	if err := c.may(ctx, PermEdit); err != nil {
		return err
	}
	return c.db.Tx(ctx, func(tx *sql.Tx) error {
		d, err := c.deal(ctx, tx, id)
		if err != nil {
			return err
		}
		for _, q := range []string{
			`UPDATE crm_entries SET deal_id = '' WHERE tenant_id = $1 AND deal_id = $2`,
			`UPDATE crm_followups SET deal_id = '' WHERE tenant_id = $1 AND deal_id = $2`,
			`DELETE FROM crm_deals WHERE tenant_id = $1 AND id = $2`,
		} {
			if err := c.exec(ctx, tx, q, tenantOf(ctx), id); err != nil {
				return err
			}
		}
		d.ID = ""
		if err := c.happened(ctx, tx, d, map[string]string{"what": "deal_deleted"}); err != nil {
			return err
		}
		d.ID = id
		return c.tellDeal(ctx, tx, d, "deal.deleted")
	})
}

func (c *CRM) tellDeal(ctx context.Context, tx *sql.Tx, d Deal, event string) error {
	if err := c.raiseDeal(ctx, tx, event, d); err != nil {
		return err
	}
	return c.tell(ctx, tx, "deal.changed", d.ID, event, map[string]any{
		"id": d.ID, "customer": d.Customer, "name": d.Name, "value": d.Value, "currency": d.Currency, "status": d.Status, "stage": d.Stage, "reason": d.Reason, "closes": d.Closes, "owner": d.Owner,
	})
}

// find answers the workspace's search.
func (c *CRM) find(ctx context.Context, q string, limit int) ([]workspace.Hit, error) {
	list, _, err := c.Deals(ctx, DealFilter{Q: q, Limit: limit})
	out := make([]workspace.Hit, len(list))
	for i, d := range list {
		out[i] = workspace.Hit{Title: d.Name, Detail: d.CustomerName, Path: "deals?deal=" + d.ID}
	}
	return out, err
}
