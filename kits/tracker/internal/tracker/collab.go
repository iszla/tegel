package tracker

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/iszla/tegel/modules/inbox"
	"github.com/iszla/tegel/modules/tenant"
)

// Inbox kinds the tracker sends (ADR-0017). Users turn each on or off.
const (
	KindMention  = "tracker.mention"
	KindAssigned = "tracker.assigned"
	KindComment  = "tracker.comment"
	KindWatched  = "tracker.watched"
)

func inboxKinds() []inbox.Kind {
	return []inbox.Kind{
		{ID: KindMention, Name: "Mentions of you"},
		{ID: KindAssigned, Name: "Tasks assigned to you"},
		{ID: KindComment, Name: "Comments on tasks you watch"},
		{ID: KindWatched, Name: "Other changes to tasks you watch", Off: true},
		{ID: KindAppDisabled, Name: "Apps you installed whose webhook was turned off"},
	}
}

// resolveTasks turns "task:<id>" references into inbox items for the
// reader, leaving out tasks they can't see.
func (t *Tracker) resolveTasks(ctx context.Context, refs []string) (map[string]inbox.Item, error) {
	out := map[string]inbox.Item{}
	ids := make([]string, 0, len(refs))
	for _, r := range refs {
		ids = append(ids, strings.TrimPrefix(r, "task:"))
	}
	tasks, err := t.List(ctx, ListOptions{Filter: Filter{Field: FieldID, Values: ids}, Archived: true})
	if err != nil {
		return nil, err
	}
	for _, task := range tasks {
		out["task:"+task.ID] = inbox.Item{Title: task.Key + " " + task.Title, Link: taskPath(task.Key)}
	}
	return out, nil
}

// notify sends kind about task r to recipients, leaving out the actor and
// those who can't view the task's project (the inbox checks).
func (t *Tracker) notify(ctx context.Context, tx *sql.Tx, r row, kind string, recipients []string) error {
	if t.inbox == nil {
		return nil
	}
	me := doer(ctx)
	var to []string
	for _, u := range recipients {
		if u != "" && u != me && !slices.Contains(to, u) {
			to = append(to, u)
		}
	}
	if len(to) == 0 {
		return nil
	}
	return t.inbox.Notify(ctx, tx, inbox.Notification{
		Recipients: to, Kind: kind, Ref: "task:" + r.ID, Perm: PermView, Scope: projectScope(r.ProjectID), Group: "task:" + r.ID, Actor: actor(ctx),
	})
}

// watch adds watchers to a task.
func (t *Tracker) watch(ctx context.Context, tx *sql.Tx, tenantID, taskID string, users ...string) error {
	for _, u := range users {
		if u == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, t.q(`INSERT INTO tracker_watchers (tenant_id, task_id, user_id) VALUES ($1, $2, $3)
ON CONFLICT (tenant_id, task_id, user_id) DO NOTHING`), tenantID, taskID, u); err != nil {
			return err
		}
	}
	return nil
}

