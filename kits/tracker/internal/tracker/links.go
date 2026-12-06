package tracker

import (
	"context"
	"database/sql"
	"fmt"
	"slices"

	"github.com/iszla/tegel/modules/tenant"
)

// Link kinds, as seen from a task. Blocks and duplicates have an inverse;
// relates is its own.
const (
	LinkBlocks       = "blocks"
	LinkBlockedBy    = "blocked_by"
	LinkRelates      = "relates"
	LinkDuplicates   = "duplicates"
	LinkDuplicatedBy = "duplicated_by"
)

// stored turns a kind seen from a task into the stored (from, kind, to).
func stored(id, kind, other string) (from, k, to string, err error) {
	switch kind {
	case LinkBlocks, LinkDuplicates:
		return id, kind, other, nil
	case LinkBlockedBy:
		return other, LinkBlocks, id, nil
	case LinkDuplicatedBy:
		return other, LinkDuplicates, id, nil
	case LinkRelates:
		if other < id { // one row per pair
			return other, kind, id, nil
		}
		return id, kind, other, nil
	}
	return "", "", "", fmt.Errorf("%w: unknown link kind %q", ErrInvalid, kind)
}

// Link is a link as seen from a task.
type Link struct {
	Kind   string
	TaskID string
}

// Links are a task's links to tasks the caller can see, plus how many go
// to tasks they can't.
type Links struct {
	Links  []Link
	Hidden int
}

// Link links a task to another. A "blocks" link shows as a hint on the
// blocked task; it never changes a status. The caller needs PermEdit on
// the task's project and must see the other task.
func (t *Tracker) Link(ctx context.Context, idOrKey, kind, otherIDOrKey string) error {
	return t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		task, other, err := t.linkEnds(ctx, tx, tenantID, idOrKey, otherIDOrKey)
		if err != nil {
			return err
		}
		if task.ID == other.ID {
			return fmt.Errorf("%w: a task can't link to itself", ErrInvalid)
		}
		from, k, to, err := stored(task.ID, kind, other.ID)
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, t.q(`INSERT INTO tracker_links (tenant_id, from_id, to_id, kind, created_ms) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (tenant_id, from_id, to_id, kind) DO NOTHING`), tenantID, from, to, k, t.millis())
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return fmt.Errorf("%w: already linked", ErrConflict)
		}
		return t.linkChanged(ctx, tx, tenantID, task, other, kind, true)
	})
}

// Unlink removes a link. The caller needs PermEdit on the task's project
// and must see the other task.
func (t *Tracker) Unlink(ctx context.Context, idOrKey, kind, otherIDOrKey string) error {
	return t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		task, other, err := t.linkEnds(ctx, tx, tenantID, idOrKey, otherIDOrKey)
		if err != nil {
			return err
		}
		from, k, to, err := stored(task.ID, kind, other.ID)
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, t.q(`DELETE FROM tracker_links WHERE tenant_id = $1 AND from_id = $2 AND to_id = $3 AND kind = $4`), tenantID, from, to, k)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return t.linkChanged(ctx, tx, tenantID, task, other, kind, false)
	})
}

func (t *Tracker) linkEnds(ctx context.Context, tx *sql.Tx, tenantID, idOrKey, otherIDOrKey string) (row, row, error) {
	task, err := t.visible(ctx, tx, tenantID, idOrKey)
	if err != nil {
		return row{}, row{}, err
	}
	if err := t.can(ctx, tx, PermEdit, projectScope(task.ProjectID)); err != nil {
		return row{}, row{}, err
	}
	other, err := t.visible(ctx, tx, tenantID, otherIDOrKey)
	return task, other, err
}

// linkChanged records the change on both tasks, bumps their versions and
// tells open views.
func (t *Tracker) linkChanged(ctx context.Context, tx *sql.Tx, tenantID string, task, other row, kind string, added bool) error {
	inverse := map[string]string{LinkBlocks: LinkBlockedBy, LinkBlockedBy: LinkBlocks, LinkDuplicates: LinkDuplicatedBy, LinkDuplicatedBy: LinkDuplicates, LinkRelates: LinkRelates}
	for _, side := range []struct {
		r    row
		kind string
		to   string
	}{{task, kind, other.ID}, {other, inverse[kind], task.ID}} {
		value := side.kind + ":" + side.to
		oldValue, newValue := "", value
		if !added {
			oldValue, newValue = value, ""
		}
		if _, err := t.record(ctx, tx, side.r, "link", oldValue, newValue); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, t.q(`UPDATE tracker_tasks SET version = version + 1, updated_ms = $1 WHERE tenant_id = $2 AND id = $3`),
			t.millis(), tenantID, side.r.ID); err != nil {
			return err
		}
	}
	return t.announce(ctx, tx, tenantID, []string{task.ID, other.ID}, nil)
}

