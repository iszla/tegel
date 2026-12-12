package tracker

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/iszla/tegel/modules/tenant"
)

// Task is a unit of work at any level: an initiative, an epic, a task, a
// sub-task. Its type says which.
type Task struct {
	ID string
	// Key is the current "<PROJECT>-<n>"; for display and URLs only.
	Key       string
	ProjectID string
	TypeID    string
	ParentID  string // "" at the top, or when ParentHidden
	// ParentHidden is set when the parent is in a project the caller
	// can't see; ParentID is then "".
	ParentHidden bool
	Title        string
	Description  string // markdown
	StatusID     string
	Category     Category
	AssigneeID   string
	ReporterID   string
	Estimate     float64
	Archived     bool
	Created      time.Time
	Updated      time.Time
	// Version goes up with every change, for optimistic updates and live
	// events.
	Version int64
	// Progress of the subtree, as the caller may see it.
	Progress Progress
	// Fields are the custom field values the caller may see, by field id.
	Fields map[string][]string
	// Size is set in projects that estimate in sizes; Estimate is then its
	// value.
	Size string
	// Blockers counts the tasks blocking this one that aren't done, in any
	// project.
	Blockers int
	// Labels, sorted.
	Labels []string
	// PeriodID is the target period; Start and Due are planned dates
	// (YYYY-MM-DD). All "" when unset.
	PeriodID, Start, Due string
}

// Progress of a task's subtree (its descendants, not itself), across all
// projects. Tasks the caller can't see are only counted in Hidden.
type Progress struct {
	Total, Done int
	// Hidden is the number of descendants in projects the caller can't
	// see. They add nothing else: no points, no categories.
	Hidden             int
	Points, DonePoints float64
	ByCategory         map[Category]int
}

// NewTask is what CreateTask needs.
type NewTask struct {
	// ProjectID defaults to the parent's project.
	ProjectID string
	TypeID    string
	ParentID  string
	Title     string
	// Description is markdown.
	Description string
	// StatusID defaults to the first status in the To do category.
	StatusID   string
	AssigneeID string
	// Estimate in points, or Size in projects that use sizes.
	Estimate float64
	Size     string
	// Fields are custom field values by field id.
	Fields map[string][]string
	// PeriodID, Start and Due plan the task (see Task).
	PeriodID, Start, Due string
}

// Patch changes a task; nil fields stay as they are. ParentID "" moves the
// task to the top.
type Patch struct {
	Title, Description, StatusID, AssigneeID, TypeID, ParentID, ProjectID *string
	Estimate                                                              *float64
	// Size sets a size in projects that use sizes; "" clears it.
	Size *string
	// Fields sets custom fields by id; an empty list clears one.
	Fields map[string][]string
	// PeriodID, Start and Due plan the task; "" clears one.
	PeriodID, Start, Due *string
}

// Change is one row of a task's history.
type Change struct {
	Seq      int64
	TaskID   string
	Field    string
	Old, New string
	Actor    string
	// Automation is the one that did it, in Actor's name.
	Automation string
	Time       time.Time
	// Category and ProjectID are the task's at the time of the change.
	Category  Category
	ProjectID string
	PeriodID  string
}

// Interval is a span of time in which a task's category, project and
// estimate stayed the same. To is zero while it lasts.
type Interval struct {
	From, To  time.Time
	Category  Category
	ProjectID string
	Estimate  float64
}

// row is a task as stored, plus what a write needs to know about it.
type row struct {
	Task
	number int64
	level  int
}

const taskColumns = `t.id, p.key, t.number, t.project_id, t.type_id, t.parent_id, t.title, t.description, t.status_id, s.category,
t.assignee_id, t.reporter_id, t.estimate, t.archived_ms, t.created_ms, t.updated_ms, t.version, t.size, ty.level, t.period_id, t.start_date, t.due_date`

const taskFrom = `FROM tracker_tasks t
JOIN tracker_projects p ON p.tenant_id = t.tenant_id AND p.id = t.project_id
JOIN tracker_statuses s ON s.tenant_id = t.tenant_id AND s.id = t.status_id
JOIN tracker_types ty ON ty.tenant_id = t.tenant_id AND ty.id = t.type_id`

func scanTask(s scanner) (row, error) {
	var r row
	var key string
	var archived, created, updated int64
	err := s.Scan(&r.ID, &key, &r.number, &r.ProjectID, &r.TypeID, &r.ParentID, &r.Title, &r.Description, &r.StatusID, &r.Category,
		&r.AssigneeID, &r.ReporterID, &r.Estimate, &archived, &created, &updated, &r.Version, &r.Size, &r.level, &r.PeriodID, &r.Start, &r.Due)
	if err != nil {
		return r, err
	}
	r.Key = key + "-" + strconv.FormatInt(r.number, 10)
	r.Archived, r.Created, r.Updated = archived != 0, time.UnixMilli(created).UTC(), time.UnixMilli(updated).UTC()
	return r, nil
}

type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

