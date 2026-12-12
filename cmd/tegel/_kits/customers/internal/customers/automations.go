package customers

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"github.com/iszla/tegel/kits/customers/internal/workspace"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/automations"
)

// Subject is the id of customers among the automations' records. Another
// kit's records that are about one say so with it, and have the customer's
// id among their values, as "customer_id".
const Subject = "customer"

// What rules can wait for. Those from an import have an event of their own,
// so that a rule that welcomes new customers doesn't write to all of them.
const (
	eventCreated  = "customer.created"
	eventImported = "customer.imported"
)

func (c *Customers) wireAutomations() {
	text := func(id string) automations.Field {
		return automations.Field{ID: id, Label: "customers.column_" + id, Kind: automations.Text}
	}
	c.ws.Automate(workspace.Automation{
		Subjects: []automations.Subject{{ID: Subject, Label: "customers.subject", Load: c.load, Fields: []automations.Field{
			text("name"),
			{ID: "kind", Label: "customers.column_kind", Kind: automations.Choice, Options: c.kinds},
			text("city"), text("country"), text("email"), text("tags"),
			{ID: "owner", Label: "customers.responsible", Ref: "customers.ref_responsible", Kind: automations.Person},
		}}},
		Events: []automations.EventType{
			{ID: eventCreated, Label: "customers.event_created", Subject: Subject, Perm: PermView},
			{ID: eventImported, Label: "customers.event_imported", Subject: Subject, Perm: PermView},
		},
		Actions: []automations.ActionType{{
			ID: "customer.tag", Label: "customers.action_tag", Subjects: []string{Subject},
			Params: []automations.Field{{ID: "tag", Label: "customers.param_tag", Kind: automations.Text, Required: true}},
			Run: func(ctx context.Context, call automations.Call) error {
				return c.Tag(ctx, call.ID(Subject), call.Params["tag"])
			},
		}},
		Records: map[string]func(context.Context, []string) (map[string]workspace.Hit, error){Subject: func(ctx context.Context, ids []string) (map[string]workspace.Hit, error) {
			if err := c.ws.Can(ctx, PermView); err != nil {
				return nil, err
			}
			names, err := c.Names(ctx, ids)
			out := map[string]workspace.Hit{}
			for id, name := range names {
				out[id] = workspace.Hit{Title: name, Path: "customers/" + id}
			}
			return out, err
		}},
	})
}

func (c *Customers) kinds(ctx context.Context) ([]automations.Item, error) {
	t := c.ws.Texts.For(ctx)
	return []automations.Item{{ID: KindCompany, Name: t.T("customers.kind_company")}, {ID: KindPerson, Name: t.T("customers.kind_person")}}, nil
}

func values(x Customer) automations.Values {
	return automations.Values{"name": x.Name, "kind": x.Kind, "city": x.City, "country": x.Country, "email": x.Email, "tags": x.Tags, "owner": x.Owner}
}

// load is a customer's values as a text shows them.
func (c *Customers) load(ctx context.Context, id string) (automations.Values, error) {
	x, err := c.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	v := values(x)
	v["kind"] = automations.Shown{Value: x.Kind, Text: c.ws.Texts.For(ctx).T("customers.kind_" + x.Kind)}
	if x.Owner != "" {
		p, err := c.ws.Person(ctx, x.Owner)
		if err != nil {
			return nil, err
		}
		v["owner"] = automations.Shown{Value: x.Owner, Text: p.Name}
	}
	return v, nil
}

func (c *Customers) raise(ctx context.Context, tx *sql.Tx, event string, x Customer) error {
	return c.ws.Raise(ctx, tx, automations.Event{Type: event, Record: x.ID, Scope: authz.All, Values: values(x)})
}

// Tag gives a customer one more tag.
func (c *Customers) Tag(ctx context.Context, id, tag string) error {
	for try := 0; ; try++ {
		x, err := c.Get(ctx, id)
		if err != nil {
			return err
		}
		if slices.Contains(x.Tags, strings.ToLower(strings.TrimSpace(tag))) {
			return nil
		}
		x.Tags = append(x.Tags, tag)
		// Somebody else's change in between isn't in the way of a tag.
		if err = c.Update(ctx, x); !errors.Is(err, workspace.ErrConflict) || try == 5 {
			return err
		}
	}
}

// In reads a customer's name, email address, tags and the like through
// another kit's transaction, without contacts and own fields. The caller has
// checked what the reader may see.
func (c *Customers) In(ctx context.Context, tx *sql.Tx, id string) (Customer, error) {
	x, err := scanCustomer(tx.QueryRowContext(ctx, c.q(`SELECT `+columns+` FROM customers WHERE tenant_id = $1 AND id = $2`), tenantOf(ctx), id))
	if err != nil {
		return x, err
	}
	rows, err := tx.QueryContext(ctx, c.q(`SELECT tag FROM customers_tags WHERE tenant_id = $1 AND customer_id = $2 ORDER BY tag`), tenantOf(ctx), id)
	if err != nil {
		return x, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var tag string
		if err := rows.Scan(&tag); err != nil {
			return x, err
		}
		x.Tags = append(x.Tags, tag)
	}
	return x, rows.Err()
}
