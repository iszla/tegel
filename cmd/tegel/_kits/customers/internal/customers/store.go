package customers

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/iszla/tegel/kits/customers/internal/workspace"
	"github.com/iszla/tegel/modules/db"
)

const columns = `id, kind, name, number, vat_number, email, phone, website, address, postcode, city, country, language, owner_id, version, archived_ms, created_ms, updated_ms`

type scanner interface{ Scan(dest ...any) error }

func scanCustomer(row scanner) (Customer, error) {
	var x Customer
	var archived, created, updated int64
	err := row.Scan(&x.ID, &x.Kind, &x.Name, &x.Number, &x.VATNumber, &x.Email, &x.Phone, &x.Website, &x.Address, &x.Postcode, &x.City, &x.Country,
		&x.Language, &x.Owner, &x.Version, &archived, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		err = workspace.ErrNotFound
	}
	x.Archived, x.Created, x.Updated = archived > 0, time.UnixMilli(created), time.UnixMilli(updated)
	x.Tags, x.Values = []string{}, map[string]string{}
	return x, err
}

// Get returns a customer with everything about it.
func (c *Customers) Get(ctx context.Context, id string) (Customer, error) {
	if err := c.ws.Can(ctx, PermView); err != nil {
		return Customer{}, err
	}
	return c.get(ctx, id)
}

func (c *Customers) get(ctx context.Context, id string) (Customer, error) {
	x, err := scanCustomer(c.db.QueryRowContext(ctx, c.q(`SELECT `+columns+` FROM customers WHERE tenant_id = $1 AND id = $2`), tenantOf(ctx), id))
	if err != nil {
		return x, err
	}
	list := []Customer{x}
	if err := c.fill(ctx, list); err != nil {
		return x, err
	}
	err = c.scan(ctx, `SELECT id, name, title, email, phone FROM customers_contacts WHERE tenant_id = $1 AND customer_id = $2 ORDER BY created_ms, id`,
		[]any{tenantOf(ctx), id}, func(rows *sql.Rows) error {
			var p Contact
			err := rows.Scan(&p.ID, &p.Name, &p.Title, &p.Email, &p.Phone)
			list[0].Contacts = append(list[0].Contacts, p)
			return err
		})
	return list[0], err
}