var keySyntax = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9]{1,9})-([1-9][0-9]*)$`)

// load reads a task by id or key (current or old), without permission
// checks.
func (t *Tracker) load(ctx context.Context, q querier, tenantID, idOrKey string) (row, error) {
	id := idOrKey
	if m := keySyntax.FindStringSubmatch(idOrKey); m != nil {
		if _, err := strconv.ParseInt(m[2], 10, 64); err != nil {
			return row{}, ErrNotFound // no task number is that large; Postgres would refuse it
		}
		err := q.QueryRowContext(ctx, t.q(`SELECT COALESCE(
	(SELECT t.id FROM tracker_tasks t WHERE t.tenant_id = $1 AND t.number = $2
		AND t.project_id = (SELECT project_id FROM tracker_project_keys WHERE tenant_id = $3 AND key = $4)),
	(SELECT m.task_id FROM tracker_task_moves m WHERE m.tenant_id = $5 AND m.number = $6
		AND m.project_id = (SELECT project_id FROM tracker_project_keys WHERE tenant_id = $7 AND key = $8)),
	'')`), tenantID, m[2], tenantID, strings.ToUpper(m[1]), tenantID, m[2], tenantID, strings.ToUpper(m[1])).Scan(&id)
		if err != nil {
			return row{}, err
		}
	}
	r, err := scanTask(q.QueryRowContext(ctx, t.q(`SELECT `+taskColumns+` `+taskFrom+` WHERE t.tenant_id = $1 AND t.id = $2`), tenantID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

// visible loads a task the caller can view; others don't exist for them.
func (t *Tracker) visible(ctx context.Context, q querier, tenantID, idOrKey string) (row, error) {
	r, err := t.load(ctx, q, tenantID, idOrKey)
	if err != nil {
		return r, err
	}
	if err := t.can(ctx, q, PermView, projectScope(r.ProjectID)); err != nil {
		if errors.Is(err, ErrForbidden) {
			return row{}, ErrNotFound
		}
		return row{}, err
	}
	return r, nil
}

// visibleProject checks that the caller can see a project that exists.
func (t *Tracker) visibleProject(ctx context.Context, q querier, tenantID, id string) error {
	var one int
	err := q.QueryRowContext(ctx, t.q(`SELECT 1 FROM tracker_projects WHERE tenant_id = $1 AND id = $2`), tenantID, id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if err := t.can(ctx, q, PermView, projectScope(id)); errors.Is(err, ErrForbidden) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	return nil
}

// viewer answers whether someone may do something on a scope: the caller
// (checker) or a webhook subscription's owner.
type viewer interface {
	Can(ctx context.Context, perm, scope string) (bool, error)
}

// hiddenParent stands in for a parent's id that the reader can't see.
const hiddenParent = "hidden"

// hideParents blanks the parent of every task whose parent is in a
// project v can't view, and sets ParentHidden (ADR-0013: a hidden parent
// shows without its id).
func (t *Tracker) hideParents(ctx context.Context, q querier, tenantID string, tasks []Task, v viewer) error {
	var parents []string
	for _, k := range tasks {
		if k.ParentID != "" {
			parents = append(parents, k.ParentID)
		}
	}
	if len(parents) == 0 {
		return nil
	}
	b := &sqlBuilder{t: t}
	query := `SELECT id, project_id FROM tracker_tasks WHERE tenant_id = ` + b.arg(tenantID) + ` AND id IN (` + b.args(parents) + `)`
	rows, err := q.QueryContext(ctx, t.q(b.number(query)), b.values...)
	if err != nil {
		return err
	}
	projectOf := map[string]string{}
	for rows.Next() {
		var id, project string
		if err := rows.Scan(&id, &project); err != nil {
			_ = rows.Close()
			return err
		}
		projectOf[id] = project
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	sees := map[string]bool{}
	for i, k := range tasks {
		if k.ParentID == "" {
			continue
		}
		p := projectOf[k.ParentID]
		ok, checked := sees[p]
		if !checked {
			if p == k.ProjectID {
				ok = true // who sees the task sees its project
			} else if ok, err = v.Can(ctx, PermView, projectScope(p)); err != nil {
				return err
			}
			sees[p] = ok
		}
		if !ok {
			tasks[i].ParentID, tasks[i].ParentHidden = "", true
		}
	}
	return nil
}

// Task returns a task the caller can view, by id or key (current or old),
// with its progress.
func (t *Tracker) Task(ctx context.Context, idOrKey string) (Task, error) {
	if err := t.ensure(ctx); err != nil {
		return Task{}, err
	}
	r, err := t.visible(ctx, t.db, tenant.From(ctx), idOrKey)
	if err != nil {
		return Task{}, err
	}
	if r.Progress, err = t.progress(ctx, r.ID); err != nil {
		return Task{}, err
	}
	tasks := []Task{r.Task}
	if err := t.decorate(ctx, t.db, tenant.From(ctx), tasks); err != nil {
		return Task{}, err
	}
	err = t.hideParents(ctx, t.db, tenant.From(ctx), tasks, t.az)
	return tasks[0], err
}

func (t *Tracker) progress(ctx context.Context, id string) (Progress, error) {
	p := Progress{ByCategory: map[Category]int{}}
	scopes, all, err := t.az.Scopes(ctx, PermView)
	if err != nil {
		return p, err
	}
	seen := map[string]bool{}
	for _, s := range scopes {
		seen[s] = true
	}
	rows, err := t.db.QueryContext(ctx, t.q(`SELECT project_id, category, count, points FROM tracker_rollups
