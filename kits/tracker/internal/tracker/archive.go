package tracker

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Archive archives (or, with archived false, restores) a task and its
// whole subtree. Archived tasks are hidden by default, keep their history
// and drop out of their ancestors' progress. The caller needs PermEdit on
// every project the subtree touches.
//
// Every task one call archives gets the same stamp, later than any in
// the subtree, and restoring brings back only the tasks with the root's
// stamp: a descendant archived on its own before stays archived. A task
// under an archived parent can't be restored.
func (t *Tracker) Archive(ctx context.Context, idOrKey string, archived bool) error {
	return t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		root, err := t.visible(ctx, tx, tenantID, idOrKey)
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, t.q(`SELECT tk.id, tk.project_id, tk.archived_ms FROM tracker_closure c
JOIN tracker_tasks tk ON tk.tenant_id = c.tenant_id AND tk.id = c.descendant_id
WHERE c.tenant_id = $1 AND c.ancestor_id = $2`), tenantID, root.ID)
		if err != nil {
			return err
		}
		type member struct {
			id, project string
			archivedMS  int64
		}
		var subtree []member
		var rootMS, maxMS int64
		for rows.Next() {
			var m member
			if err := rows.Scan(&m.id, &m.project, &m.archivedMS); err != nil {
				_ = rows.Close()
				return err
			}
			if m.id == root.ID {
				rootMS = m.archivedMS
			}
			maxMS = max(maxMS, m.archivedMS)
			subtree = append(subtree, m)
		}
		_ = rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		checked := map[string]bool{}
		for _, m := range subtree {
			if !checked[m.project] {
				if err := t.can(ctx, tx, PermEdit, projectScope(m.project)); err != nil {
					return err
				}
				checked[m.project] = true
			}
		}
		if !archived && root.ParentID != "" {
			var parentMS int64
			if err := tx.QueryRowContext(ctx, t.q(`SELECT archived_ms FROM tracker_tasks WHERE tenant_id = $1 AND id = $2`), tenantID, root.ParentID).Scan(&parentMS); err != nil {
				return err
			}
			if parentMS != 0 {
				return fmt.Errorf("%w: %w", ErrInvalid, errArchivedParent)
			}
		}
		stamp := int64(0)
		if archived {
			// Later than any archive in the subtree, so a restore can
			// tell this call's tasks from those archived before.
			stamp = max(t.millis(), maxMS+1)
		}
		for _, m := range subtree {
			// Archive what's live; restore what the root's archive took.
			if archived && m.archivedMS != 0 || !archived && (rootMS == 0 || m.archivedMS != rootMS) {
				continue
			}
			if _, err := tx.ExecContext(ctx, t.q(`UPDATE tracker_tasks SET archived_ms = $1, version = version + 1, updated_ms = $2 WHERE tenant_id = $3 AND id = $4`),
				stamp, t.millis(), tenantID, m.id); err != nil {
				return err
			}
			r, err := t.load(ctx, tx, tenantID, m.id)
			if err != nil {
				return err
			}
			field := "archived"
			if !archived {
				field = "restored"
			}
			if _, err := t.record(ctx, tx, r, field, "", ""); err != nil {
				return err
			}
			if err := t.emitUpdated(ctx, tx, tenantID, m.id, "archived"); err != nil {
				return err
			}
		}
		if err := t.recomputeRollups(ctx, tx, tenantID, root.ID); err != nil {
			return err
		}
		ids := make([]string, len(subtree))
		for i, m := range subtree {
			ids[i] = m.id
		}
		blocked, err := t.touchBlocked(ctx, tx, tenantID, ids)
		if err != nil {
			return err
		}
		return t.announce(ctx, tx, tenantID, append(ids, blocked...), nil)
	})
}

// recomputeRollups rebuilds the counters of every ancestor and descendant
// of id, after a change to many tasks at once.
func (t *Tracker) recomputeRollups(ctx context.Context, tx *sql.Tx, tenantID, id string) error {
	if _, err := tx.ExecContext(ctx, t.q(`DELETE FROM tracker_rollups WHERE tenant_id = $1 AND (
	ancestor_id IN (SELECT ancestor_id FROM tracker_closure WHERE tenant_id = $2 AND descendant_id = $3)
	OR ancestor_id IN (SELECT descendant_id FROM tracker_closure WHERE tenant_id = $4 AND ancestor_id = $5))`),
		tenantID, tenantID, id, tenantID, id); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, t.q(`INSERT INTO tracker_rollups (tenant_id, ancestor_id, project_id, category, count, points)
SELECT a.tenant_id, a.ancestor_id, tk.project_id, s.category, COUNT(*), SUM(tk.estimate)
FROM tracker_closure a
JOIN tracker_tasks tk ON tk.tenant_id = a.tenant_id AND tk.id = a.descendant_id
JOIN tracker_statuses s ON s.tenant_id = tk.tenant_id AND s.id = tk.status_id
WHERE a.tenant_id = $1 AND a.depth > 0 AND tk.archived_ms = 0 AND (
	a.ancestor_id IN (SELECT ancestor_id FROM tracker_closure WHERE tenant_id = $2 AND descendant_id = $3)
	OR a.ancestor_id IN (SELECT descendant_id FROM tracker_closure WHERE tenant_id = $4 AND ancestor_id = $5))
GROUP BY a.tenant_id, a.ancestor_id, tk.project_id, s.category`), tenantID, tenantID, id, tenantID, id)
	return err
}

// ArchiveProject archives (or restores) a project. Its tasks stay as they
// are; the project is hidden from lists by default. The caller needs
// PermManage on it.
func (t *Tracker) ArchiveProject(ctx context.Context, id string, archived bool) error {
	if err := t.can(ctx, t.db, PermManage, projectScope(id)); err != nil {
		return err
	}
	stamp := int64(0)
	if archived {
		stamp = t.millis()
	}
	return t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		res, err := tx.ExecContext(ctx, t.q(`UPDATE tracker_projects SET archived_ms = $1 WHERE tenant_id = $2 AND id = $3`), stamp, tenantID, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

var errArchivedParent = errors.New("the parent is archived")