// fill reads the tags and own fields of customers, some hundred at a time.
func (c *Customers) fill(ctx context.Context, list []Customer) error {
	for len(list) > 0 {
		part := list[:min(len(list), 500)]
		list = list[len(part):]
		at := map[string]int{}
		args := []any{tenantOf(ctx)}
		marks := make([]string, len(part))
		for i, x := range part {
			at[x.ID] = i
			args = append(args, x.ID)
			marks[i] = "$" + strconv.Itoa(len(args))
		}
		in := ` WHERE tenant_id = $1 AND customer_id IN (` + strings.Join(marks, ", ") + `)`
		if err := c.scan(ctx, `SELECT customer_id, tag FROM customers_tags`+in+` ORDER BY tag`, args, func(rows *sql.Rows) error {
			var id, tag string
			err := rows.Scan(&id, &tag)
			part[at[id]].Tags = append(part[at[id]].Tags, tag)
			return err
		}); err != nil {
			return err
		}
		if err := c.scan(ctx, `SELECT customer_id, field_id, value FROM customers_values`+in, args, func(rows *sql.Rows) error {
			var id, field, value string
			err := rows.Scan(&id, &field, &value)
			part[at[id]].Values[field] = value
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}

// Filter chooses customers. Empty fields don't limit.
type Filter struct {
	Q, Kind, Tag, Owner string
	Archived            bool
	Sort                string // "name" (default), "updated" or "created", latest first
	Offset, Limit       int
}

func (c *Customers) where(ctx context.Context, f Filter) (string, []any) {
	w, args := ` FROM customers WHERE tenant_id = $1`, []any{tenantOf(ctx)}
	add := func(cond, v string) {
		if v != "" {
			args = append(args, v)
			w += fmt.Sprintf(cond, "$"+strconv.Itoa(len(args)))
		}
	}
	if f.Archived {
		w += ` AND archived_ms > 0`
	} else {
		w += ` AND archived_ms = 0`
	}
	add(` AND kind = %s`, f.Kind)
	add(` AND owner_id = %s`, f.Owner)
	for word := range strings.FieldsSeq(f.Q) {
		add(` AND search LIKE %s ESCAPE '\'`, like(word))
	}
	if f.Tag != "" {
		args = append(args, tenantOf(ctx), strings.ToLower(f.Tag))
		w += fmt.Sprintf(` AND id IN (SELECT customer_id FROM customers_tags WHERE tenant_id = $%d AND tag = $%d)`, len(args)-1, len(args))
	}
	return w, args
}

// List returns a page of customers, without their contacts, and how many
// there are in all.
func (c *Customers) List(ctx context.Context, f Filter) ([]Customer, int, error) {
	if err := c.ws.Can(ctx, PermView); err != nil {
		return nil, 0, err
	}
	where, args := c.where(ctx, f)
	var total int
	if err := c.db.QueryRowContext(ctx, c.q(`SELECT COUNT(*)`+where), args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	out, err := c.page(ctx, f, where, args)
	return out, total, err
}

func (c *Customers) page(ctx context.Context, f Filter, where string, args []any) ([]Customer, error) {
	order := ` ORDER BY sort_key`
	if c.db.Dialect() == db.Postgres {
		order += ` COLLATE "C"` // the key is made for byte order
	}
	switch f.Sort {
	case "updated":
		order = ` ORDER BY updated_ms DESC`
	case "created":
		order = ` ORDER BY created_ms DESC`
	}
	if f.Limit <= 0 {
		f.Limit = 50
	}
	out := []Customer{}
	if err := c.scan(ctx, `SELECT `+columns+where+order+`, id LIMIT `+strconv.Itoa(f.Limit)+` OFFSET `+strconv.Itoa(max(f.Offset, 0)), args, func(rows *sql.Rows) error {
		x, err := scanCustomer(rows)
		out = append(out, x)
		return err
	}); err != nil {
		return nil, err
	}
	return out, c.fill(ctx, out)
}

// Tags lists the tags in use, the most used first.
func (c *Customers) Tags(ctx context.Context) ([]string, error) {
	if err := c.ws.Can(ctx, PermView); err != nil {
		return nil, err
	}
	out := []string{}
	err := c.scan(ctx, `SELECT tag, COUNT(*) FROM customers_tags WHERE tenant_id = $1 GROUP BY tag ORDER BY COUNT(*) DESC, tag LIMIT 500`, []any{tenantOf(ctx)}, func(rows *sql.Rows) error {
		var tag string
		var n int
		err := rows.Scan(&tag, &n)
		out = append(out, tag)
		return err
	})
	return out, err
}

// Like finds customers that may be the same as x: with its number, email or
// name. x itself and archived ones count too, so nobody is added twice.
func (c *Customers) Like(ctx context.Context, x Customer) ([]Customer, error) {
	if err := c.ws.Can(ctx, PermView); err != nil {
		return nil, err
	}
	if now := c.now(); x.Number != "" {
		x.Country, x.Kind, x.VATNumber = "SE", KindCompany, ""
		_ = checkNumbers(&x, now) // half a number finds nothing
	}
	var or []string
	args := []any{tenantOf(ctx)}
	for _, cond := range [][2]string{{"number", strings.TrimSpace(x.Number)}, {"email", strings.ToLower(strings.TrimSpace(x.Email))}, {"sort_key", sortKey(x.Name)}} {
		if cond[1] != "" {
			args = append(args, cond[1])
			or = append(or, cond[0]+" = $"+strconv.Itoa(len(args)))
		}
	}
	out := []Customer{}
	if len(or) == 0 {
		return out, nil
	}
	err := c.scan(ctx, `SELECT `+columns+` FROM customers WHERE tenant_id = $1 AND (`+strings.Join(or, " OR ")+`) ORDER BY created_ms, id LIMIT 5`, args, func(rows *sql.Rows) error {
		y, err := scanCustomer(rows)
		out = append(out, y)
		return err
	})
	return out, err
}

// Create adds a customer with its contacts and returns its id. Set x.Created
// for one that was added earlier, in another system.
func (c *Customers) Create(ctx context.Context, x Customer) (string, error) {
	if err := c.ws.Can(ctx, PermEdit); err != nil {
		return "", err
	}
	fields, err := c.fields(ctx)
	if err != nil {
		return "", err
	}
	if err := c.check(&x, fields); err != nil {
		return "", err
	}
	if err := c.checkOwner(ctx, x.Owner); err != nil {
		return "", err
	}
	for i := range x.Contacts {
		if err := checkContact(&x.Contacts[i]); err != nil {
			return "", err
		}
	}
	err = c.db.Tx(ctx, func(tx *sql.Tx) error {
		if err := c.insert(ctx, tx, &x); err != nil {
			return err
		}
		return c.raise(ctx, tx, eventCreated, x)
	})
	return x.ID, err
}

func (c *Customers) insert(ctx context.Context, tx *sql.Tx, x *Customer) error {
	x.ID = newID("cus_")
	if now := c.now(); x.Created.IsZero() || x.Created.After(now) {
		x.Created = now
	}
	at := x.Created.UnixMilli()
	if _, err := tx.ExecContext(ctx, c.q(`INSERT INTO customers (tenant_id, id, kind, name, number, vat_number, email, phone, website, address, postcode, city, country, language, owner_id, sort_key, search, version, created_ms, updated_ms)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, 1, $18, $19)`),
		tenantOf(ctx), x.ID, x.Kind, x.Name, x.Number, x.VATNumber, x.Email, x.Phone, x.Website, x.Address, x.Postcode, x.City, x.Country, x.Language, x.Owner,
		sortKey(x.Name), "", at, at); err != nil {
		return err
	}
	for i := range x.Contacts {
		x.Contacts[i].ID = newID("con_")
		if err := c.insertContact(ctx, tx, x.ID, x.Contacts[i]); err != nil {
			return err
		}
	}
	if err := c.writeParts(ctx, tx, x); err != nil {
		return err
	}
	return c.changed(ctx, tx, Change{Customer: x.ID, Name: x.Name, Action: Created, At: x.Created})
}

// writeParts replaces a customer's tags and own fields, and what a search
// looks in.
func (c *Customers) writeParts(ctx context.Context, tx *sql.Tx, x *Customer) error {
	if err := c.execAll(ctx, tx, []string{
		`DELETE FROM customers_tags WHERE tenant_id = $1 AND customer_id = $2`,
		`DELETE FROM customers_values WHERE tenant_id = $1 AND customer_id = $2`,
	}, tenantOf(ctx), x.ID); err != nil {
		return err
	}
	for _, tag := range x.Tags {
		if _, err := tx.ExecContext(ctx, c.q(`INSERT INTO customers_tags (tenant_id, customer_id, tag) VALUES ($1, $2, $3)`), tenantOf(ctx), x.ID, tag); err != nil {
			return err
		}
	}
	for field, v := range x.Values {
		if _, err := tx.ExecContext(ctx, c.q(`INSERT INTO customers_values (tenant_id, customer_id, field_id, value) VALUES ($1, $2, $3, $4)`), tenantOf(ctx), x.ID, field, v); err != nil {
			return err
		}
	}
	return c.reindex(ctx, tx, *x)
}

// reindex writes what a search looks in. x needs its contacts.
func (c *Customers) reindex(ctx context.Context, tx *sql.Tx, x Customer) error {
	parts := []string{x.Name, x.Number, digits(x.Number), x.VATNumber, x.Email, digits(x.Phone), x.Phone, x.City, strings.Join(x.Tags, " ")}
	for _, p := range x.Contacts {
		parts = append(parts, p.Name, p.Email, digits(p.Phone), p.Phone)
	}
	_, err := tx.ExecContext(ctx, c.q(`UPDATE customers SET search = $1 WHERE tenant_id = $2 AND id = $3`), strings.ToLower(strings.Join(parts, "\n")), tenantOf(ctx), x.ID)
	return err
}

// Update changes a customer, all but its contacts. x.Version is the version
// the change was made from; somebody else's change in between is refused.
func (c *Customers) Update(ctx context.Context, x Customer) error {
	if err := c.ws.Can(ctx, PermEdit); err != nil {
		return err
	}
	old, err := c.get(ctx, x.ID)
	if err != nil {
		return err
	}
	fields, err := c.fields(ctx)
	if err != nil {
		return err
	}
	if err := c.check(&x, fields); err != nil {
		return err
	}
	if x.Owner != old.Owner {
		if err := c.checkOwner(ctx, x.Owner); err != nil {
			return err
		}
	}
	x.Contacts = old.Contacts
	return c.db.Tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, c.q(`UPDATE customers SET kind = $1, name = $2, number = $3, vat_number = $4, email = $5, phone = $6, website = $7, address = $8, postcode = $9, city = $10, country = $11, language = $12, owner_id = $13, sort_key = $14, updated_ms = $15, version = version + 1
WHERE tenant_id = $16 AND id = $17 AND version = $18`),
			x.Kind, x.Name, x.Number, x.VATNumber, x.Email, x.Phone, x.Website, x.Address, x.Postcode, x.City, x.Country, x.Language, x.Owner, sortKey(x.Name), c.now().UnixMilli(),
			tenantOf(ctx), x.ID, x.Version)
		if err := conflict(res, err); err != nil {
			return err
		}
		if err := c.writeParts(ctx, tx, &x); err != nil {
			return err
		}
		return c.changed(ctx, tx, Change{Customer: x.ID, Name: x.Name, Action: Updated, At: c.now()})
	})
}

// conflict turns an update that found no row with its version into a refusal.
func conflict(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		err = workspace.Refuse(workspace.ErrConflict, "customers.changed")
	}
	return err
}

