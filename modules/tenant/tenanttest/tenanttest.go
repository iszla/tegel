// Package tenanttest checks that code storing data per tenant keeps
// tenants apart: in the schema (CheckSchema) and in queries
// (CheckIsolation).
package tenanttest

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/tenant"
)

// The two tenants the checks use.
const (
	TenantA = "tenant-a"
	TenantB = "tenant-b"
)

// A returns ctx as tenant A.
func A(ctx context.Context) context.Context { return tenant.With(ctx, TenantA) }

// B returns ctx as tenant B.
func B(ctx context.Context) context.Context { return tenant.With(ctx, TenantB) }

// Probe looks for the data a seed wrote, through the code under test (a
// query, a service method, an HTTP handler), in ctx's tenant.
type Probe func(ctx context.Context) (found bool, err error)

// Isolation fails t unless CheckIsolation passes.
func Isolation(t testing.TB, seed func(ctx context.Context) error, probes map[string]Probe) {
	t.Helper()
	if err := CheckIsolation(context.Background(), seed, probes); err != nil {
		t.Fatal(err)
	}
}

// CheckIsolation seeds data as tenant A, then runs every probe as tenant A
// (it must find the data, or it proves nothing) and as tenant B (it must
// not).
func CheckIsolation(ctx context.Context, seed func(ctx context.Context) error, probes map[string]Probe) error {
	if err := seed(A(ctx)); err != nil {
		return fmt.Errorf("seed: %w", err)
	}
	var errs []error
	for name, probe := range probes {
		found, err := probe(A(ctx))
		switch {
		case err != nil:
			errs = append(errs, fmt.Errorf("%s as tenant A: %w", name, err))
			continue
		case !found:
			errs = append(errs, fmt.Errorf("%s finds nothing in its own tenant, so it can't show a leak", name))
			continue
		}
		found, err = probe(B(ctx))
		switch {
		case err != nil:
			errs = append(errs, fmt.Errorf("%s as tenant B: %w", name, err))
		case found:
			errs = append(errs, fmt.Errorf("%s: tenant B sees data of another tenant (A)", name))
		}
	}
	return errors.Join(errs...)
}

// Schema fails t unless CheckSchema passes.
func Schema(t testing.TB, d *db.DB, tables ...string) {
	t.Helper()
	if err := CheckSchema(context.Background(), d, tables...); err != nil {
		t.Fatal(err)
	}
}

// CheckSchema checks that each table has a NOT NULL tenant_id column and
// that every unique index or constraint, other than the primary key,
// includes it. A unique slug without tenant_id would let one tenant's row
// block another's.
func CheckSchema(ctx context.Context, d *db.DB, tables ...string) error {
	var errs []error
	for _, table := range tables {
		cols, err := columns(ctx, d, table)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", table, err))
			continue
		}
		notNull, ok := cols["tenant_id"]
		if !ok {
			errs = append(errs, fmt.Errorf("%s: no tenant_id column", table))
			continue
		}
		if !notNull {
			errs = append(errs, fmt.Errorf("%s: tenant_id must be NOT NULL", table))
		}
		idx, err := uniqueIndexes(ctx, d, table)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", table, err))
			continue
		}
		for name, cols := range idx {
			if !strings.Contains(","+cols+",", ",tenant_id,") {
				errs = append(errs, fmt.Errorf("%s: unique index %s (%s) does not include tenant_id", table, name, cols))
			}
		}
	}
	return errors.Join(errs...)
}

// columns maps column name to NOT NULL.
func columns(ctx context.Context, d *db.DB, table string) (map[string]bool, error) {
	q := `SELECT name, "notnull" = 1 FROM pragma_table_info(?)`
	if d.Dialect() == db.Postgres {
		q = `SELECT column_name, is_nullable = 'NO' FROM information_schema.columns
			WHERE table_schema = current_schema() AND table_name = $1`
	}
	rows, err := d.QueryContext(ctx, q, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols := map[string]bool{}
	for rows.Next() {
		var name string
		var notNull bool
		if err := rows.Scan(&name, &notNull); err != nil {
			return nil, err
		}
		cols[name] = notNull
	}
	return cols, rows.Err()
}

// uniqueIndexes maps each unique index that isn't the primary key to its
// columns, comma-separated.
func uniqueIndexes(ctx context.Context, d *db.DB, table string) (map[string]string, error) {
	q := `SELECT il.name, group_concat(ii.name, ',')
		FROM pragma_index_list(?) AS il, pragma_index_info(il.name) AS ii
		WHERE il."unique" = 1 AND il.origin <> 'pk'
		GROUP BY il.name`
	if d.Dialect() == db.Postgres {
		q = `SELECT i.relname, string_agg(a.attname, ',')
			FROM pg_index x
			JOIN pg_class t ON t.oid = x.indrelid
			JOIN pg_namespace n ON n.oid = t.relnamespace
			JOIN pg_class i ON i.oid = x.indexrelid
			JOIN pg_attribute a ON a.attrelid = t.oid AND a.attnum = ANY(x.indkey)
			WHERE n.nspname = current_schema() AND t.relname = $1
				AND x.indisunique AND NOT x.indisprimary
			GROUP BY i.relname`
	}
	rows, err := d.QueryContext(ctx, q, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	idx := map[string]string{}
	for rows.Next() {
		var name, cols string
		if err := rows.Scan(&name, &cols); err != nil {
			return nil, err
		}
		idx[name] = cols
	}
	return idx, rows.Err()
}