WHERE tenant_id = $1 AND ancestor_id = $2 AND count <> 0`), tenant.From(ctx), id)
	if err != nil {
		return p, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var project string
		var cat Category
		var n int
		var points float64
		if err := rows.Scan(&project, &cat, &n, &points); err != nil {
			return p, err
		}
		if !all && !seen[projectScope(project)] {
			p.Hidden += n
			continue
		}
		p.Total += n
		p.Points += points
		p.ByCategory[cat] += n
		if cat == Done {
			p.Done += n
			p.DonePoints += points
		}
	}
	return p, rows.Err()
}

// CreateTask creates a task. The caller needs PermCreate on its project,
// and PermEdit on the parent's project when that is another one.
func (t *Tracker) CreateTask(ctx context.Context, nt NewTask) (Task, error) {
	nt.Title = strings.TrimSpace(nt.Title)
	if nt.Title == "" {
		return Task{}, refuse("title", "Max", 300)
	}
	if err := t.checkDescription(nt.Description); err != nil {
		return Task{}, err
	}
	var created row
	err := t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		var parent row
		if nt.ParentID != "" {
			var err error
			if parent, err = t.visible(ctx, tx, tenantID, nt.ParentID); err != nil {
				return err
			}
			nt.ParentID = parent.ID
			if parent.Archived {
				return refuse("archived_parent")
			}
			if nt.ProjectID == "" {
				nt.ProjectID = parent.ProjectID
			}
		}
		if err := t.visibleProject(ctx, tx, tenantID, nt.ProjectID); err != nil {
			return err
		}
		if err := t.can(ctx, tx, PermCreate, projectScope(nt.ProjectID)); err != nil {
			return err
		}
		if parent.ID != "" && parent.ProjectID != nt.ProjectID {
			if err := t.can(ctx, tx, PermEdit, projectScope(parent.ProjectID)); err != nil {
				return err
			}
		}
		level, err := t.level(ctx, tx, tenantID, nt.TypeID)
		if err != nil {
			return err
		}
		if parent.ID != "" && level < parent.level {
			return refuse("above_parent")
		}
		if nt.StatusID == "" {
			if err := tx.QueryRowContext(ctx, t.q(`SELECT id FROM tracker_statuses WHERE tenant_id = $1 AND category = 'todo' ORDER BY position, id LIMIT 1`),
				tenantID).Scan(&nt.StatusID); err != nil {
				return fmt.Errorf("tracker: no To do status: %w", err)
			}
		}
		if _, err := t.category(ctx, tx, tenantID, nt.StatusID); err != nil {
			return err
		}
		if nt.Estimate, err = t.checkEstimate(ctx, tx, tenantID, nt.ProjectID, nt.Estimate, nt.Size); err != nil {
			return err
		}
		if err := t.checkPlan(ctx, tx, tenantID, nt.PeriodID, nt.Start, nt.Due); err != nil {
			return err
		}
		var number int64
		if err := tx.QueryRowContext(ctx, t.q(`UPDATE tracker_projects SET next_number = next_number + 1 WHERE tenant_id = $1 AND id = $2