// Archive hides a customer from lists and searches, or brings it back.
func (c *Customers) Archive(ctx context.Context, id string, archived bool) error {
	if err := c.ws.Can(ctx, PermEdit); err != nil {
		return err
	}
	x, err := c.get(ctx, id)
	if err != nil {
		return err
	}
	var at int64
	action := Restored
	if archived {
		at, action = c.now().UnixMilli(), Archived
	}
	return c.db.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, c.q(`UPDATE customers SET archived_ms = $1, version = version + 1 WHERE tenant_id = $2 AND id = $3`), at, tenantOf(ctx), id); err != nil {
			return err
		}
		return c.changed(ctx, tx, Change{Customer: id, Name: x.Name, Action: action, At: c.now()})
	})
}

func (c *Customers) insertContact(ctx context.Context, tx *sql.Tx, customer string, p Contact) error {
	_, err := tx.ExecContext(ctx, c.q(`INSERT INTO customers_contacts (tenant_id, id, customer_id, name, title, email, phone, created_ms) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`),
		tenantOf(ctx), p.ID, customer, p.Name, p.Title, p.Email, p.Phone, c.now().UnixMilli())
	return err
}

// SetContact adds a person at a customer (without an id) or changes one,
// and returns their id.
func (c *Customers) SetContact(ctx context.Context, customer string, p Contact) (string, error) {
	if err := c.ws.Can(ctx, PermEdit); err != nil {
		return "", err
	}
	if err := checkContact(&p); err != nil {
		return "", err
	}
	x, err := c.get(ctx, customer)
	if err != nil {
		return "", err
	}
	err = c.db.Tx(ctx, func(tx *sql.Tx) error {
		if p.ID == "" {
			p.ID = newID("con_")
			if err := c.insertContact(ctx, tx, customer, p); err != nil {
				return err
			}
		} else {
			res, err := tx.ExecContext(ctx, c.q(`UPDATE customers_contacts SET name = $1, title = $2, email = $3, phone = $4 WHERE tenant_id = $5 AND customer_id = $6 AND id = $7`),
				p.Name, p.Title, p.Email, p.Phone, tenantOf(ctx), customer, p.ID)
			if err != nil {
				return err
			}
			if n, err := res.RowsAffected(); err != nil || n == 0 {
				return errors.Join(err, workspace.ErrNotFound)
			}
		}
		if err := c.reindexContacts(ctx, tx, customer); err != nil {
			return err
		}
		return c.changed(ctx, tx, Change{Customer: customer, Name: x.Name, Action: Updated, At: c.now()})
	})
	return p.ID, err
}