func (t *Tracker) watchers(ctx context.Context, q querier, tenantID, taskID string) ([]string, error) {
	rows, err := q.QueryContext(ctx, t.q(`SELECT user_id FROM tracker_watchers WHERE tenant_id = $1 AND task_id = $2 ORDER BY user_id`), tenantID, taskID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []string{}
	for rows.Next() {
		var u string
		if err := rows.Scan(&u); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// created watches and notifies for a new task.
func (t *Tracker) created(ctx context.Context, tx *sql.Tx, tenantID string, r row) error {
	if err := t.watch(ctx, tx, tenantID, r.ID, doer(ctx), r.AssigneeID); err != nil {
		return err
	}
	if err := t.notify(ctx, tx, r, KindMention, t.md.Parse(r.Description).Mentions); err != nil {
		return err
	}
	return t.notify(ctx, tx, r, KindAssigned, []string{r.AssigneeID})
}

// updated watches and notifies after a change: the new assignee, people
// newly mentioned in the description, then the other watchers.
func (t *Tracker) updated(ctx context.Context, tx *sql.Tx, tenantID string, before Task, r row) error {
	told := []string{}
	if r.AssigneeID != before.AssigneeID && r.AssigneeID != "" {
		if err := t.watch(ctx, tx, tenantID, r.ID, r.AssigneeID); err != nil {
			return err
		}
		if err := t.notify(ctx, tx, r, KindAssigned, []string{r.AssigneeID}); err != nil {
			return err
		}
		told = append(told, r.AssigneeID)
	}
	if r.Description != before.Description {
		had := t.md.Parse(before.Description).Mentions
		var fresh []string
		for _, m := range t.md.Parse(r.Description).Mentions {
			if !slices.Contains(had, m) && !slices.Contains(told, m) {
				fresh = append(fresh, m)
			}
		}
		if err := t.notify(ctx, tx, r, KindMention, fresh); err != nil {
			return err
		}
		told = append(told, fresh...)
	}
	watchers, err := t.watchers(ctx, tx, tenantID, r.ID)
	if err != nil {
		return err
	}
	return t.notify(ctx, tx, r, KindWatched, slices.DeleteFunc(watchers, func(u string) bool { return slices.Contains(told, u) }))
}

// Watch makes the caller watch a task they can see.
func (t *Tracker) Watch(ctx context.Context, idOrKey string) error {
	return t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		r, err := t.visible(ctx, tx, tenantID, idOrKey)
		if err != nil {
			return err
		}
		return t.watch(ctx, tx, tenantID, r.ID, actor(ctx))
	})
}

// Unwatch stops the caller watching a task.
func (t *Tracker) Unwatch(ctx context.Context, idOrKey string) error {
	return t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		r, err := t.visible(ctx, tx, tenantID, idOrKey)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, t.q(`DELETE FROM tracker_watchers WHERE tenant_id = $1 AND task_id = $2 AND user_id = $3`), tenantID, r.ID, actor(ctx))
		return err
	})
}

// Watchers are the user ids watching a visible task, sorted.
func (t *Tracker) Watchers(ctx context.Context, idOrKey string) ([]string, error) {
	if err := t.ensure(ctx); err != nil {
		return nil, err
	}
	tenantID := tenant.From(ctx)
	r, err := t.visible(ctx, t.db, tenantID, idOrKey)
	if err != nil {
		return nil, err
	}
	return t.watchers(ctx, t.db, tenantID, r.ID)
}

// Watching says whether the caller watches a visible task.
func (t *Tracker) Watching(ctx context.Context, idOrKey string) (bool, error) {
	w, err := t.Watchers(ctx, idOrKey)
	return slices.Contains(w, actor(ctx)), err
}

// Comment is a comment on a task. A deleted one keeps its place (its
// replies stay) with an empty body.
type Comment struct {
	ID, TaskID, ParentID, Author string
	Automation                   string // the one that wrote it, in Author's name
	Body                         string // markdown
	HTML                         string // rendered for the caller
	Created, Edited              time.Time
	Deleted                      bool
}

// NewComment is a comment to add; ParentID makes it a reply to a
// top-level comment.
type NewComment struct {
	ParentID string
	Body     string
}

const maxCommentBytes = 64 << 10

func checkBody(body string) (string, error) {
	body = strings.TrimSpace(body)
	if body == "" {
		return "", refuse("comment_empty")
	}
	if len(body) > maxCommentBytes {
		return "", refuse("too_long")
	}
	return body, nil
}

