// Package customers keeps the companies and people a business deals with.
// Other kits, such as a CRM or invoicing, build on it (ADR-0024).
package customers

import (
	"context"
	"crypto/rand"
	"database/sql"
	"embed"
	"encoding/json"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/kits/customers/internal/workspace"
	"github.com/iszla/tegel/modules/audit"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/tenant"
)

// Permissions. Changing the fields needs workspace.PermAdmin.
const (
	PermView = "customers.view"
	PermEdit = "customers.edit"
	// PermErase lets somebody take out or erase everything about a person.
	// Only owners have it from the start.
	PermErase = "customers.erase"
)

// Kinds of customers.
const (
	KindCompany = "company"
	KindPerson  = "person"
)

// Customer is a company or a person.
type Customer struct {
	ID, Kind, Name string
	// Number is a company number; Swedish ones are checked.
	Number, VATNumber       string
	Email, Phone, Website   string
	Address, Postcode, City string
	Country                 string // two letters, SE
	Language                string // of what they are sent; "": the company's
	Owner                   string // user id of the member who looks after them
	Tags                    []string
	Values                  map[string]string // of the company's own fields, by id
	Contacts                []Contact
	Version                 int64
	Archived                bool
	Created, Updated        time.Time
}

// Contact is a person at a customer.
type Contact struct {
	ID, Name, Title, Email, Phone string
}

// Records are what another kit keeps about customers: its part in taking
// out and erasing everything about somebody. With a contact's id it is only
// about that person, else about the whole customer. Every func is optional.
type Records struct {
	// Name is the records' key in an export: "deals".
	Name string
	// Export returns the records, for JSON.
	Export func(ctx context.Context, customer, contact string) (any, error)
	// Keep refuses an erasure with workspace.Refuse(workspace.ErrConflict, …)
	// when the records must be kept, such as invoices.
	Keep func(ctx context.Context, tx *sql.Tx, customer, contact string) error
	// Erase deletes the records, or what they say about the person.
	Erase func(ctx context.Context, tx *sql.Tx, customer, contact string) error
}

// What happened to a customer.
const (
	Created  = "created"
	Updated  = "updated" // also its contacts
	Archived = "archived"
	Restored = "restored"
	Erased   = "erased"
)

// Change is something that happened to a customer.
type Change struct {
	Customer, Name, Action string
	At                     time.Time
}

// Customers is the wired kit.
type Customers struct {
	ws      *workspace.Workspace
	db      *db.DB
	log     *slog.Logger
	now     func() time.Time
	records []Records
	watch   []func(ctx context.Context, tx *sql.Tx, ch Change) error
}

//go:embed locales/*.yaml
var locales embed.FS

// New wires the kit into the workspace.
func New(app *core.App, ws *workspace.Workspace) *Customers {
	c := &Customers{ws: ws, db: ws.DB, log: app.Logger("customers"), now: time.Now}
	ws.AddTexts(locales)
	ws.Allow(workspace.Owner, PermErase)
	ws.Allow(workspace.Staff, PermView, PermEdit)
	ws.Allow(workspace.Accountant, PermView)
	ws.Search(workspace.Source{Kind: "customer", Perm: PermView, Find: c.find})
	ws.Search(workspace.Source{Kind: "contact", Perm: PermView, Find: c.findContacts})
	c.wireAutomations()
	c.wireTools()
	if ws.API != nil {
		c.registerAPI(ws.API)
	}
	return c
}

// Hold adds another kit's records. Call it from the kit's New.
func (c *Customers) Hold(r Records) { c.records = append(c.records, r) }

// OnChange calls fn inside the transaction of every change to a customer; an
// error undoes the change. Call it from the kit's New.
func (c *Customers) OnChange(fn func(ctx context.Context, tx *sql.Tx, ch Change) error) {
	c.watch = append(c.watch, fn)
}

func (c *Customers) changed(ctx context.Context, tx *sql.Tx, ch Change) error {
	for _, fn := range c.watch {
		if err := fn(ctx, tx, ch); err != nil {
			return err
		}
	}
	return nil
}

// Names returns the names of customers, for another kit's lists. The caller
// has checked what the reader may see. Unknown ids are left out.
func (c *Customers) Names(ctx context.Context, ids []string) (map[string]string, error) {
	out := map[string]string{}
	for part := range slices.Chunk(ids, 500) {
		args, marks := []any{tenantOf(ctx)}, []string{}
		for _, id := range part {
			args = append(args, id)
			marks = append(marks, c.db.Dialect().Placeholder(len(args)))
		}
		if err := c.scan(ctx, `SELECT id, name FROM customers WHERE tenant_id = $1 AND id IN (`+strings.Join(marks, ", ")+`)`, args, func(rows *sql.Rows) error {
			var id, name string
			err := rows.Scan(&id, &name)
			out[id] = name
			return err
		}); err != nil {
			return nil, err
		}
	}
	return out, nil
}

var placeholder = regexp.MustCompile(`\$\d+`)

// q rewrites $n placeholders for SQLite. They must appear in argument
// order, each once.
func (c *Customers) q(query string) string {
	if c.db.Dialect() == db.Postgres {
		return query
	}
	return placeholder.ReplaceAllString(query, "?")
}

func newID(prefix string) string { return prefix + strings.ToLower(rand.Text()) }

// like is a LIKE pattern for text containing s. Use with ESCAPE '\'.
func like(s string) string {
	return "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.ToLower(s)) + "%"
}

// sortKey sorts å, ä and ö last, as Swedish does, whatever the database's
// own order is. Two names with the same key are the same name.
func sortKey(name string) string {
	return strings.NewReplacer("å", "{", "ä", "|", "ö", "}", "é", "e", "è", "e", "ü", "y").Replace(strings.ToLower(strings.Join(strings.Fields(name), " ")))
}

func (c *Customers) record(ctx context.Context, action, target string, data map[string]any) {
	if c.ws.Audit == nil {
		return
	}
	if err := c.ws.Audit.Record(ctx, audit.Event{Action: action, Actor: workspace.UserID(ctx), Target: target, Data: data}); err != nil {
		c.log.ErrorContext(ctx, "audit record failed", "action", action, "err", err)
	}
}

// scan runs query and calls each for every row.
func (c *Customers) scan(ctx context.Context, query string, args []any, each func(rows *sql.Rows) error) error {
	rows, err := c.db.QueryContext(ctx, c.q(query), args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := each(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (c *Customers) execAll(ctx context.Context, tx *sql.Tx, queries []string, args ...any) error {
	for _, q := range queries {
		if _, err := tx.ExecContext(ctx, c.q(q), args...); err != nil {
			return err
		}
	}
	return nil
}

func jsonText(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err) // strings only
	}
	return string(b)
}

func tenantOf(ctx context.Context) string { return tenant.From(ctx) }