RETURNING next_number - 1`), tenantID, nt.ProjectID).Scan(&number); err != nil {
			return err
		}
		id, now := newID("tsk_"), t.millis()
		if _, err := tx.ExecContext(ctx, t.q(`INSERT INTO tracker_tasks (tenant_id, id, project_id, number, type_id, parent_id, title, description,
	search_text, status_id, assignee_id, reporter_id, estimate, size, created_ms, updated_ms, period_id, start_date, due_date)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19)`),
			tenantID, id, nt.ProjectID, number, nt.TypeID, nt.ParentID, nt.Title, nt.Description,
			t.searchText(nt.Title, nt.Description), nt.StatusID, nt.AssigneeID, actor(ctx), nt.Estimate, nt.Size, now, now,
			nt.PeriodID, nt.Start, nt.Due); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, t.q(`INSERT INTO tracker_closure (tenant_id, ancestor_id, descendant_id, depth) VALUES ($1, $2, $3, 0)`),
			tenantID, id, id); err != nil {
			return err
		}
		if parent.ID != "" {
			if err := t.link(ctx, tx, tenantID, id, parent.ID); err != nil {
				return err
			}
		}
		if err := t.shiftRollups(ctx, tx, tenantID, id, false, 1); err != nil {
			return err
		}
		if created, err = t.load(ctx, tx, tenantID, id); err != nil {
			return err
		}
		if len(nt.Fields) > 0 {
			view, err := t.fields(ctx, tx, tenantID)
			if err != nil {
				return err
			}
			if err := (&fieldWriter{t: t, tx: tx, tenantID: tenantID, view: view}).set(ctx, created, nt.Fields); err != nil {
				return err
			}
		}
		seq, err := t.record(ctx, tx, created, "created", "", "")
		if err != nil {
			return err
		}
		if err := t.openInterval(ctx, tx, created, seq); err != nil {
			return err
		}
		if err := t.announce(ctx, tx, tenantID, []string{id}, nil); err != nil {
			return err
		}
		if err := t.created(ctx, tx, tenantID, created); err != nil {
			return err
		}
		tasks := []Task{created.Task}
		if err := t.decorate(ctx, tx, tenantID, tasks); err != nil {
			return err
		}
		created.Task = tasks[0]
		if err := t.emitTask(ctx, tx, tenantID, "task.created", created.Task, nil); err != nil {
			return err
		}
		if err := t.raise(ctx, tx, eventCreated, created.Task); err != nil {
			return err
		}
		if err := t.raiseChange(ctx, tx, Task{StatusID: created.StatusID}, created.Task); err != nil {
			return err
		}
		if err := t.hideParents(ctx, tx, tenantID, tasks, t.checks(tx)); err != nil {
			return err
		}
		created.Task = tasks[0]
		return nil
	})
	return created.Task, err
}

func (t *Tracker) searchText(title, description string) string {
	return strings.ToLower(title + "\n" + t.md.Parse(description).Text)
}

func (t *Tracker) level(ctx context.Context, q querier, tenantID, typeID string) (int, error) {
	var level int
	err := q.QueryRowContext(ctx, t.q(`SELECT level FROM tracker_types WHERE tenant_id = $1 AND id = $2`), tenantID, typeID).Scan(&level)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("%w: unknown type %q", ErrInvalid, typeID)
	}
	return level, err
}

func (t *Tracker) category(ctx context.Context, q querier, tenantID, statusID string) (Category, error) {
	var c Category
	err := q.QueryRowContext(ctx, t.q(`SELECT category FROM tracker_statuses WHERE tenant_id = $1 AND id = $2`), tenantID, statusID).Scan(&c)
	if errors.Is(err, sql.ErrNoRows) {
		return c, fmt.Errorf("%w: unknown status %q", ErrInvalid, statusID)
	}
	return c, err
}

// link adds closure rows from parent and its ancestors to the subtree of
// id.
func (t *Tracker) link(ctx context.Context, tx *sql.Tx, tenantID, id, parent string) error {
	_, err := tx.ExecContext(ctx, t.q(`INSERT INTO tracker_closure (tenant_id, ancestor_id, descendant_id, depth)
SELECT a.tenant_id, a.ancestor_id, d.descendant_id, a.depth + d.depth + 1
FROM tracker_closure a JOIN tracker_closure d ON d.tenant_id = a.tenant_id
WHERE a.tenant_id = $1 AND a.descendant_id = $2 AND d.ancestor_id = $3`), tenantID, parent, id)
	return err
}

// unlink removes the closure rows from id's strict ancestors to its
// subtree.
func (t *Tracker) unlink(ctx context.Context, tx *sql.Tx, tenantID, id string) error {
	_, err := tx.ExecContext(ctx, t.q(`DELETE FROM tracker_closure WHERE tenant_id = $1
AND descendant_id IN (SELECT descendant_id FROM tracker_closure WHERE tenant_id = $2 AND ancestor_id = $3)
AND ancestor_id IN (SELECT ancestor_id FROM tracker_closure WHERE tenant_id = $4 AND descendant_id = $5 AND depth > 0)`),
		tenantID, tenantID, id, tenantID, id)
	return err
}

// shiftRollups adds (sign 1) or removes (sign -1) the contribution of task
// id, or of its whole subtree, to the counters of id's strict ancestors.
// Archived tasks contribute nothing.
func (t *Tracker) shiftRollups(ctx context.Context, tx *sql.Tx, tenantID, id string, subtree bool, sign int) error {
	depth := `AND d.depth = 0`
	if subtree {
		depth = ``
	}
	_, err := tx.ExecContext(ctx, t.q(`INSERT INTO tracker_rollups (tenant_id, ancestor_id, project_id, category, count, points)
