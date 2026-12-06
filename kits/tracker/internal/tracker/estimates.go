package tracker

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"

	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/tenant"
)

// Estimate schemes: how a project's tasks are estimated.
const (
	EstimatePoints = "points" // a number
	EstimateSizes  = "sizes"  // a size from the tenant's map, worth its value
	EstimateNone   = "none"
)

// Size is a T-shirt size and what it is worth in points.
type Size struct {
	ID    string
	Value float64
}

func defaultSizes() []Size {
	return []Size{{"XS", 1}, {"S", 2}, {"M", 3}, {"L", 5}, {"XL", 8}}
}

var sizeID = regexp.MustCompile(`^[A-Za-z0-9]{1,8}$`)

// SetProjectEstimates sets how a project's tasks are estimated. Estimates
// already given stay until they are next changed. The caller needs
// PermManage on the project.
func (t *Tracker) SetProjectEstimates(ctx context.Context, projectID, scheme string) error {
	switch scheme {
	case EstimatePoints, EstimateSizes, EstimateNone:
	default:
		return fmt.Errorf("%w: unknown estimate scheme %q", ErrInvalid, scheme)
	}
	if err := t.can(ctx, t.db, PermManage, projectScope(projectID)); err != nil {
		return err
	}
	return t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		res, err := tx.ExecContext(ctx, t.q(`UPDATE tracker_projects SET estimate_scheme = $1 WHERE tenant_id = $2 AND id = $3`), scheme, tenantID, projectID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// Sizes lists the tenant's sizes, smallest first.
func (t *Tracker) Sizes(ctx context.Context) ([]Size, error) {
	if err := t.ensure(ctx); err != nil {
		return nil, err
	}
	rows, err := t.db.QueryContext(ctx, t.q(`SELECT id, value FROM tracker_sizes WHERE tenant_id = $1 ORDER BY position, value, id`), tenant.From(ctx))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Size{}
	for rows.Next() {
		var s Size
		if err := rows.Scan(&s.ID, &s.Value); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// PutSize adds a size or changes its value. The tasks of that size take
// the new value as their estimate, from now on (no history, like a status
// remap). The caller needs PermAdmin.
func (t *Tracker) PutSize(ctx context.Context, s Size) error {
	if err := t.can(ctx, t.db, PermAdmin, authz.All); err != nil {
		return err
	}
	if !sizeID.MatchString(s.ID) || s.Value < 0 {
		return fmt.Errorf("%w: a size is 1-8 letters or digits worth zero or more", ErrInvalid)
	}
	return t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		if _, err := tx.ExecContext(ctx, t.q(`INSERT INTO tracker_sizes (tenant_id, id, value, position)
VALUES ($1, $2, $3, (SELECT COALESCE(MAX(position), -1) + 1 FROM tracker_sizes WHERE tenant_id = $4))
ON CONFLICT (tenant_id, id) DO UPDATE SET value = excluded.value`), tenantID, s.ID, s.Value, tenantID); err != nil {
			return err
		}
		var stale int
		if err := tx.QueryRowContext(ctx, t.q(`SELECT COUNT(*) FROM tracker_tasks WHERE tenant_id = $1 AND size = $2 AND estimate <> $3`),
			tenantID, s.ID, s.Value).Scan(&stale); err != nil || stale == 0 {
			return err
		}
		return t.revalue(ctx, tx, tenantID, s)
	})
}

// revalue gives a size's tasks its new value: new intervals from now on,
// counters recomputed.
func (t *Tracker) revalue(ctx context.Context, tx *sql.Tx, tenantID string, s Size) error {
	var seq int64
	if err := tx.QueryRowContext(ctx, t.q(`UPDATE tracker_tenants SET history_seq = history_seq + 1 WHERE tenant_id = $1 RETURNING history_seq`),
		tenantID).Scan(&seq); err != nil {
		return err
	}
	now := t.millis()
	if _, err := tx.ExecContext(ctx, t.q(`UPDATE tracker_tasks SET estimate = $1, version = version + 1 WHERE tenant_id = $2 AND size = $3`),
		s.Value, tenantID, s.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, t.q(`UPDATE tracker_intervals SET to_ms = $1 WHERE tenant_id = $2 AND to_ms = 0
AND task_id IN (SELECT id FROM tracker_tasks WHERE tenant_id = $3 AND size = $4)`), now, tenantID, tenantID, s.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, t.q(`INSERT INTO tracker_intervals (tenant_id, task_id, from_seq, from_ms, category, project_id, estimate, period_id)
SELECT tk.tenant_id, tk.id, CAST($1 AS BIGINT), CAST($2 AS BIGINT), st.category, tk.project_id, tk.estimate, tk.period_id
FROM tracker_tasks tk JOIN tracker_statuses st ON st.tenant_id = tk.tenant_id AND st.id = tk.status_id
WHERE tk.tenant_id = $3 AND tk.size = $4`), seq, now, tenantID, s.ID); err != nil {
		return err
	}
	_, err := t.reconcileRollups(ctx, tx, tenantID)
	return err
}

// DeleteSize deletes a size no task has. The caller needs PermAdmin.
func (t *Tracker) DeleteSize(ctx context.Context, id string) error {
	if err := t.can(ctx, t.db, PermAdmin, authz.All); err != nil {
		return err
	}
	return t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		var used int
		if err := tx.QueryRowContext(ctx, t.q(`SELECT COUNT(*) FROM tracker_tasks WHERE tenant_id = $1 AND size = $2`), tenantID, id).Scan(&used); err != nil {
			return err
		}
		if used > 0 {
			return fmt.Errorf("%w: %d tasks are size %s", ErrConflict, used, id)
		}
		res, err := tx.ExecContext(ctx, t.q(`DELETE FROM tracker_sizes WHERE tenant_id = $1 AND id = $2`), tenantID, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// scheme returns a project's estimate scheme.
func (t *Tracker) scheme(ctx context.Context, q querier, tenantID, projectID string) (string, error) {
	var s string
	err := q.QueryRowContext(ctx, t.q(`SELECT estimate_scheme FROM tracker_projects WHERE tenant_id = $1 AND id = $2`), tenantID, projectID).Scan(&s)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return s, err
}

// sizeValue returns what a size is worth.
func (t *Tracker) sizeValue(ctx context.Context, q querier, tenantID, id string) (float64, error) {
	var v float64
	err := q.QueryRowContext(ctx, t.q(`SELECT value FROM tracker_sizes WHERE tenant_id = $1 AND id = $2`), tenantID, id).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("%w: no size %s", ErrInvalid, id)
	}
	return v, err
}

// checkEstimate validates an estimate or size against a project's scheme
// and returns the estimate to store.
func (t *Tracker) checkEstimate(ctx context.Context, q querier, tenantID, projectID string, estimate float64, size string) (float64, error) {
	scheme, err := t.scheme(ctx, q, tenantID, projectID)
	if err != nil {
		return 0, err
	}
	switch {
	case estimate < 0:
		return 0, fmt.Errorf("%w: negative estimate", ErrInvalid)
	case scheme == EstimateSizes && estimate != 0:
		return 0, fmt.Errorf("%w: this project estimates in sizes", ErrInvalid)
	case scheme != EstimateSizes && size != "":
		return 0, fmt.Errorf("%w: this project doesn't estimate in sizes", ErrInvalid)
	case scheme == EstimateNone && estimate != 0:
		return 0, fmt.Errorf("%w: this project doesn't estimate", ErrInvalid)
	case size != "":
		return t.sizeValue(ctx, q, tenantID, size)
	}
	return estimate, nil
}
