package tracker

import (
	"context"
	"database/sql"

	"github.com/iszla/tegel/modules/live"
)

// Live topics. Events say only what changed ({type, id, version}); clients
// refetch through the API. Every task event is scoped to the task's
// project, so it reaches only those who may see it.
const (
	TopicTasks    = "tasks"    // every task change in the tenant (lists, boards)
	TopicStatuses = "statuses" // statuses or types changed: reload them
)

// TopicTask is one task's topic (its detail view).
func TopicTask(id string) string { return "task:" + id }

// liveTopics are the topic families the tracker publishes on. Anyone may
// subscribe: every event is scoped to a project and checked with PermView.
func liveTopics() []live.Family {
	return []live.Family{
		{Prefix: TopicTasks, ViewPermission: PermView},
		{Prefix: "task:", ViewPermission: PermView},
		{Prefix: "board:", ViewPermission: PermView},
		{Prefix: "comments:", ViewPermission: PermView},
		{Prefix: TopicStatuses},
	}
}

type touched struct{ project string }

// ancestry returns ids and their ancestors, with each one's project.
func (t *Tracker) ancestry(ctx context.Context, tx *sql.Tx, tenantID string, ids []string) (map[string]touched, error) {
	out := map[string]touched{}
	if t.live == nil || len(ids) == 0 {
		return out, nil
	}
	b := &sqlBuilder{t: t}
	query := `SELECT DISTINCT tk.id, tk.project_id FROM tracker_closure c
JOIN tracker_tasks tk ON tk.tenant_id = c.tenant_id AND tk.id = c.ancestor_id
WHERE c.tenant_id = ` + b.arg(tenantID) + ` AND c.descendant_id IN (` + b.args(ids) + `)`
	rows, err := tx.QueryContext(ctx, t.q(b.number(query)), b.values...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		var tc touched
		if err := rows.Scan(&id, &tc.project); err != nil {
			return nil, err
		}
		out[id] = tc
	}
	return out, rows.Err()
}

// announce publishes task.changed for ids and all their ancestors, plus
// before (the ancestry before the change, so old parents and an old
// project hear of it too).
func (t *Tracker) announce(ctx context.Context, tx *sql.Tx, tenantID string, ids []string, before map[string]touched) error {
	if t.live == nil {
		return nil
	}
	now, err := t.ancestry(ctx, tx, tenantID, ids)
	if err != nil {
		return err
	}
	scopes := map[string]map[string]bool{}
	add := func(id, project string) {
		if scopes[id] == nil {
			scopes[id] = map[string]bool{}
		}
		scopes[id][projectScope(project)] = true
	}
	for id, tc := range before {
		add(id, tc.project)
	}
	for id, tc := range now {
		add(id, tc.project)
	}
	for id, set := range scopes {
		var version int64
		if err := tx.QueryRowContext(ctx, t.q(`SELECT version FROM tracker_tasks WHERE tenant_id = $1 AND id = $2`), tenantID, id).Scan(&version); err != nil {
			return err
		}
		e := live.Event{Type: "task.changed", ID: id, Version: version}
		for scope := range set {
			if _, err := t.live.Publish(ctx, tx, TopicTasks, scope, e); err != nil {
				return err
			}
			if _, err := t.live.Publish(ctx, tx, TopicTask(id), scope, e); err != nil {
				return err
			}
		}
	}
	return nil
}

// announceFields tells clients that field definitions changed.
func (t *Tracker) announceFields(ctx context.Context, tx *sql.Tx) error {
	if t.live == nil {
		return nil
	}
	_, err := t.live.Publish(ctx, tx, TopicStatuses, "", live.Event{Type: "fields.changed"})
	return err
}

// announceCatalog tells every client to reload statuses and types.
func (t *Tracker) announceCatalog(ctx context.Context, tx *sql.Tx) error {
	if t.live == nil {
		return nil
	}
	_, err := t.live.Publish(ctx, tx, TopicStatuses, "", live.Event{Type: "statuses.changed"})
	return err
}

// TopicBoard is a board's topic: its settings changed.
func TopicBoard(id string) string { return "board:" + id }

func (t *Tracker) announceBoard(ctx context.Context, tx *sql.Tx, b Board) error {
	if t.live == nil {
		return nil
	}
	_, err := t.live.Publish(ctx, tx, TopicBoard(b.ID), projectScope(b.ProjectID), live.Event{Type: "board.changed", ID: b.ID})
	return err
}

// TopicComments is a task's comments topic.
func TopicComments(taskID string) string { return "comments:" + taskID }

// announceComments tells views open on a task that its comments changed.
func (t *Tracker) announceComments(ctx context.Context, tx *sql.Tx, r row) error {
	if t.live == nil {
		return nil
	}
	_, err := t.live.Publish(ctx, tx, TopicComments(r.ID), projectScope(r.ProjectID), live.Event{Type: "comments.changed", ID: r.ID})
	return err
}
