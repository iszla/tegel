package tracker

import (
	"context"
	"database/sql"

	"github.com/iszla/tegel/modules/webhooks"
)

// Webhook payloads (ADR-0016). Every event is about a task, scoped to its
// project: subscriptions whose owner can't view the project get nothing.
// Custom field values aren't sent (restricted groups would need a check
// per owner); fetch the task through the API when you need them.

// HookTask is a task in a webhook payload.
type HookTask struct {
	ID          string   `json:"id"`
	Key         string   `json:"key"`
	URL         string   `json:"url"`
	ProjectID   string   `json:"projectId"`
	TypeID      string   `json:"typeId"`
	ParentID    string   `json:"parentId,omitempty"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	StatusID    string   `json:"statusId"`
	Category    Category `json:"category"`
	AssigneeID  string   `json:"assigneeId,omitempty"`
	ReporterID  string   `json:"reporterId"`
	Estimate    float64  `json:"estimate"`
	Labels      []string `json:"labels"`
	PeriodID    string   `json:"periodId,omitempty"`
	Start       string   `json:"start,omitempty"`
	Due         string   `json:"due,omitempty"`
	Archived    bool     `json:"archived"`
	Version     int64    `json:"version"`
}

// HookTaskEvent is the data of task.created and task.updated.
type HookTaskEvent struct {
	Task HookTask `json:"task"`
	// Changes names the fields task.updated changed.
	Changes []string `json:"changes,omitempty"`
	// Actor is the subject that made the change ("user:<id>", "app:<id>").
	Actor string `json:"actor"`
}

// HookComment is a comment in a webhook payload.
type HookComment struct {
	ID       string `json:"id"`
	ParentID string `json:"parentId,omitempty"`
	Author   string `json:"author"`
	Body     string `json:"body"`
}

// HookCommentEvent is the data of comment.created.
type HookCommentEvent struct {
	Task    HookTaskRef `json:"task"`
	Comment HookComment `json:"comment"`
	Actor   string      `json:"actor"`
}

// HookTaskRef names a task.
type HookTaskRef struct {
	ID  string `json:"id"`
	Key string `json:"key"`
	URL string `json:"url"`
}

func hookTask(ctx context.Context, k Task) HookTask {
	labels := k.Labels
	if labels == nil {
		labels = []string{}
	}
	return HookTask{
		ID: k.ID, Key: k.Key, URL: taskURL(ctx, k.Key), ProjectID: k.ProjectID, TypeID: k.TypeID, ParentID: k.ParentID, Title: k.Title,
		Description: k.Description, StatusID: k.StatusID, Category: k.Category, AssigneeID: k.AssigneeID, ReporterID: k.ReporterID,
		Estimate: k.Estimate, Labels: labels, PeriodID: k.PeriodID, Start: k.Start, Due: k.Due, Archived: k.Archived, Version: k.Version,
	}
}

// changes names the fields that differ between two versions of a task.
func changes(a, b Task) []string {
	var out []string
	for _, c := range []struct {
		name string
		diff bool
	}{
		{"project", a.ProjectID != b.ProjectID},
		{"type", a.TypeID != b.TypeID},
		{"parent", a.ParentID != b.ParentID},
		{"title", a.Title != b.Title},
		{"description", a.Description != b.Description},
		{"status", a.StatusID != b.StatusID},
		{"assignee", a.AssigneeID != b.AssigneeID},
		{"estimate", a.Estimate != b.Estimate || a.Size != b.Size},
		{"period", a.PeriodID != b.PeriodID},
		{"start", a.Start != b.Start},
		{"due", a.Due != b.Due},
	} {
		if c.diff {
			out = append(out, c.name)
		}
	}
	return out
}

// emitUpdated sends task.updated for task id, as it is now, naming the
// fields changed. Update builds its event itself; this is for the writes
// that change one field outside it (archiving, labels).
func (t *Tracker) emitUpdated(ctx context.Context, tx *sql.Tx, tenantID, id string, changed ...string) error {
	if t.hooks == nil {
		return nil
	}
	r, err := t.load(ctx, tx, tenantID, id)
	if err != nil {
		return err
	}
	tasks := []Task{r.Task}
	if err := t.decorate(ctx, tx, tenantID, tasks); err != nil {
		return err
	}
	return t.emit(ctx, tx, tenantID, "task.updated", tasks[0].ProjectID, HookTaskEvent{Task: hookTask(ctx, tasks[0]), Changes: changed, Actor: subject(ctx)})
}

// emit sends an event about a task in project to the webhooks, inside
// the tracker transaction, with the tenant's current history sequence.
func (t *Tracker) emit(ctx context.Context, tx *sql.Tx, tenantID, name, projectID string, data any) error {
	if t.hooks == nil {
		return nil
	}
	var seq int64
	if err := tx.QueryRowContext(ctx, t.q(`SELECT history_seq FROM tracker_tenants WHERE tenant_id = $1`), tenantID).Scan(&seq); err != nil {
		return err
	}
	return t.hooks.Emit(ctx, tx, webhooks.Event{Name: name, Scope: projectScope(projectID), Sequence: seq},
		func(context.Context, string) (any, error) { return data, nil })
}
