package crm

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/iszla/tegel/kits/crm/internal/customers"
	"github.com/iszla/tegel/kits/crm/internal/workspace"
	"github.com/iszla/tegel/modules/automations"
	"github.com/iszla/tegel/modules/files"
	"github.com/iszla/tegel/modules/mail"
	"github.com/iszla/tegel/modules/tenant"
)

// Kinds of entries in a timeline.
const (
	Note    = "note"
	Call    = "call"
	Meeting = "meeting"
	Upload  = "file"
	Email   = "email"
	// Event is something that happened to a deal or customer; Data says what.
	Event = "change"
)

const (
	maxText = 20_000
	// MaxFileBytes is the largest file that can be uploaded.
	MaxFileBytes = 25 << 20
	maxFiles     = 10
)

// Entry is something in a customer's timeline.
type Entry struct {
	ID, Customer, Deal, Contact string
	Kind, Text, Author          string
	// Data is an email's to, subject and message id, or what a change was.
	Data map[string]string
	// At is when it happened, Created when it was written.
	At, Created time.Time
	Files       []File
	// Mail is how far an email has come: queued, sent or failed, and ""
	// when the mail log no longer knows.
	Mail string
	// CustomerName and DealName are filled in when read.
	CustomerName, DealName string
}

// File belongs to an entry.
type File struct {
	ID, Name string
	Size     int64
}

const entryColumns = `id, customer_id, deal_id, contact_id, kind, body, data, author_id, at_ms, created_ms`

func scanEntry(row scanner) (Entry, error) {
	var e Entry
	var data string
	var at, created int64
	err := row.Scan(&e.ID, &e.Customer, &e.Deal, &e.Contact, &e.Kind, &e.Text, &data, &e.Author, &at, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return e, workspace.ErrNotFound
	}
	if err != nil {
		return e, err
	}
	e.At, e.Created = time.UnixMilli(at), time.UnixMilli(created)
	return e, json.Unmarshal([]byte(data), &e.Data)
}