// AddComment comments on a task. The caller needs PermEdit on its project.
// They start watching it; mentioned people and the other watchers are
// told.
func (t *Tracker) AddComment(ctx context.Context, idOrKey string, nc NewComment) (Comment, error) {
	body, err := checkBody(nc.Body)
	if err != nil {
		return Comment{}, err
	}
	var id string
	err = t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		r, err := t.visible(ctx, tx, tenantID, idOrKey)
		if err != nil {
			return err
		}
		if err := t.can(ctx, tx, PermEdit, projectScope(r.ProjectID)); err != nil {
			return err
		}
		if nc.ParentID != "" {
			var task, parent string
			err := tx.QueryRowContext(ctx, t.q(`SELECT task_id, parent_id FROM tracker_comments WHERE tenant_id = $1 AND id = $2`), tenantID, nc.ParentID).Scan(&task, &parent)
			if errors.Is(err, sql.ErrNoRows) || (err == nil && task != r.ID) {
				return fmt.Errorf("%w: no comment %q on this task", ErrInvalid, nc.ParentID)
			}
			if err != nil {
				return err
			}
			if parent != "" {
				return fmt.Errorf("%w: reply to the top comment instead", ErrInvalid)
			}
		}
		id = newID("cmt_")
		// Comments list in creation order: keep created_ms strictly
		// increasing per task (writes are serialized by the tenant lock).
		var last int64
		if err := tx.QueryRowContext(ctx, t.q(`SELECT COALESCE(MAX(created_ms), 0) FROM tracker_comments WHERE tenant_id = $1 AND task_id = $2`), tenantID, r.ID).Scan(&last); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, t.q(`INSERT INTO tracker_comments (tenant_id, id, task_id, parent_id, author, body, created_ms, automation) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`),
			tenantID, id, r.ID, nc.ParentID, actor(ctx), body, max(t.millis(), last+1), automation(ctx)); err != nil {
			return err
		}
		mentions := t.md.Parse(body).Mentions
		watchers, err := t.watchers(ctx, tx, tenantID, r.ID)
		if err != nil {
			return err
		}
		if err := t.watch(ctx, tx, tenantID, r.ID, doer(ctx)); err != nil {
			return err
		}
		if err := t.notify(ctx, tx, r, KindMention, mentions); err != nil {
			return err
		}
		if err := t.notify(ctx, tx, r, KindComment, slices.DeleteFunc(watchers, func(u string) bool { return slices.Contains(mentions, u) })); err != nil {
			return err
		}
		if err := t.announceComments(ctx, tx, r); err != nil {
			return err
		}
		if err := t.raiseID(ctx, tx, tenantID, eventCommented, r.ID, r.ProjectID); err != nil {
			return err
		}
		return t.emit(ctx, tx, tenantID, "comment.created", r.ProjectID, HookCommentEvent{
			Task:    HookTaskRef{ID: r.ID, Key: r.Key, URL: taskURL(ctx, r.Key)},
			Comment: HookComment{ID: id, ParentID: nc.ParentID, Author: subject(ctx), Body: body},
			Actor:   subject(ctx),
		})
	})
	if err != nil {
		return Comment{}, err
	}
	return t.comment(ctx, id)
}

// EditComment changes the caller's own comment.
func (t *Tracker) EditComment(ctx context.Context, id, body string) (Comment, error) {
	body, err := checkBody(body)
	if err != nil {
		return Comment{}, err
	}
	err = t.ownComment(ctx, id, false, func(tx *sql.Tx, tenantID string) error {
		_, err := tx.ExecContext(ctx, t.q(`UPDATE tracker_comments SET body = $1, edited_ms = $2 WHERE tenant_id = $3 AND id = $4`), body, t.millis(), tenantID, id)
		return err
	})
	if err != nil {
		return Comment{}, err
	}
	return t.comment(ctx, id)
}

// DeleteComment deletes a comment: the caller's own, or any with
// PermManage on the project. Its place and replies stay.
func (t *Tracker) DeleteComment(ctx context.Context, id string) error {
	return t.ownComment(ctx, id, true, func(tx *sql.Tx, tenantID string) error {
		_, err := tx.ExecContext(ctx, t.q(`UPDATE tracker_comments SET body = '', deleted_ms = $1 WHERE tenant_id = $2 AND id = $3`), t.millis(), tenantID, id)
		return err
	})
}

// ownComment runs fn on a live comment the caller wrote (or, with
// manage, may moderate), then tells open views.
func (t *Tracker) ownComment(ctx context.Context, id string, manage bool, fn func(tx *sql.Tx, tenantID string) error) error {
	return t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		var taskID, author string
		var deleted int64
		err := tx.QueryRowContext(ctx, t.q(`SELECT task_id, author, deleted_ms FROM tracker_comments WHERE tenant_id = $1 AND id = $2`), tenantID, id).Scan(&taskID, &author, &deleted)
		if errors.Is(err, sql.ErrNoRows) || deleted != 0 {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		r, err := t.visible(ctx, tx, tenantID, taskID)
		if err != nil {
			return err
		}
		if author != actor(ctx) {
			if !manage {
				return ErrForbidden
			}
			if err := t.can(ctx, tx, PermManage, projectScope(r.ProjectID)); err != nil {
				return err
			}
		}
		if err := fn(tx, tenantID); err != nil {
			return err
		}
		return t.announceComments(ctx, tx, r)
	})
}