SELECT a.tenant_id, a.ancestor_id, tk.project_id, s.category, CAST($1 AS BIGINT) * COUNT(*), CAST($2 AS DOUBLE PRECISION) * SUM(tk.estimate)
FROM tracker_closure a
JOIN tracker_closure d ON d.tenant_id = a.tenant_id AND d.ancestor_id = a.descendant_id
JOIN tracker_tasks tk ON tk.tenant_id = d.tenant_id AND tk.id = d.descendant_id
JOIN tracker_statuses s ON s.tenant_id = tk.tenant_id AND s.id = tk.status_id
WHERE a.tenant_id = $3 AND a.descendant_id = $4 AND a.depth > 0 AND tk.archived_ms = 0 `+depth+`
GROUP BY a.tenant_id, a.ancestor_id, tk.project_id, s.category
ON CONFLICT (tenant_id, ancestor_id, project_id, category)
DO UPDATE SET count = tracker_rollups.count + excluded.count, points = tracker_rollups.points + excluded.points`),
		sign, sign, tenantID, id)
	return err
}

// record appends a history row with the task's state as it is now, and
// returns its sequence.
func (t *Tracker) record(ctx context.Context, tx *sql.Tx, r row, field, oldValue, newValue string) (int64, error) {
	tenantID := tenant.From(ctx)
	var seq int64
	if err := tx.QueryRowContext(ctx, t.q(`UPDATE tracker_tenants SET history_seq = history_seq + 1 WHERE tenant_id = $1 RETURNING history_seq`),
		tenantID).Scan(&seq); err != nil {
		return 0, err
	}
	_, err := tx.ExecContext(ctx, t.q(`INSERT INTO tracker_history (tenant_id, seq, task_id, field, old_value, new_value, actor, time_ms, category, project_id, period_id, automation)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`), tenantID, seq, r.ID, field, oldValue, newValue, actor(ctx), t.millis(), r.Category, r.ProjectID, r.PeriodID, automation(ctx))
	return seq, err
}

func (t *Tracker) openInterval(ctx context.Context, tx *sql.Tx, r row, seq int64) error {
	_, err := tx.ExecContext(ctx, t.q(`INSERT INTO tracker_intervals (tenant_id, task_id, from_seq, from_ms, category, project_id, estimate, period_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`), tenant.From(ctx), r.ID, seq, t.millis(), r.Category, r.ProjectID, r.Estimate, r.PeriodID)
	return err
}

// Update changes a task. The caller needs PermEdit on its project; moving
// it to another project also needs PermEdit there, and so does a new
// parent in another project.
func (t *Tracker) Update(ctx context.Context, idOrKey string, p Patch) (Task, error) {
	var out row
	err := t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		cur, err := t.visible(ctx, tx, tenantID, idOrKey)
		if err != nil {
			return err
		}
		if err := t.can(ctx, tx, PermEdit, projectScope(cur.ProjectID)); err != nil {
			return err
		}
		before, err := t.ancestry(ctx, tx, tenantID, []string{cur.ID})
		if err != nil {
			return err
		}
		u := &update{t: t, tx: tx, tenantID: tenantID, cur: cur, before: cur.Task}
		for _, step := range []func(context.Context, Patch) error{u.project, u.parent, u.typ, u.fields, u.status, u.estimate, u.text, u.assignee, u.plan} {
			if err := step(ctx, p); err != nil {
				return err
			}
		}
		if !u.changed {
			out = cur
			tasks := []Task{out.Task}
			if err := t.decorate(ctx, tx, tenantID, tasks); err != nil {
				return err
			}
			err := t.hideParents(ctx, tx, tenantID, tasks, t.checks(tx))
			out.Task = tasks[0]
			return err
		}
		if _, err := tx.ExecContext(ctx, t.q(`UPDATE tracker_tasks SET version = version + 1, updated_ms = $1 WHERE tenant_id = $2 AND id = $3`),
			t.millis(), tenantID, cur.ID); err != nil {
			return err
		}
		if u.stateSeq != 0 {
			if _, err := tx.ExecContext(ctx, t.q(`UPDATE tracker_intervals SET to_ms = $1 WHERE tenant_id = $2 AND task_id = $3 AND to_ms = 0`),
				t.millis(), tenantID, cur.ID); err != nil {
				return err
			}
			if err := t.openInterval(ctx, tx, u.cur, u.stateSeq); err != nil {
				return err
			}
		}
		if u.before.ProjectID != u.cur.ProjectID {
			if err := t.moveWorklogs(ctx, tx, tenantID, cur.ID, u.cur.ProjectID); err != nil {
				return err
			}
		}
		ids := []string{cur.ID}
		if u.before.Category != u.cur.Category {
			blocked, err := t.touchBlocked(ctx, tx, tenantID, ids)
			if err != nil {
				return err
			}
			ids = append(ids, blocked...)
		}
		if err := t.announce(ctx, tx, tenantID, ids, before); err != nil {
			return err
		}
		if err := t.updated(ctx, tx, tenantID, u.before, u.cur); err != nil {
			return err
		}
		if out, err = t.load(ctx, tx, tenantID, cur.ID); err != nil {
			return err
		}
		tasks := []Task{out.Task}
		if err := t.decorate(ctx, tx, tenantID, tasks); err != nil {
			return err
		}
		out.Task = tasks[0]
		if err := t.emitTask(ctx, tx, tenantID, "task.updated", out.Task, changes(u.before, out.Task)); err != nil {
			return err
		}
		if err := t.raiseChange(ctx, tx, u.before, out.Task); err != nil {
			return err
		}
		if err := t.hideParents(ctx, tx, tenantID, tasks, t.checks(tx)); err != nil {
			return err
		}
		out.Task = tasks[0]
		return nil
	})
	return out.Task, err
}

// update applies a Patch step by step, recording each change.
type update struct {
	t        *Tracker
	tx       *sql.Tx
	tenantID string
	cur      row
	before   Task // the task as it was
	changed  bool
	stateSeq int64 // seq of the last change to category, project, estimate or period
}

// fields drops values the task lost by moving or changing type, then
// applies the patch's.
func (u *update) fields(ctx context.Context, p Patch) error {
	moved := (p.ProjectID != nil && u.cur.ProjectID != u.before.ProjectID) || (p.TypeID != nil && u.cur.TypeID != u.before.TypeID)
	if !moved && len(p.Fields) == 0 {
		return nil
	}
	view, err := u.t.fields(ctx, u.tx, u.tenantID)
	if err != nil {
		return err
	}
	w := &fieldWriter{t: u.t, tx: u.tx, tenantID: u.tenantID, view: view, record: func(ctx context.Context, field, oldValue, newValue string) error {
		return u.record(ctx, field, oldValue, newValue, false)
	}}
	if moved {
		if err := w.prune(ctx, u.cur); err != nil {
			return err
		}
	}
	return w.set(ctx, u.cur, p.Fields)
}

func (u *update) set(ctx context.Context, column string, value any) error {
	_, err := u.tx.ExecContext(ctx, u.t.q(`UPDATE tracker_tasks SET `+column+` = $1 WHERE tenant_id = $2 AND id = $3`), value, u.tenantID, u.cur.ID)
	return err
}

func (u *update) record(ctx context.Context, field, oldValue, newValue string, state bool) error {
	seq, err := u.t.record(ctx, u.tx, u.cur, field, oldValue, newValue)
	if err != nil {
		return err
	}
	u.changed = true
	if state {
		u.stateSeq = seq
	}
	return nil
}

// selfChange removes the task's own contribution from its ancestors'
// counters, runs fn, and adds it back as it is afterwards.
func (u *update) selfChange(ctx context.Context, fn func() error) error {
	if err := u.t.shiftRollups(ctx, u.tx, u.tenantID, u.cur.ID, false, -1); err != nil {
		return err
	}
	if err := fn(); err != nil {
		return err
	}
	return u.t.shiftRollups(ctx, u.tx, u.tenantID, u.cur.ID, false, 1)
}

func (u *update) project(ctx context.Context, p Patch) error {
	if p.ProjectID == nil || *p.ProjectID == u.cur.ProjectID {
		return nil
	}
	to := *p.ProjectID
	if err := u.t.visibleProject(ctx, u.tx, u.tenantID, to); err != nil {
		return err
	}
	if err := u.t.can(ctx, u.tx, PermEdit, projectScope(to)); err != nil {
		return err
	}
	from := u.cur.ProjectID
	err := u.selfChange(ctx, func() error {
		if _, err := u.tx.ExecContext(ctx, u.t.q(`INSERT INTO tracker_task_moves (tenant_id, project_id, number, task_id) VALUES ($1, $2, $3, $4)`),
			u.tenantID, from, u.cur.number, u.cur.ID); err != nil {
			return err
		}
		var number int64
		if err := u.tx.QueryRowContext(ctx, u.t.q(`UPDATE tracker_projects SET next_number = next_number + 1 WHERE tenant_id = $1 AND id = $2
RETURNING next_number - 1`), u.tenantID, to).Scan(&number); err != nil {
			return err
		}
		_, err := u.tx.ExecContext(ctx, u.t.q(`UPDATE tracker_tasks SET project_id = $1, number = $2 WHERE tenant_id = $3 AND id = $4`),
			to, number, u.tenantID, u.cur.ID)
		u.cur.ProjectID, u.cur.number = to, number
		return err
	})
	if err != nil {
		return err
	}
	return u.record(ctx, "project", from, to, true)
}

func (u *update) parent(ctx context.Context, p Patch) error {
	if p.ParentID == nil || *p.ParentID == u.cur.ParentID {
		return nil
	}
	to := *p.ParentID
	if to != "" {
		parent, err := u.t.visible(ctx, u.tx, u.tenantID, to)
		if err != nil {
			return err
		}
		to = parent.ID
		if parent.Archived {
			return refuse("archived_parent")
		}
		if parent.ProjectID != u.cur.ProjectID {
			if err := u.t.can(ctx, u.tx, PermEdit, projectScope(parent.ProjectID)); err != nil {
				return err
			}
		}
		if u.cur.level < parent.level {
			return refuse("above_parent")
		}
		var one int
		err = u.tx.QueryRowContext(ctx, u.t.q(`SELECT 1 FROM tracker_closure WHERE tenant_id = $1 AND ancestor_id = $2 AND descendant_id = $3`),
			u.tenantID, u.cur.ID, parent.ID).Scan(&one)
		if err == nil {
			return refuse("own_subtree")
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	if err := u.t.shiftRollups(ctx, u.tx, u.tenantID, u.cur.ID, true, -1); err != nil {
		return err
	}
	if err := u.t.unlink(ctx, u.tx, u.tenantID, u.cur.ID); err != nil {
		return err
	}
	if to != "" {
		if err := u.t.link(ctx, u.tx, u.tenantID, u.cur.ID, to); err != nil {
			return err
		}
	}
	if err := u.t.shiftRollups(ctx, u.tx, u.tenantID, u.cur.ID, true, 1); err != nil {
		return err
	}
	if err := u.set(ctx, "parent_id", to); err != nil {
		return err
	}
	from := u.cur.ParentID
	u.cur.ParentID = to
	return u.record(ctx, "parent", from, to, false)
}

func (u *update) typ(ctx context.Context, p Patch) error {
	if p.TypeID == nil || *p.TypeID == u.cur.TypeID {
		return nil
	}
	level, err := u.t.level(ctx, u.tx, u.tenantID, *p.TypeID)
	if err != nil {
		return err
	}
	var parentLevel, childLevel sql.NullInt64
	if err := u.tx.QueryRowContext(ctx, u.t.q(`SELECT
	(SELECT ty.level FROM tracker_tasks pt JOIN tracker_types ty ON ty.tenant_id = pt.tenant_id AND ty.id = pt.type_id
		WHERE pt.tenant_id = $1 AND pt.id = $2),
	(SELECT MIN(ty.level) FROM tracker_tasks ct JOIN tracker_types ty ON ty.tenant_id = ct.tenant_id AND ty.id = ct.type_id
		WHERE ct.tenant_id = $3 AND ct.parent_id = $4)`), u.tenantID, u.cur.ParentID, u.tenantID, u.cur.ID).Scan(&parentLevel, &childLevel); err != nil {
		return err
	}
	if parentLevel.Valid && level < int(parentLevel.Int64) {
		return refuse("above_parent")
	}
	if childLevel.Valid && level > int(childLevel.Int64) {
		return refuse("below_children")
	}
	if err := u.set(ctx, "type_id", *p.TypeID); err != nil {
		return err
	}
	from := u.cur.TypeID
	u.cur.TypeID, u.cur.level = *p.TypeID, level
	return u.record(ctx, "type", from, *p.TypeID, false)
}

func (u *update) status(ctx context.Context, p Patch) error {
	if p.StatusID == nil || *p.StatusID == u.cur.StatusID {
		return nil
	}
	cat, err := u.t.category(ctx, u.tx, u.tenantID, *p.StatusID)
	if err != nil {
		return err
	}
	from := u.cur.StatusID
	if err := u.selfChange(ctx, func() error { return u.set(ctx, "status_id", *p.StatusID) }); err != nil {
		return err
	}
	u.cur.StatusID, u.cur.Category = *p.StatusID, cat
	return u.record(ctx, "status", from, *p.StatusID, true)
}

func (u *update) estimate(ctx context.Context, p Patch) error {
	moved := u.cur.ProjectID != u.before.ProjectID
	if p.Estimate == nil && p.Size == nil && !moved {
		return nil
	}
	est, size := u.cur.Estimate, u.cur.Size
	if p.Estimate != nil {
		est = *p.Estimate
		if p.Size == nil {
			size = ""
		}
	}
	if p.Size != nil {
		size = *p.Size
		if p.Estimate == nil {
			est = 0
		}
	}
	if moved && p.Estimate == nil && p.Size == nil {
		// Fit the estimate to the new project's scheme.
		scheme, err := u.t.scheme(ctx, u.tx, u.tenantID, u.cur.ProjectID)
		if err != nil {
			return err
		}
		switch {
		case scheme == EstimateNone:
			est, size = 0, ""
		case scheme == EstimatePoints:
			size = ""
		case size == "":
			est = 0
		}
	}
	est, err := u.t.checkEstimate(ctx, u.tx, u.tenantID, u.cur.ProjectID, est, size)
	if err != nil {
		return err
	}
	if est == u.cur.Estimate && size == u.cur.Size {
		return nil
	}
	from, fromSize := u.cur.Estimate, u.cur.Size
	if err := u.selfChange(ctx, func() error {
		_, err := u.tx.ExecContext(ctx, u.t.q(`UPDATE tracker_tasks SET estimate = $1, size = $2 WHERE tenant_id = $3 AND id = $4`), est, size, u.tenantID, u.cur.ID)
		return err
	}); err != nil {
		return err
	}
	u.cur.Estimate, u.cur.Size = est, size
	if size != fromSize {
		if err := u.record(ctx, "size", fromSize, size, false); err != nil {
			return err
		}
	}
	if est == from {
		return nil
	}
	return u.record(ctx, "estimate", strconv.FormatFloat(from, 'g', -1, 64), strconv.FormatFloat(est, 'g', -1, 64), true)
}

func (u *update) text(ctx context.Context, p Patch) error {
	title, desc := u.cur.Title, u.cur.Description
	if p.Title != nil {
		title = strings.TrimSpace(*p.Title)
		if title == "" {
			return refuse("title", "Max", 300)
		}
	}
	if p.Description != nil {
		desc = *p.Description
		if err := u.t.checkDescription(desc); err != nil {
			return err
		}
	}
	if title == u.cur.Title && desc == u.cur.Description {
		return nil
	}
	if _, err := u.tx.ExecContext(ctx, u.t.q(`UPDATE tracker_tasks SET title = $1, description = $2, search_text = $3 WHERE tenant_id = $4 AND id = $5`),
		title, desc, u.t.searchText(title, desc), u.tenantID, u.cur.ID); err != nil {
		return err
	}
	if title != u.cur.Title {
		if err := u.record(ctx, "title", u.cur.Title, title, false); err != nil {
			return err
		}
	}
	if desc != u.cur.Description {
		if err := u.record(ctx, "description", "", "", false); err != nil {
			return err
		}
	}
	u.cur.Title, u.cur.Description = title, desc
	return nil
}

func (u *update) assignee(ctx context.Context, p Patch) error {
	if p.AssigneeID == nil || *p.AssigneeID == u.cur.AssigneeID {
		return nil
	}
	if err := u.set(ctx, "assignee_id", *p.AssigneeID); err != nil {
		return err
	}
	from := u.cur.AssigneeID
	u.cur.AssigneeID = *p.AssigneeID
	return u.record(ctx, "assignee", from, *p.AssigneeID, false)
}

// History returns a visible task's changes, oldest first.
func (t *Tracker) History(ctx context.Context, idOrKey string) ([]Change, error) {
	if err := t.ensure(ctx); err != nil {
		return nil, err
	}
	tenantID := tenant.From(ctx)
	r, err := t.visible(ctx, t.db, tenantID, idOrKey)
	if err != nil {
		return nil, err
	}
	view, err := t.fields(ctx, t.db, tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := t.db.QueryContext(ctx, t.q(`SELECT seq, field, old_value, new_value, actor, time_ms, category, project_id, period_id, automation FROM tracker_history
WHERE tenant_id = $1 AND task_id = $2 ORDER BY seq`), tenantID, r.ID)
	if err != nil {
		return nil, err
	}
	var all []Change
	for rows.Next() {
		c := Change{TaskID: r.ID}
		var ms int64
		if err := rows.Scan(&c.Seq, &c.Field, &c.Old, &c.New, &c.Actor, &ms, &c.Category, &c.ProjectID, &c.PeriodID, &c.Automation); err != nil {
			_ = rows.Close()
			return nil, err
		}
		c.Time = time.UnixMilli(ms).UTC()
		all = append(all, c)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Check links after closing the rows: visible queries the pool.
	out := []Change{}
	for _, c := range all {
		if id, ok := strings.CutPrefix(c.Field, fieldFilterPre); ok {
			if _, sees := view.sees(id); !sees {
				continue // a field the caller can't see (or archived)
			}
		}
		if c.Field == "parent" {
			for _, id := range []*string{&c.Old, &c.New} {
				if *id == "" {
					continue
				}
				if _, err := t.visible(ctx, t.db, tenantID, *id); errors.Is(err, ErrNotFound) {
					*id = hiddenParent
				} else if err != nil {
					return nil, err
				}
			}
		}
		if c.Field == "link" {
			_, other, _ := strings.Cut(c.Old+c.New, ":")
			if _, err := t.visible(ctx, t.db, tenantID, other); errors.Is(err, ErrNotFound) {
				continue // a link to a task the caller can't see
			} else if err != nil {
				return nil, err
			}
		}
		out = append(out, c)
	}
	return out, nil
}

// Intervals returns a visible task's state intervals, oldest first.
func (t *Tracker) Intervals(ctx context.Context, idOrKey string) ([]Interval, error) {
	if err := t.ensure(ctx); err != nil {
		return nil, err
	}
	tenantID := tenant.From(ctx)
	r, err := t.visible(ctx, t.db, tenantID, idOrKey)
	if err != nil {
		return nil, err
	}
	rows, err := t.db.QueryContext(ctx, t.q(`SELECT from_ms, to_ms, category, project_id, estimate FROM tracker_intervals
WHERE tenant_id = $1 AND task_id = $2 ORDER BY from_seq`), tenantID, r.ID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Interval{}
	for rows.Next() {
		var iv Interval
		var from, to int64
		if err := rows.Scan(&from, &to, &iv.Category, &iv.ProjectID, &iv.Estimate); err != nil {
			return nil, err
		}
		iv.From = time.UnixMilli(from).UTC()
		if to != 0 {
			iv.To = time.UnixMilli(to).UTC()
		}
		out = append(out, iv)
	}
	return out, rows.Err()
}

// checkDescription refuses a description markdown wouldn't render: the API
// caps it in characters, markdown in bytes.
func (t *Tracker) checkDescription(desc string) error {
	if err := t.md.Check(desc); err != nil {
		return refuse("too_long")
	}
	return nil
}