// reindexContacts follows a change to a customer's contacts, read inside tx.
func (c *Customers) reindexContacts(ctx context.Context, tx *sql.Tx, customer string) error {
	x, err := scanCustomer(tx.QueryRowContext(ctx, c.q(`SELECT `+columns+` FROM customers WHERE tenant_id = $1 AND id = $2`), tenantOf(ctx), customer))
	if err != nil {
		return err
	}
	texts := func(query string, n int) ([][]string, error) {
		rows, err := tx.QueryContext(ctx, c.q(query), tenantOf(ctx), customer)
		if err != nil {
			return nil, err
		}
		defer func() { _ = rows.Close() }()
		var out [][]string
		for rows.Next() {
			row, dest := make([]string, n), make([]any, n)
			for i := range row {
				dest[i] = &row[i]
			}
			if err := rows.Scan(dest...); err != nil {
				return nil, err
			}
			out = append(out, row)
		}
		return out, rows.Err()
	}
	tags, err := texts(`SELECT tag FROM customers_tags WHERE tenant_id = $1 AND customer_id = $2`, 1)
	if err != nil {
		return err
	}
	for _, t := range tags {
		x.Tags = append(x.Tags, t[0])
	}
	people, err := texts(`SELECT name, email, phone FROM customers_contacts WHERE tenant_id = $1 AND customer_id = $2`, 3)
	if err != nil {
		return err
	}
	for _, p := range people {
		x.Contacts = append(x.Contacts, Contact{Name: p[0], Email: p[1], Phone: p[2]})
	}
	return c.reindex(ctx, tx, x)
}