const commentColumns = `id, task_id, parent_id, author, body, created_ms, edited_ms, deleted_ms, automation`

// scanComment reads a comment without rendering it: rendering queries
// the pool, so it must not run while rows hold a connection.
func scanComment(s scanner) (Comment, error) {
	var c Comment
	var created, edited, deleted int64
	if err := s.Scan(&c.ID, &c.TaskID, &c.ParentID, &c.Author, &c.Body, &created, &edited, &deleted, &c.Automation); err != nil {
		return c, err
	}
	c.Created = time.UnixMilli(created)
	if edited != 0 {
		c.Edited = time.UnixMilli(edited)
	}
	c.Deleted = deleted != 0
	return c, nil
}

// render fills in a live comment's HTML for the caller.
func (t *Tracker) render(ctx context.Context, c *Comment) error {
	if c.Deleted {
		return nil
	}
	html, err := t.renderDescription(ctx, c.Body)
	c.HTML = html
	return err
}

func (t *Tracker) comment(ctx context.Context, id string) (Comment, error) {
	c, err := scanComment(t.db.QueryRowContext(ctx, t.q(`SELECT `+commentColumns+` FROM tracker_comments WHERE tenant_id = $1 AND id = $2`), tenant.From(ctx), id))
	if err != nil {
		return c, err
	}
	return c, t.render(ctx, &c)
}