func (c *CRM) insertEntry(ctx context.Context, tx *sql.Tx, e Entry) error {
	if e.Data == nil {
		e.Data = map[string]string{}
	}
	if _, name, ok := automations.FromContext(ctx); ok {
		e.Data["automation"] = name // as it is called now
	}
	return c.exec(ctx, tx, `INSERT INTO crm_entries (tenant_id, id, customer_id, deal_id, contact_id, kind, body, data, author_id, at_ms, created_ms) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
		tenantOf(ctx), e.ID, e.Customer, e.Deal, e.Contact, e.Kind, e.Text, jsonText(e.Data), e.Author, e.At.UnixMilli(), c.now().UnixMilli())
}

// happened writes what was done to a deal in its customer's timeline.
func (c *CRM) happened(ctx context.Context, tx *sql.Tx, d Deal, data map[string]string) error {
	data["deal"] = d.Name // as it was then
	return c.insertEntry(ctx, tx, Entry{ID: newID("ent_"), Customer: d.Customer, Deal: d.ID, Kind: Event, Data: data, Author: workspace.UserID(ctx), At: c.now()})
}

// customerChanged writes the larger changes to customers in their timeline
// and tells webhooks about all of them.
func (c *CRM) customerChanged(ctx context.Context, tx *sql.Tx, ch customers.Change) error {
	if slices.Contains([]string{customers.Created, customers.Archived, customers.Restored}, ch.Action) {
		at := c.now()
		if ch.At.Before(at) {
			at = ch.At // added earlier, in another system
		}
		if err := c.insertEntry(ctx, tx, Entry{ID: newID("ent_"), Customer: ch.Customer, Kind: Event, Data: map[string]string{"what": "customer_" + ch.Action}, Author: workspace.UserID(ctx), At: at}); err != nil {
			return err
		}
	}
	data := map[string]any{"id": ch.Customer, "name": ch.Name}
	if ch.Action == customers.Erased {
		delete(data, "name")
	}
	return c.tell(ctx, tx, "customer.changed", ch.Customer, "customer."+ch.Action, data)
}

// Timeline is which entries to list; empty fields don't limit.
type Timeline struct {
	Customer, Deal string
	// Written leaves out changes: only what people wrote or sent.
	Written bool
	// After is the Next of the page before.
	After string
	Limit int
}

// Entries returns a page of a timeline, the latest first, and what to give
// as After for the next one ("" on the last).
func (c *CRM) Entries(ctx context.Context, t Timeline) ([]Entry, string, error) {
	if err := c.may(ctx, PermView); err != nil {
		return nil, "", err
	}
	if t.Limit <= 0 {
		t.Limit = 30
	}
	where, args := `tenant_id = $1`, []any{tenantOf(ctx)}
	add := func(cond string, v any) {
		args = append(args, v)
		where += ` AND ` + cond + `$` + strconv.Itoa(len(args))
	}
	if t.Customer != "" {
		add(`customer_id = `, t.Customer)
	}
	if t.Deal != "" {
		add(`deal_id = `, t.Deal)
	}
	if t.Written {
		add(`kind <> `, Event)
	}
	if ms, id, ok := strings.Cut(t.After, "."); ok {
		at, err := strconv.ParseInt(ms, 10, 64)
		if err != nil {
			return nil, "", refuse("crm.page")
		}
		args = append(args, at, at, id)
		where += ` AND (at_ms < $` + strconv.Itoa(len(args)-2) + ` OR (at_ms = $` + strconv.Itoa(len(args)-1) + ` AND id < $` + strconv.Itoa(len(args)) + `))`
	}
	out := []Entry{}
	if err := c.scan(ctx, c.db, `SELECT `+entryColumns+` FROM crm_entries WHERE `+where+` ORDER BY at_ms DESC, id DESC LIMIT `+strconv.Itoa(t.Limit+1), args, func(rows *sql.Rows) error {
		e, err := scanEntry(rows)
		out = append(out, e)
		return err
	}); err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > t.Limit {
		out = out[:t.Limit]
		last := out[len(out)-1]
		next = strconv.FormatInt(last.At.UnixMilli(), 10) + "." + last.ID
	}
	return out, next, c.fillEntries(ctx, out)
}

// fillEntries adds files, names and how far email has come.
func (c *CRM) fillEntries(ctx context.Context, list []Entry) error {
	if len(list) == 0 {
		return nil
	}
	at := map[string]int{}
	var ids, deals, people []string
	for i, e := range list {
		at[e.ID] = i
		ids, people = append(ids, e.ID), append(people, e.Customer)
		if e.Deal != "" {
			deals = append(deals, e.Deal)
		}
		if e.Kind == Email {
			m, err := c.mail.Get(ctx, e.Data["message"])
			if err != nil && !errors.Is(err, mail.ErrNotFound) {
				return err
			}
			list[i].Mail = string(m.Status)
		}
	}
	names, err := c.cust.Names(ctx, people)
	if err != nil {
		return err
	}
	in, args := c.in([]any{tenantOf(ctx)}, ids)
	if err := c.scan(ctx, c.db, `SELECT entry_id, id, name, size FROM crm_files WHERE tenant_id = $1 AND entry_id IN (`+in+`) ORDER BY name, id`, args, func(rows *sql.Rows) error {
		var entry string
		var f File
		err := rows.Scan(&entry, &f.ID, &f.Name, &f.Size)
		list[at[entry]].Files = append(list[at[entry]].Files, f)
		return err
	}); err != nil {
		return err
	}
	dealNames := map[string]string{}
	if len(deals) > 0 {
		in, args := c.in([]any{tenantOf(ctx)}, deals)
		if err := c.scan(ctx, c.db, `SELECT id, name FROM crm_deals WHERE tenant_id = $1 AND id IN (`+in+`)`, args, func(rows *sql.Rows) error {
			var id, name string
			err := rows.Scan(&id, &name)
			dealNames[id] = name
			return err
		}); err != nil {
			return err
		}
	}
	for i := range list {
		list[i].CustomerName, list[i].DealName = names[list[i].Customer], dealNames[list[i].Deal]
	}
	return nil
}

// place checks where an entry or follow-up belongs: a deal decides its
// customer.
func (c *CRM) place(ctx context.Context, customer, deal string) (string, error) {
	if deal != "" {
		d, err := c.deal(ctx, c.db, deal)
		return d.Customer, err
	}
	return customer, c.checkCustomer(ctx, customer)
}

// Write adds a note, call or meeting and returns its id. At defaults to
// now.
func (c *CRM) Write(ctx context.Context, e Entry) (string, error) {
	if err := c.may(ctx, PermEdit); err != nil {
		return "", err
	}
	if !slices.Contains([]string{Note, Call, Meeting}, e.Kind) {
		return "", refuse("crm.entry_kind")
	}
	if e.Text = strings.TrimSpace(e.Text); e.Text == "" {
		return "", refuse("crm.empty")
	}
	return c.write(ctx, e)
}

func (c *CRM) write(ctx context.Context, e Entry) (string, error) {
	if utf8.RuneCountInString(e.Text) > maxText {
		return "", refuse("crm.too_long", "Max", maxText)
	}
	if e.At.IsZero() {
		e.At = c.now()
	}
	if e.At.After(c.now().Add(24 * time.Hour)) {
		return "", refuse("crm.future")
	}
	var err error
	if e.Customer, err = c.place(ctx, e.Customer, e.Deal); err != nil {
		return "", err
	}
	e.ID, e.Author = newID("ent_"), workspace.UserID(ctx)
	return e.ID, c.db.Tx(ctx, func(tx *sql.Tx) error {
		if err := c.insertEntry(ctx, tx, e); err != nil {
			return err
		}
		for _, f := range e.Files {
			if err := c.exec(ctx, tx, `INSERT INTO crm_files (tenant_id, id, entry_id, name, size) VALUES ($1, $2, $3, $4, $5)`, tenantOf(ctx), f.ID, e.ID, f.Name, f.Size); err != nil {
				return err
			}
		}
		return c.tell(ctx, tx, "entry.changed", e.Customer, "activity.created", map[string]any{"id": e.ID, "customer": e.Customer, "deal": e.Deal, "kind": e.Kind, "text": e.Text})
	})
}

// own loads an entry its author may still change. An owner of the company
// may too.
func (c *CRM) own(ctx context.Context, id string) (Entry, error) {
	e, err := scanEntry(c.db.QueryRowContext(ctx, c.q(`SELECT `+entryColumns+` FROM crm_entries WHERE tenant_id = $1 AND id = $2`), tenantOf(ctx), id))
	if err != nil {
		return e, err
	}
	if e.Kind == Event {
		return e, workspace.ErrForbidden // what happened, happened
	}
	if e.Author != workspace.UserID(ctx) {
		return e, c.ws.Can(ctx, workspace.PermAdmin)
	}
	return e, nil
}

// Rewrite changes the text of a note, call, meeting or file.
func (c *CRM) Rewrite(ctx context.Context, id, text string) error {
	if err := c.may(ctx, PermEdit); err != nil {
		return err
	}
	e, err := c.own(ctx, id)
	if err != nil {
		return err
	}
	if e.Kind == Email {
		return workspace.ErrForbidden // it has been sent
	}
	if text = strings.TrimSpace(text); text == "" && e.Kind != Upload {
		return refuse("crm.empty")
	}
	if utf8.RuneCountInString(text) > maxText {
		return refuse("crm.too_long", "Max", maxText)
	}
	return c.db.Tx(ctx, func(tx *sql.Tx) error {
		if err := c.exec(ctx, tx, `UPDATE crm_entries SET body = $1 WHERE tenant_id = $2 AND id = $3`, text, tenantOf(ctx), id); err != nil {
			return err
		}
		return c.tell(ctx, tx, "entry.changed", e.Customer, "", nil)
	})
}

// DeleteEntry removes an entry and its files.
func (c *CRM) DeleteEntry(ctx context.Context, id string) error {
	if err := c.may(ctx, PermEdit); err != nil {
		return err
	}
	e, err := c.own(ctx, id)
	if err != nil {
		return err
	}
	list := []Entry{e}
	if err := c.fillEntries(ctx, list); err != nil {
		return err
	}
	if err := c.db.Tx(ctx, func(tx *sql.Tx) error {
		for _, q := range []string{`DELETE FROM crm_files WHERE tenant_id = $1 AND entry_id = $2`, `DELETE FROM crm_entries WHERE tenant_id = $1 AND id = $2`} {
			if err := c.exec(ctx, tx, q, tenantOf(ctx), id); err != nil {
				return err
			}
		}
		return c.tell(ctx, tx, "entry.changed", e.Customer, "", nil)
	}); err != nil {
		return err
	}
	for _, f := range list[0].Files {
		if err := c.files.Delete(ctx, fileKey(ctx, f.ID)); err != nil {
			c.log.WarnContext(ctx, "deleting a file failed; crm.clean-files tries again", "err", err)
		}
	}
	return nil
}

func fileKey(ctx context.Context, id string) string { return tenantOf(ctx) + "/" + id }

// FileIn is a file to add.
type FileIn struct {
	Name string
	Open func() (io.ReadCloser, error)
}

// AddFiles puts files in a timeline, with a text if e has one, and returns
// the entry's id.
func (c *CRM) AddFiles(ctx context.Context, e Entry, in []FileIn) (string, error) {
	if err := c.may(ctx, PermEdit); err != nil {
		return "", err
	}
	if len(in) == 0 || len(in) > maxFiles {
		return "", refuse("crm.files", "Max", maxFiles)
	}
	e.Kind, e.Text, e.Files, e.At = Upload, strings.TrimSpace(e.Text), nil, time.Time{}
	for _, f := range in {
		name := files.SafeName(strings.TrimSpace(f.Name))
		if name == "" || name == "." {
			return "", refuse("crm.file_name")
		}
		id := newID("fil_")
		size, err := c.store(ctx, id, f)
		if err != nil {
			return "", err // what was stored is cleaned up by the job
		}
		e.Files = append(e.Files, File{ID: id, Name: name, Size: size})
	}
	return c.write(ctx, e)
}

func (c *CRM) store(ctx context.Context, id string, f FileIn) (int64, error) {
	r, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer func() { _ = r.Close() }()
	info, err := c.files.Write(ctx, fileKey(ctx, id), r)
	return info.Size, err
}

// File returns a file's name and its key in storage.
func (c *CRM) File(ctx context.Context, id string) (f File, key string, err error) {
	if err := c.may(ctx, PermView); err != nil {
		return f, "", err
	}
	err = c.db.QueryRowContext(ctx, c.q(`SELECT id, name, size FROM crm_files WHERE tenant_id = $1 AND id = $2`), tenantOf(ctx), id).Scan(&f.ID, &f.Name, &f.Size)
	if errors.Is(err, sql.ErrNoRows) {
		err = workspace.ErrNotFound
	}
	return f, fileKey(ctx, f.ID), err
}

// CleanFiles deletes stored files no entry has: those of erased customers,
// and of uploads that failed. It runs on its own.
func (c *CRM) CleanFiles(ctx context.Context) error {
	var errs []error
	for _, id := range c.ws.Tenants.All() {
		ctx := tenant.With(ctx, id)
		keys, err := c.files.List(ctx, id+"/")
		if err != nil {
			errs = append(errs, err)
			continue
		}
		known := map[string]bool{}
		if err := c.scan(ctx, c.db, `SELECT id FROM crm_files WHERE tenant_id = $1`, []any{id}, func(rows *sql.Rows) error {
			var f string
			err := rows.Scan(&f)
			known[fileKey(ctx, f)] = true
			return err
		}); err != nil {
			errs = append(errs, err)
			continue
		}
		for _, key := range keys {
			if known[key] {
				continue
			}
			info, err := c.files.Stat(key)
			if errors.Is(err, os.ErrNotExist) || (err == nil && c.now().Sub(info.ModTime()) < time.Hour) {
				continue // being uploaded
			}
			errs = append(errs, err, c.files.Delete(ctx, key))
		}
	}
	return errors.Join(errs...)
}

// about and erase are the CRM's part in what the GDPR asks for.
func (c *CRM) about(ctx context.Context, customer, contact string) (any, error) {
	where, args := ` WHERE tenant_id = $1 AND customer_id = $2`, []any{tenantOf(ctx), customer}
	if contact != "" {
		where, args = where+` AND contact_id = $3`, append(args, contact)
	}
	entries := []map[string]any{}
	if err := c.scan(ctx, c.db, `SELECT `+entryColumns+` FROM crm_entries`+where+` ORDER BY at_ms, id`, args, func(rows *sql.Rows) error {
		e, err := scanEntry(rows)
		entries = append(entries, map[string]any{"kind": e.Kind, "text": e.Text, "at": e.At, "data": e.Data})
		return err
	}); err != nil || contact != "" {
		return map[string]any{"timeline": entries}, err
	}
	deals, followUps := []map[string]any{}, []map[string]any{}
	if err := c.scan(ctx, c.db, `SELECT `+dealColumns+` FROM crm_deals`+where+` ORDER BY created_ms, id`, args, func(rows *sql.Rows) error {
		d, err := scanDeal(rows)
		deals = append(deals, map[string]any{"name": d.Name, "value": amount(d), "status": d.Status, "closes": d.Closes, "created": d.Created})
		return err
	}); err != nil {
		return nil, err
	}
	err := c.scan(ctx, c.db, `SELECT `+followUpColumns+` FROM crm_followups`+where+` ORDER BY due, id`, args, func(rows *sql.Rows) error {
		f, err := scanFollowUp(rows)
		followUps = append(followUps, map[string]any{"what": f.What, "due": f.Due, "done": !f.Done.IsZero()})
		return err
	})
	return map[string]any{"timeline": entries, "deals": deals, "followUps": followUps}, err
}

func (c *CRM) erase(ctx context.Context, tx *sql.Tx, customer, contact string) error {
	var queries []string
	args := []any{tenantOf(ctx), customer}
	if contact != "" {
		// Email to the person is about them; a note from a call with them
		// is about the business.
		args = append(args, contact)
		queries = []string{
			`DELETE FROM crm_entries WHERE tenant_id = $1 AND customer_id = $2 AND contact_id = $3 AND kind = 'email'`,
			`UPDATE crm_entries SET contact_id = '' WHERE tenant_id = $1 AND customer_id = $2 AND contact_id = $3`,
		}
	} else {
		queries = []string{
			`DELETE FROM crm_files WHERE tenant_id = $1 AND entry_id IN (SELECT id FROM crm_entries WHERE customer_id = $2 AND tenant_id = crm_files.tenant_id)`,
			`DELETE FROM crm_entries WHERE tenant_id = $1 AND customer_id = $2`,
			`DELETE FROM crm_followups WHERE tenant_id = $1 AND customer_id = $2`,
			`DELETE FROM crm_deals WHERE tenant_id = $1 AND customer_id = $2`,
		}
	}
	for _, q := range queries {
		if err := c.exec(ctx, tx, q, args...); err != nil {
			return err
		}
	}
	return nil
}
