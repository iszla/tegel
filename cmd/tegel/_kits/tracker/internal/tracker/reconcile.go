package tracker

import (
	"context"
	"database/sql"
	"errors"
	"math"

	"github.com/iszla/tegel/modules/tenant"
)

// maxDepth bounds the closure rebuild, so a corrupted parent cycle can't
// recurse forever.
const maxDepth = 1000

type closureKey struct{ ancestor, descendant string }

type rollupKey struct {
	ancestor, project string
	category          Category
}

type rollupValue struct {
	count  int64
	points float64
}

// Reconcile rebuilds the closure table from the tasks' parents and the
// counters from the closure table, for the tenant in ctx, and returns how
// many rows were wrong. It should always return 0; the scheduled job logs
// anything else.
func (t *Tracker) Reconcile(ctx context.Context) (int, error) {
	fixed := 0
	err := t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		n, err := t.reconcileClosure(ctx, tx, tenantID)
		if err != nil {
			return err
		}
		m, err := t.reconcileRollups(ctx, tx, tenantID)
		fixed = n + m
		return err
	})
	return fixed, err
}

func (t *Tracker) reconcileClosure(ctx context.Context, tx *sql.Tx, tenantID string) (int, error) {
	want := map[closureKey]int{}
	rows, err := tx.QueryContext(ctx, t.q(`WITH RECURSIVE c (ancestor_id, descendant_id, depth) AS (
	SELECT id, id, 0 FROM tracker_tasks WHERE tenant_id = $1
	UNION ALL
	SELECT tk.parent_id, c.descendant_id, c.depth + 1 FROM c
	JOIN tracker_tasks tk ON tk.tenant_id = $2 AND tk.id = c.ancestor_id
	WHERE tk.parent_id <> '' AND c.depth < $3
)
SELECT ancestor_id, descendant_id, depth FROM c`), tenantID, tenantID, maxDepth)
	if err != nil {
		return 0, err
	}
	if err := scanPairs(rows, want); err != nil {
		return 0, err
	}
	have := map[closureKey]int{}
	rows, err = tx.QueryContext(ctx, t.q(`SELECT ancestor_id, descendant_id, depth FROM tracker_closure WHERE tenant_id = $1`), tenantID)
	if err != nil {
		return 0, err
	}
	if err := scanPairs(rows, have); err != nil {
		return 0, err
	}
	fixed := 0
	for k, d := range have {
		if wd, ok := want[k]; !ok || wd != d {
			fixed++
			if _, err := tx.ExecContext(ctx, t.q(`DELETE FROM tracker_closure WHERE tenant_id = $1 AND ancestor_id = $2 AND descendant_id = $3`),
				tenantID, k.ancestor, k.descendant); err != nil {
				return 0, err
			}
			delete(have, k)
		}
	}
	for k, d := range want {
		if _, ok := have[k]; !ok {
			fixed++
			if _, err := tx.ExecContext(ctx, t.q(`INSERT INTO tracker_closure (tenant_id, ancestor_id, descendant_id, depth) VALUES ($1, $2, $3, $4)`),
				tenantID, k.ancestor, k.descendant, d); err != nil {
				return 0, err
			}
		}
	}
	return fixed, nil
}

func scanPairs(rows *sql.Rows, into map[closureKey]int) error {
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var k closureKey
		var d int
		if err := rows.Scan(&k.ancestor, &k.descendant, &d); err != nil {
			return err
		}
		into[k] = d
	}
	return rows.Err()
}

func (t *Tracker) reconcileRollups(ctx context.Context, tx *sql.Tx, tenantID string) (int, error) {
	want, err := scanRollups(tx.QueryContext(ctx, t.q(`SELECT a.ancestor_id, tk.project_id, s.category, COUNT(*), SUM(tk.estimate)
FROM tracker_closure a
JOIN tracker_tasks tk ON tk.tenant_id = a.tenant_id AND tk.id = a.descendant_id
JOIN tracker_statuses s ON s.tenant_id = tk.tenant_id AND s.id = tk.status_id
WHERE a.tenant_id = $1 AND a.depth > 0 AND tk.archived_ms = 0
GROUP BY a.ancestor_id, tk.project_id, s.category`), tenantID))
	if err != nil {
		return 0, err
	}
	have, err := scanRollups(tx.QueryContext(ctx, t.q(`SELECT ancestor_id, project_id, category, count, points FROM tracker_rollups
WHERE tenant_id = $1 AND (count <> 0 OR points <> 0)`), tenantID))
	if err != nil {
		return 0, err
	}
	fixed := 0
	for k, v := range have {
		if w, ok := want[k]; !ok || w.count != v.count || math.Abs(w.points-v.points) > 1e-9 {
			fixed++
		}
	}
	for k := range want {
		if _, ok := have[k]; !ok {
			fixed++
		}
	}
	if fixed == 0 {
		return 0, nil
	}
	if _, err := tx.ExecContext(ctx, t.q(`DELETE FROM tracker_rollups WHERE tenant_id = $1`), tenantID); err != nil {
		return 0, err
	}
	for k, v := range want {
		if _, err := tx.ExecContext(ctx, t.q(`INSERT INTO tracker_rollups (tenant_id, ancestor_id, project_id, category, count, points)
VALUES ($1, $2, $3, $4, $5, $6)`), tenantID, k.ancestor, k.project, k.category, v.count, v.points); err != nil {
			return 0, err
		}
	}
	return fixed, nil
}

func scanRollups(rows *sql.Rows, err error) (map[rollupKey]rollupValue, error) {
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[rollupKey]rollupValue{}
	for rows.Next() {
		var k rollupKey
		var v rollupValue
		if err := rows.Scan(&k.ancestor, &k.project, &k.category, &v.count, &v.points); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// reconcileAll runs Reconcile for every tenant that uses the tracker.
func (t *Tracker) reconcileAll(ctx context.Context) error {
	ids, err := t.tenants(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, id := range ids {
		fixed, err := t.Reconcile(tenant.With(ctx, id))
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if fixed > 0 {
			t.log.WarnContext(ctx, "reconcile repaired drift", "tenant", id, "rows", fixed)
		}
	}
	return errors.Join(errs...)
}

func (t *Tracker) tenants(ctx context.Context) ([]string, error) {
	rows, err := t.db.QueryContext(ctx, `SELECT tenant_id FROM tracker_tenants ORDER BY tenant_id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
