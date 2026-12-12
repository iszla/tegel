package tracker

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/iszla/tegel/modules/authz"
)

var statusID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// PutStatus creates a status, or renames one and changes its category.
// New statuses go last. Moving a status to another category moves its
// tasks there from now on: it writes no history and leaves closed
// intervals alone, but closes the open intervals and recomputes the
// counters. The caller needs PermAdmin.
func (t *Tracker) PutStatus(ctx context.Context, s Status) error {
	s.Name = strings.TrimSpace(s.Name)
	switch {
	case !statusID.MatchString(s.ID):
		return refuse("status_id")
	case s.Name == "":
		return refuse("name", "Max", 60)
	case !s.Category.Valid():
		return fmt.Errorf("%w: category %q", ErrInvalid, s.Category)
	}
	if err := t.can(ctx, t.db, PermAdmin, authz.All); err != nil {
		return err
	}
	return t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		var was Category
		err := tx.QueryRowContext(ctx, t.q(`SELECT category FROM tracker_statuses WHERE tenant_id = $1 AND id = $2`), tenantID, s.ID).Scan(&was)
		if errors.Is(err, sql.ErrNoRows) {
			if err := t.insertStatus(ctx, tx, tenantID, s); err != nil {
				return err
			}
			return t.announceCatalog(ctx, tx)
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, t.q(`UPDATE tracker_statuses SET name = $1, category = $2 WHERE tenant_id = $3 AND id = $4`),
			s.Name, s.Category, tenantID, s.ID); err != nil {
			return err
		}
		if was != s.Category {
			if err := t.remap(ctx, tx, tenantID, s.ID); err != nil {
				return err
			}
		}
		return t.announceCatalog(ctx, tx)
	})
}

// insertStatus puts a new status after the others of its category, or last.
func (t *Tracker) insertStatus(ctx context.Context, tx *sql.Tx, tenantID string, s Status) error {
	var position int
	if err := tx.QueryRowContext(ctx, t.q(`SELECT COALESCE(MAX(CASE WHEN category = $1 THEN position END), MAX(position), 0) + 1
FROM tracker_statuses WHERE tenant_id = $2`), s.Category, tenantID).Scan(&position); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, t.q(`UPDATE tracker_statuses SET position = position + 1 WHERE tenant_id = $1 AND position >= $2`), tenantID, position); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, t.q(`INSERT INTO tracker_statuses (tenant_id, id, name, category, position) VALUES ($1, $2, $3, $4, $5)`),
		tenantID, s.ID, s.Name, s.Category, position)
	return err
}

// remap restarts the open intervals of the status's tasks under its new
// category, all from one new sequence number, and rebuilds the counters.
func (t *Tracker) remap(ctx context.Context, tx *sql.Tx, tenantID, status string) error {
	var seq int64
	if err := tx.QueryRowContext(ctx, t.q(`UPDATE tracker_tenants SET history_seq = history_seq + 1 WHERE tenant_id = $1 RETURNING history_seq`),
		tenantID).Scan(&seq); err != nil {
		return err
	}
	now := t.millis()
	if _, err := tx.ExecContext(ctx, t.q(`UPDATE tracker_intervals SET to_ms = $1 WHERE tenant_id = $2 AND to_ms = 0
AND task_id IN (SELECT id FROM tracker_tasks WHERE tenant_id = $3 AND status_id = $4)`), now, tenantID, tenantID, status); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, t.q(`INSERT INTO tracker_intervals (tenant_id, task_id, from_seq, from_ms, category, project_id, estimate, period_id)
SELECT tk.tenant_id, tk.id, CAST($1 AS BIGINT), CAST($2 AS BIGINT), s.category, tk.project_id, tk.estimate, tk.period_id
FROM tracker_tasks tk JOIN tracker_statuses s ON s.tenant_id = tk.tenant_id AND s.id = tk.status_id
WHERE tk.tenant_id = $3 AND tk.status_id = $4`), seq, now, tenantID, status); err != nil {
		return err
	}
	_, err := t.reconcileRollups(ctx, tx, tenantID)
	return err
}

// DeleteStatus deletes a status no task uses. The last status in the to-do
// category can't go: new tasks start there. The caller needs PermAdmin.
func (t *Tracker) DeleteStatus(ctx context.Context, id string) error {
	if err := t.can(ctx, t.db, PermAdmin, authz.All); err != nil {
		return err
	}
	return t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		var cat Category
		err := tx.QueryRowContext(ctx, t.q(`SELECT category FROM tracker_statuses WHERE tenant_id = $1 AND id = $2`), tenantID, id).Scan(&cat)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		var used, siblings int
		if err := tx.QueryRowContext(ctx, t.q(`SELECT
	(SELECT COUNT(*) FROM tracker_tasks WHERE tenant_id = $1 AND status_id = $2),
	(SELECT COUNT(*) FROM tracker_statuses WHERE tenant_id = $3 AND category = $4)`), tenantID, id, tenantID, cat).Scan(&used, &siblings); err != nil {
			return err
		}
		if used > 0 {
			return conflict("status_used")
		}
		if cat == ToDo && siblings == 1 {
			return conflict("last_todo")
		}
		if _, err := tx.ExecContext(ctx, t.q(`DELETE FROM tracker_statuses WHERE tenant_id = $1 AND id = $2`), tenantID, id); err != nil {
			return err
		}
		return t.announceCatalog(ctx, tx)
	})
}
