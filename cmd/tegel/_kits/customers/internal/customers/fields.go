package customers

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/iszla/tegel/kits/customers/internal/workspace"
)

// Kinds of fields.
const (
	FieldText   = "text"
	FieldNumber = "number"
	FieldDate   = "date" // 2026-12-31
	FieldChoice = "choice"
)

const maxFields = 50

// Field is one of the company's own fields on customers.
type Field struct {
	ID, Name, Kind string
	// Choices are the values of a choice field.
	Choices []string
}

// Fields lists the company's fields in their order.
func (c *Customers) Fields(ctx context.Context) ([]Field, error) {
	if err := c.ws.Can(ctx, PermView); err != nil {
		return nil, err
	}
	return c.fields(ctx)
}

func (c *Customers) fields(ctx context.Context) ([]Field, error) {
	var out []Field
	err := c.scan(ctx, `SELECT id, name, kind, choices FROM customers_fields WHERE tenant_id = $1 ORDER BY position, id`, []any{tenantOf(ctx)}, func(rows *sql.Rows) error {
		var f Field
		var choices string
		if err := rows.Scan(&f.ID, &f.Name, &f.Kind, &choices); err != nil {
			return err
		}
		out = append(out, f)
		return json.Unmarshal([]byte(choices), &out[len(out)-1].Choices)
	})
	return out, err
}

// SetFields replaces the list of fields. One without an id is new, one left
// out is deleted with its values, and a field keeps its kind. Needs
// workspace.PermAdmin.
func (c *Customers) SetFields(ctx context.Context, fields []Field) error {
	if err := c.ws.Can(ctx, workspace.PermAdmin); err != nil {
		return err
	}
	old, err := c.fields(ctx)
	if err != nil {
		return err
	}
	if fields, err = checkFields(fields, old); err != nil {
		return err
	}
	err = c.db.Tx(ctx, func(tx *sql.Tx) error {
		for _, f := range old {
			if !slices.ContainsFunc(fields, func(n Field) bool { return n.ID == f.ID }) {
				if err := c.execAll(ctx, tx, []string{
					`DELETE FROM customers_values WHERE tenant_id = $1 AND field_id = $2`,
					`DELETE FROM customers_fields WHERE tenant_id = $1 AND id = $2`,
				}, tenantOf(ctx), f.ID); err != nil {
					return err
				}
			}
		}
		for i, f := range fields {
			if _, err := tx.ExecContext(ctx, c.q(`INSERT INTO customers_fields (tenant_id, id, name, kind, choices, position) VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (tenant_id, id) DO UPDATE SET name = excluded.name, choices = excluded.choices, position = excluded.position`),
				tenantOf(ctx), f.ID, f.Name, f.Kind, jsonText(f.Choices), i); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		c.record(ctx, "customers.fields_changed", "", map[string]any{"fields": len(fields)})
	}
	return err
}

func checkFields(fields, old []Field) ([]Field, error) {
	if len(fields) > maxFields {
		return nil, refuse("customers.fields", "Max", maxFields)
	}
	out := slices.Clone(fields)
	names, ids := map[string]bool{}, map[string]bool{}
	for i := range out {
		f := &out[i]
		f.Name = strings.Join(strings.Fields(f.Name), " ")
		key := strings.ToLower(f.Name)
		if f.Name == "" || utf8.RuneCountInString(f.Name) > 60 || names[key] {
			return nil, refuse("customers.field_name", "Max", 60)
		}
		names[key] = true
		if !slices.Contains([]string{FieldText, FieldNumber, FieldDate, FieldChoice}, f.Kind) {
			return nil, refuse("customers.field_kind")
		}
		if f.ID == "" {
			f.ID = newID("cfd_")
		} else {
			o := slices.IndexFunc(old, func(o Field) bool { return o.ID == f.ID })
			if o < 0 || ids[f.ID] {
				return nil, refuse("customers.no_such_field")
			}
			if old[o].Kind != f.Kind {
				return nil, refuse("customers.field_kind_kept")
			}
		}
		ids[f.ID] = true
		choices := []string{}
		if f.Kind == FieldChoice {
			for _, v := range f.Choices {
				if v = strings.TrimSpace(v); v != "" && !slices.ContainsFunc(choices, func(o string) bool { return strings.EqualFold(o, v) }) {
					choices = append(choices, v)
				}
			}
			if len(choices) == 0 || len(choices) > 100 {
				return nil, refuse("customers.field_choices", "Max", 100)
			}
		}
		f.Choices = choices
	}
	return out, nil
}