// find and findContacts answer the workspace's search.
func (c *Customers) find(ctx context.Context, q string, limit int) ([]workspace.Hit, error) {
	f := Filter{Q: q, Limit: limit}
	where, args := c.where(ctx, f)
	list, err := c.page(ctx, f, where, args)
	out := make([]workspace.Hit, len(list))
	for i, x := range list {
		out[i] = workspace.Hit{Title: x.Name, Detail: x.City, Path: "customers/" + x.ID}
	}
	return out, err
}

func (c *Customers) findContacts(ctx context.Context, q string, limit int) ([]workspace.Hit, error) {
	var out []workspace.Hit
	// The customer's search text holds its contacts in lowercase, which
	// SQLite can't make of å itself; the names are compared here.
	where, args := c.where(ctx, Filter{Q: q})
	args = append([]any{tenantOf(ctx)}, args...)
	inner := placeholder.ReplaceAllStringFunc(`SELECT id`+where, func(p string) string {
		n, _ := strconv.Atoi(p[1:])
		return "$" + strconv.Itoa(n+1)
	})
	args = append(args, tenantOf(ctx))
	err := c.scan(ctx, `SELECT p.name, p.email, x.name, x.id FROM customers_contacts p JOIN customers x ON x.tenant_id = p.tenant_id AND x.id = p.customer_id
WHERE p.tenant_id = $1 AND p.customer_id IN (`+inner+`) AND x.tenant_id = $`+strconv.Itoa(len(args))+` ORDER BY p.name, p.id LIMIT 500`, args, func(rows *sql.Rows) error {
		var name, email, customer, id string
		if err := rows.Scan(&name, &email, &customer, &id); err != nil {
			return err
		}
		text := strings.ToLower(name + "\n" + email)
		for word := range strings.FieldsSeq(strings.ToLower(q)) {
			if !strings.Contains(text, word) {
				return nil
			}
		}
		if len(out) < limit {
			out = append(out, workspace.Hit{Title: name, Detail: customer, Path: "customers/" + id})
		}
		return nil
	})
	return out, err
}