// Links returns a visible task's links.
func (t *Tracker) Links(ctx context.Context, idOrKey string) (Links, error) {
	out := Links{Links: []Link{}}
	if err := t.ensure(ctx); err != nil {
		return out, err
	}
	tenantID := tenant.From(ctx)
	task, err := t.visible(ctx, t.db, tenantID, idOrKey)
	if err != nil {
		return out, err
	}
	scopes, all, err := t.az.Scopes(ctx, PermView)
	if err != nil {
		return out, err
	}
	rows, err := t.db.QueryContext(ctx, t.q(`SELECT l.from_id, l.to_id, l.kind, o.project_id FROM tracker_links l
JOIN tracker_tasks o ON o.tenant_id = l.tenant_id AND o.id = CASE WHEN l.from_id = $1 THEN l.to_id ELSE l.from_id END
WHERE l.tenant_id = $2 AND (l.from_id = $3 OR l.to_id = $4)
ORDER BY l.created_ms, l.kind`), task.ID, tenantID, task.ID, task.ID)
	if err != nil {
		return out, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var from, to, kind, project string
		if err := rows.Scan(&from, &to, &kind, &project); err != nil {
			return out, err
		}
		if !all && !slices.Contains(scopes, projectScope(project)) {
			out.Hidden++
			continue
		}
		l := Link{Kind: kind, TaskID: to}
		if to == task.ID {
			l.TaskID = from
			switch kind {
			case LinkBlocks:
				l.Kind = LinkBlockedBy
			case LinkDuplicates:
				l.Kind = LinkDuplicatedBy
			}
		}
		out.Links = append(out.Links, l)
	}
	return out, rows.Err()
}

// fillBlockers counts each task's blockers that aren't done or archived,
// in any project: the count says no more than the hidden count does.
func (t *Tracker) fillBlockers(ctx context.Context, q querier, tenantID string, tasks []Task) error {
	if len(tasks) == 0 {
		return nil
	}
	index := map[string]*Task{}
	ids := make([]string, 0, len(tasks))
	for i := range tasks {
		index[tasks[i].ID] = &tasks[i]
		ids = append(ids, tasks[i].ID)
	}
	b := &sqlBuilder{t: t}
	query := `SELECT l.to_id, COUNT(*) FROM tracker_links l
JOIN tracker_tasks bt ON bt.tenant_id = l.tenant_id AND bt.id = l.from_id
JOIN tracker_statuses s ON s.tenant_id = bt.tenant_id AND s.id = bt.status_id
WHERE l.tenant_id = ` + b.arg(tenantID) + ` AND l.kind = 'blocks' AND bt.archived_ms = 0 AND s.category <> 'done'
AND l.to_id IN (` + b.args(ids) + `) GROUP BY l.to_id`
	rows, err := q.QueryContext(ctx, t.q(b.number(query)), b.values...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return err
		}
		index[id].Blockers = n
	}
	return rows.Err()
}

// touchBlocked bumps the versions of the tasks that ids block, whose
// blocker counts just changed, and returns them, so that views holding them
// refetch them.
func (t *Tracker) touchBlocked(ctx context.Context, tx *sql.Tx, tenantID string, ids []string) ([]string, error) {
	b := &sqlBuilder{t: t}
	query := `SELECT DISTINCT to_id FROM tracker_links WHERE tenant_id = ` + b.arg(tenantID) + ` AND kind = 'blocks' AND from_id IN (` + b.args(ids) + `)`
	rows, err := tx.QueryContext(ctx, t.q(b.number(query)), b.values...)
	if err != nil {
		return nil, err
	}
	var blocked []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, err
		}
		blocked = append(blocked, id)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil || len(blocked) == 0 {
		return nil, err
	}
	b = &sqlBuilder{t: t}
	query = `UPDATE tracker_tasks SET version = version + 1 WHERE tenant_id = ` + b.arg(tenantID) + ` AND id IN (` + b.args(blocked) + `)`
	_, err = tx.ExecContext(ctx, t.q(b.number(query)), b.values...)
	return blocked, err
}
