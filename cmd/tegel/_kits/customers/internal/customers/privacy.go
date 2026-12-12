package customers

import (
	"context"
	"database/sql"
	"slices"

	"github.com/iszla/tegel/kits/customers/internal/workspace"
)

// About collects everything the service's kits hold about a customer, or
// about one contact of theirs, to hand to the person it is about. Needs
// PermErase.
func (c *Customers) About(ctx context.Context, customer, contact string) (map[string]any, error) {
	if err := c.ws.Can(ctx, PermErase); err != nil {
		return nil, err
	}
	x, err := c.get(ctx, customer)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	if contact == "" {
		dto := toDTO(x)
		fields, err := c.fields(ctx)
		if err != nil {
			return nil, err
		}
		values := map[string]string{} // named, not by id
		for _, f := range fields {
			if v := x.Values[f.ID]; v != "" {
				values[f.Name] = v
			}
		}
		dto.Values = values
		out["customer"] = dto
	} else {
		i := slices.IndexFunc(x.Contacts, func(p Contact) bool { return p.ID == contact })
		if i < 0 {
			return nil, workspace.ErrNotFound
		}
		out["contact"], out["customer"] = customersContactDTO(x.Contacts[i]), x.Name
	}
	for _, r := range c.records {
		if r.Export == nil {
			continue
		}
		v, err := r.Export(ctx, customer, contact)
		if err != nil {
			return nil, err
		}
		if v != nil {
			out[r.Name] = v
		}
	}
	c.record(ctx, "customers.exported", target(customer, contact), nil)
	return out, nil
}

// Erase deletes everything the service's kits hold about a customer, or
// about one contact of theirs. It is refused, and nothing is deleted, when
// a kit must keep its records. A customer needs PermErase, a contact
// PermEdit. Free text that mentions the person elsewhere isn't found.
func (c *Customers) Erase(ctx context.Context, customer, contact string) error {
	perm := PermErase
	if contact != "" {
		perm = PermEdit
	}
	if err := c.ws.Can(ctx, perm); err != nil {
		return err
	}
	x, err := c.get(ctx, customer)
	if err != nil {
		return err
	}
	if contact != "" && !slices.ContainsFunc(x.Contacts, func(p Contact) bool { return p.ID == contact }) {
		return workspace.ErrNotFound
	}
	err = c.db.Tx(ctx, func(tx *sql.Tx) error {
		for _, r := range c.records {
			if r.Keep != nil {
				if err := r.Keep(ctx, tx, customer, contact); err != nil {
					return err
				}
			}
		}
		for _, r := range c.records {
			if r.Erase != nil {
				if err := r.Erase(ctx, tx, customer, contact); err != nil {
					return err
				}
			}
		}
		if contact != "" {
			if err := c.execAll(ctx, tx, []string{`DELETE FROM customers_contacts WHERE tenant_id = $1 AND id = $2`}, tenantOf(ctx), contact); err != nil {
				return err
			}
			if err := c.reindexContacts(ctx, tx, customer); err != nil {
				return err
			}
			return c.changed(ctx, tx, Change{Customer: customer, Name: x.Name, Action: Updated, At: c.now()})
		}
		if err := c.execAll(ctx, tx, []string{
			`DELETE FROM customers_contacts WHERE tenant_id = $1 AND customer_id = $2`,
			`DELETE FROM customers_tags WHERE tenant_id = $1 AND customer_id = $2`,
			`DELETE FROM customers_values WHERE tenant_id = $1 AND customer_id = $2`,
			`DELETE FROM customers WHERE tenant_id = $1 AND id = $2`,
		}, tenantOf(ctx), customer); err != nil {
			return err
		}
		return c.changed(ctx, tx, Change{Customer: customer, Name: x.Name, Action: Erased, At: c.now()})
	})
	if err == nil {
		c.record(ctx, "customers.erased", target(customer, contact), nil) // ids only: the log is kept
	}
	return err
}

func target(customer, contact string) string {
	if contact != "" {
		return "contact:" + contact
	}
	return "customer:" + customer
}