// Comments are a visible task's comments, oldest first; replies follow
// their parent in the UI by ParentID.
func (t *Tracker) Comments(ctx context.Context, idOrKey string) ([]Comment, error) {
	if err := t.ensure(ctx); err != nil {
		return nil, err
	}
	tenantID := tenant.From(ctx)
	r, err := t.visible(ctx, t.db, tenantID, idOrKey)
	if err != nil {
		return nil, err
	}
	rows, err := t.db.QueryContext(ctx, t.q(`SELECT `+commentColumns+` FROM tracker_comments WHERE tenant_id = $1 AND task_id = $2 ORDER BY created_ms, id`), tenantID, r.ID)
	if err != nil {
		return nil, err
	}
	out := []Comment{}
	for rows.Next() {
		c, err := scanComment(rows)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		out = append(out, c)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Render after closing the rows: rendering queries the pool.
	for i := range out {
		if err := t.render(ctx, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Labels: lowercase, no spaces, up to 40 bytes.
var labelPattern = regexp.MustCompile(`^[\p{Ll}\p{N}][\p{Ll}\p{N}._:/-]{0,39}$`)

const maxLabels = 20

// checkLabels returns labels in lowercase, sorted and each once.
func checkLabels(labels []string) ([]string, error) {
	var clean []string
	for _, l := range labels {
		l = strings.ToLower(strings.TrimSpace(l))
		if l == "" || slices.Contains(clean, l) {
			continue
		}
		if !labelPattern.MatchString(l) {
			return nil, refuse("label", "Label", l)
		}
		clean = append(clean, l)
	}
	if len(clean) > maxLabels {
		return nil, refuse("labels", "Max", maxLabels)
	}
	slices.Sort(clean)
	return clean, nil
}

// SetLabels replaces a task's labels. The caller needs PermEdit on its
// project. Labels are lowercased and de-duplicated.
func (t *Tracker) SetLabels(ctx context.Context, idOrKey string, labels []string) error {
	clean, err := checkLabels(labels)
	if err != nil {
		return err
	}
	return t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		r, err := t.visible(ctx, tx, tenantID, idOrKey)
		if err != nil {
			return err
		}
		if err := t.can(ctx, tx, PermEdit, projectScope(r.ProjectID)); err != nil {
			return err
		}
		have, err := t.labelsOf(ctx, tx, tenantID, r.ID)
		if err != nil {
			return err
		}
		if slices.Equal(have, clean) {
			return nil
		}
		if _, err := tx.ExecContext(ctx, t.q(`DELETE FROM tracker_labels WHERE tenant_id = $1 AND task_id = $2`), tenantID, r.ID); err != nil {
			return err
		}
		for _, l := range clean {
			if _, err := tx.ExecContext(ctx, t.q(`INSERT INTO tracker_labels (tenant_id, task_id, label) VALUES ($1, $2, $3)`), tenantID, r.ID, l); err != nil {
				return err
			}
		}
		if _, err := t.record(ctx, tx, r, "labels", strings.Join(have, " "), strings.Join(clean, " ")); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, t.q(`UPDATE tracker_tasks SET version = version + 1, updated_ms = $1 WHERE tenant_id = $2 AND id = $3`), t.millis(), tenantID, r.ID); err != nil {
			return err
		}
		if err := t.announce(ctx, tx, tenantID, []string{r.ID}, nil); err != nil {
			return err
		}
		return t.emitUpdated(ctx, tx, tenantID, r.ID, "labels")
	})
}

func (t *Tracker) labelsOf(ctx context.Context, q querier, tenantID, taskID string) ([]string, error) {
	rows, err := q.QueryContext(ctx, t.q(`SELECT label FROM tracker_labels WHERE tenant_id = $1 AND task_id = $2 ORDER BY label`), tenantID, taskID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var l string
		if err := rows.Scan(&l); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// fillLabels sets the tasks' labels.
func (t *Tracker) fillLabels(ctx context.Context, q querier, tenantID string, tasks []Task) error {
	if len(tasks) == 0 {
		return nil
	}
	index := map[string]*Task{}
	ids := make([]string, 0, len(tasks))
	for i := range tasks {
		tasks[i].Labels = []string{}
		index[tasks[i].ID] = &tasks[i]
		ids = append(ids, tasks[i].ID)
	}
	b := &sqlBuilder{t: t}
	query := `SELECT task_id, label FROM tracker_labels WHERE tenant_id = ` + b.arg(tenantID) + ` AND task_id IN (` + b.args(ids) + `) ORDER BY label`
	rows, err := q.QueryContext(ctx, t.q(b.number(query)), b.values...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, l string
		if err := rows.Scan(&id, &l); err != nil {
			return err
		}
		index[id].Labels = append(index[id].Labels, l)
	}
	return rows.Err()
}

// LabelCount is a label and how many live tasks the caller can see carry it.
type LabelCount struct {
	Label string
	Count int
}

// Labels are the labels on tasks the caller can see, most used first.
func (t *Tracker) Labels(ctx context.Context) ([]LabelCount, error) {
	if err := t.ensure(ctx); err != nil {
		return nil, err
	}
	tenantID := tenant.From(ctx)
	scopes, all, err := t.az.Scopes(ctx, PermView)
	if err != nil {
		return nil, err
	}
	b := &sqlBuilder{t: t}
	query := `SELECT l.label, COUNT(*) FROM tracker_labels l JOIN tracker_tasks tk ON tk.tenant_id = l.tenant_id AND tk.id = l.task_id
WHERE l.tenant_id = ` + b.arg(tenantID) + ` AND tk.archived_ms = 0`
	if !all {
		var projects []string
		for _, s := range scopes {
			if p, ok := strings.CutPrefix(s, "project:"); ok {
				projects = append(projects, p)
			}
		}
		if len(projects) == 0 {
			return []LabelCount{}, nil
		}
		query += ` AND tk.project_id IN (` + b.args(projects) + `)`
	}
	query += ` GROUP BY l.label ORDER BY COUNT(*) DESC, l.label LIMIT 500`
	rows, err := t.db.QueryContext(ctx, t.q(b.number(query)), b.values...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []LabelCount{}
	for rows.Next() {
		var lc LabelCount
		if err := rows.Scan(&lc.Label, &lc.Count); err != nil {
			return nil, err
		}
		out = append(out, lc)
	}
	return out, rows.Err()
}
