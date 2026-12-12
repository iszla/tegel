package tracker

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/iszla/tegel/kits/tracker/internal/workspace"
	"github.com/iszla/tegel/modules/automations"
	"github.com/iszla/tegel/modules/i18n"
	"github.com/iszla/tegel/modules/mcp"
	"github.com/iszla/tegel/modules/tenant"
)

// subjectTask is the automations' id of tasks.
const subjectTask = "task"

// What rules can wait for.
const (
	eventCreated       = "task.created"
	eventStatusChanged = "task.status_changed"
	eventAssigned      = "task.assigned"
	eventCommented     = "task.commented"
	eventDue           = "task.due"
)

func (t *Tracker) wireAutomations() {
	event := func(id, label string) automations.EventType {
		return automations.EventType{ID: id, Label: "tracker.event_" + label, Subject: subjectTask, Perm: PermView}
	}
	text := func(id, label string) automations.Field {
		return automations.Field{ID: id, Label: label, Kind: automations.Text}
	}
	person := func(id, label, ref string) automations.Field {
		return automations.Field{ID: id, Label: label, Ref: ref, Kind: automations.Person}
	}
	choice := func(id, label string, options func(context.Context) ([]automations.Item, error)) automations.Field {
		return automations.Field{ID: id, Label: label, Kind: automations.Choice, Options: options}
	}
	required := func(f automations.Field) automations.Field {
		f.Required = true
		return f
	}
	long := func(f automations.Field) automations.Field {
		f.Long = true
		return f
	}
	status := choice("status", "tracker.field_status", t.statusItems)
	project := choice("project", "tracker.field_project", t.projectItems)
	typ := choice("type", "tracker.field_type", t.typeItems)
	who := person("who", "tracker.field_assignee", "")
	task := []string{subjectTask}
	t.ws.Automate(workspace.Automation{
		Subjects: []automations.Subject{{ID: subjectTask, Label: "tracker.subject_task", Load: t.loadTask, Fields: []automations.Field{
			text("title", "tracker.field_title"), text("key", "tracker.field_key"), project, typ, status,
			choice("category", "tracker.field_category", t.categoryItems),
			person("assignee", "tracker.field_assignee", "tracker.ref_assignee"), person("reporter", "tracker.field_reporter", "tracker.ref_reporter"),
			{ID: "due", Label: "tracker.field_due", Kind: automations.Date},
			text("labels", "tracker.field_labels"),
		}}},
		Events: []automations.EventType{
			event(eventCreated, "created"), event(eventStatusChanged, "status_changed"), event(eventAssigned, "assigned"), event(eventCommented, "commented"), event(eventDue, "due"),
		},
		Actions: []automations.ActionType{
			{ID: "tracker.create", Label: "tracker.action_create", Run: t.autoCreate, Params: []automations.Field{
				required(project), required(typ), required(text("title", "tracker.field_title")), who,
				choice("days", "tracker.field_due", t.dayItems), long(text("text", "tracker.field_description")),
			}},
			{ID: "tracker.status", Label: "tracker.action_status", Subjects: task, Run: t.autoStatus, Params: []automations.Field{required(status)}},
			{ID: "tracker.assign", Label: "tracker.action_assign", Subjects: task, Run: t.autoAssign, Params: []automations.Field{required(who)}},
			{ID: "tracker.comment", Label: "tracker.action_comment", Subjects: task, Run: t.autoComment, Params: []automations.Field{required(long(text("text", "tracker.field_comment")))}},
		},
		Records: map[string]func(context.Context, []string) (map[string]workspace.Hit, error){subjectTask: t.taskHits},
		Ideas:   t.ideas(),
	})
}

// ideas are automations to start from.
func (t *Tracker) ideas() []workspace.Idea {
	notify := func(p *i18n.Printer, who, message string) []automations.Action {
		return []automations.Action{{Type: "workspace.notify", Params: map[string]string{"who": who, "message": p.T(message)}}}
	}
	is := func(field, value string) []automations.Condition {
		return []automations.Condition{{Field: field, Op: automations.Is, Value: value}}
	}
	return []workspace.Idea{
		{Name: "tracker.idea_done", About: "tracker.idea_done_about", Rule: func(_ context.Context, p *i18n.Printer) (automations.Rule, error) {
			return automations.Rule{Event: eventStatusChanged, Conditions: is("category", string(Done)), Actions: notify(p, "{reporter}", "tracker.idea_done_message")}, nil
		}},
		{Name: "tracker.idea_due", About: "tracker.idea_due_about", Rule: func(_ context.Context, p *i18n.Printer) (automations.Rule, error) {
			return automations.Rule{
				Event: eventDue, Conditions: []automations.Condition{{Field: "assignee", Op: automations.NotEmpty}}, Actions: notify(p, "{assignee}", "tracker.idea_due_message"),
			}, nil
		}},
		{Name: "tracker.idea_blocked", About: "tracker.idea_blocked_about", Rule: func(_ context.Context, p *i18n.Printer) (automations.Rule, error) {
			return automations.Rule{
				Event: eventStatusChanged, Conditions: is("category", string(Blocked)), Wait: 3 * 24 * time.Hour,
				Actions: []automations.Action{{Type: "tracker.comment", Params: map[string]string{"text": p.T("tracker.idea_blocked_text")}}},
			}, nil
		}},
	}
}

func (t *Tracker) projectItems(ctx context.Context) ([]automations.Item, error) {
	list, err := t.Projects(ctx, false)
	out := make([]automations.Item, len(list))
	for i, p := range list {
		out[i] = automations.Item{ID: p.ID, Name: p.Name}
	}
	return out, err
}

func (t *Tracker) typeItems(ctx context.Context) ([]automations.Item, error) {
	list, err := t.Types(ctx)
	out := make([]automations.Item, len(list))
	for i, x := range list {
		out[i] = automations.Item{ID: x.ID, Name: x.Name}
	}
	return out, err
}

func (t *Tracker) statusItems(ctx context.Context) ([]automations.Item, error) {
	list, err := t.Statuses(ctx)
	out := make([]automations.Item, len(list))
	for i, s := range list {
		out[i] = automations.Item{ID: s.ID, Name: s.Name}
	}
	return out, err
}

func (t *Tracker) categoryItems(ctx context.Context) ([]automations.Item, error) {
	return t.items(ctx, "tracker.category_", string(ToDo), string(InProgress), string(Blocked), string(Done)), nil
}

func (t *Tracker) dayItems(ctx context.Context) ([]automations.Item, error) {
	return t.items(ctx, "tracker.days_", "0", "1", "7", "14", "30"), nil
}

// items are choices whose names are texts.
func (t *Tracker) items(ctx context.Context, prefix string, ids ...string) []automations.Item {
	texts := t.ws.Texts.For(ctx)
	out := make([]automations.Item, len(ids))
	for i, id := range ids {
		out[i] = automations.Item{ID: id, Name: texts.T(prefix + id)}
	}
	return out
}

// taskValues are what rules compare.
func taskValues(k Task) automations.Values {
	return automations.Values{
		"title": k.Title, "key": k.Key, "project": k.ProjectID, "type": k.TypeID, "status": k.StatusID, "category": string(k.Category),
		"assignee": k.AssigneeID, "reporter": k.ReporterID, "due": k.Due, "labels": k.Labels,
	}
}

// loadTask is a task's values as a text shows them. An archived task is out
// of the way, also for rules.
func (t *Tracker) loadTask(ctx context.Context, id string) (automations.Values, error) {
	k, err := t.Task(ctx, id)
	if err != nil {
		return nil, err
	}
	if k.Archived {
		return nil, ErrNotFound
	}
	v := taskValues(k)
	for field, options := range map[string]func(context.Context) ([]automations.Item, error){
		"project": t.projectItems, "type": t.typeItems, "status": t.statusItems, "category": t.categoryItems,
	} {
		items, err := options(ctx)
		if err != nil {
			return nil, err
		}
		for _, x := range items {
			if x.ID == v[field] {
				v[field] = automations.Shown{Value: x.ID, Text: x.Name}
			}
		}
	}
	for field, id := range map[string]string{"assignee": k.AssigneeID, "reporter": k.ReporterID} {
		if id == "" {
			continue
		}
		p, err := t.ws.Person(ctx, id)
		if err != nil {
			return nil, err
		}
		v[field] = automations.Shown{Value: id, Text: p.Name}
	}
	return v, nil
}

// raise tells the automations what has happened to a decorated task, in tx.
func (t *Tracker) raise(ctx context.Context, tx *sql.Tx, event string, k Task) error {
	return t.ws.Raise(ctx, tx, automations.Event{Type: event, Record: k.ID, Scope: projectScope(k.ProjectID), Values: taskValues(k)})
}

// raiseID is raise for a task that isn't at hand; it is only read when a
// rule waits for the event.
func (t *Tracker) raiseID(ctx context.Context, tx *sql.Tx, tenantID, event, id, projectID string) error {
	return t.ws.Raise(ctx, tx, automations.Event{Type: event, Record: id, Scope: projectScope(projectID), Fill: func(ctx context.Context) (automations.Values, error) {
		r, err := t.load(ctx, tx, tenantID, id)
		if err != nil {
			return nil, err
		}
		tasks := []Task{r.Task}
		err = t.fillLabels(ctx, tx, tenantID, tasks)
		return taskValues(tasks[0]), err
	}})
}

// raiseChange tells the automations about an update.
func (t *Tracker) raiseChange(ctx context.Context, tx *sql.Tx, before, k Task) error {
	if k.StatusID != before.StatusID {
		if err := t.raise(ctx, tx, eventStatusChanged, k); err != nil {
			return err
		}
	}
	if k.AssigneeID != before.AssigneeID && k.AssigneeID != "" {
		return t.raise(ctx, tx, eventAssigned, k)
	}
	return nil
}

func (t *Tracker) autoCreate(ctx context.Context, call automations.Call) error {
	due := ""
	if d := call.Params["days"]; d != "" {
		days, err := strconv.Atoi(d)
		if err != nil {
			return fmt.Errorf("%w: days %q", ErrInvalid, d)
		}
		due = t.now().UTC().AddDate(0, 0, days).Format(dateLayout)
	}
	_, err := t.CreateTask(ctx, NewTask{
		ProjectID: call.Params["project"], TypeID: call.Params["type"], Title: call.Params["title"], Description: call.Params["text"], AssigneeID: call.Params["who"], Due: due,
	})
	return err
}

func (t *Tracker) autoStatus(ctx context.Context, call automations.Call) error {
	_, err := t.Update(ctx, call.ID(subjectTask), Patch{StatusID: new(call.Params["status"])})
	return err
}

func (t *Tracker) autoAssign(ctx context.Context, call automations.Call) error {
	_, err := t.Update(ctx, call.ID(subjectTask), Patch{AssigneeID: new(call.Params["who"])})
	return err
}

func (t *Tracker) autoComment(ctx context.Context, call automations.Call) error {
	_, err := t.AddComment(ctx, call.ID(subjectTask), NewComment{Body: call.Params["text"]})
	return err
}

func (t *Tracker) taskHits(ctx context.Context, ids []string) (map[string]workspace.Hit, error) {
	tasks, err := t.List(ctx, ListOptions{Filter: Filter{Field: FieldID, Values: ids}, Archived: true})
	out := map[string]workspace.Hit{}
	for _, k := range tasks {
		out[k.ID] = workspace.Hit{Title: k.Title, Detail: k.Key, Path: taskPath(k.Key)}
	}
	return out, err
}

// byAssistant is written instead of an automation's name for what an AI
// assistant did for somebody. The screens know it.
const byAssistant = "mcp:assistant"

// automation is the name of the one at work in ctx, or "".
func automation(ctx context.Context) string {
	if mcp.Assistant(ctx) {
		return byAssistant
	}
	_, name, _ := automations.FromContext(ctx)
	return name
}

// doer is the user who does something themselves: "" when it is done for
// them by an automation, which they are told of like anybody else.
func doer(ctx context.Context) string {
	if _, _, ok := automations.FromContext(ctx); ok {
		return ""
	}
	return actor(ctx)
}

const dueBatch = 200

// TellDue tells the automations about tasks that have become due and aren't
// done, once for each due date. The hourly tracker-due job runs it.
func (t *Tracker) TellDue(ctx context.Context) error {
	ids, err := t.tenants(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, id := range ids {
		for {
			n, err := t.tellDue(tenant.With(ctx, id))
			if err != nil {
				errs = append(errs, fmt.Errorf("tracker: due tasks in %s: %w", id, err))
			}
			if err != nil || n < dueBatch {
				break
			}
		}
	}
	return errors.Join(errs...)
}

func (t *Tracker) tellDue(ctx context.Context) (int, error) {
	type due struct{ id, project string }
	var list []due
	err := t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		rows, err := tx.QueryContext(ctx, t.q(`SELECT t.id, t.project_id FROM tracker_tasks t
JOIN tracker_statuses s ON s.tenant_id = t.tenant_id AND s.id = t.status_id
WHERE t.tenant_id = $1 AND t.due_date <> '' AND t.due_date <= $2 AND t.due_told <> t.due_date AND t.archived_ms = 0 AND s.category <> 'done'
ORDER BY t.due_date, t.id LIMIT $3`), tenantID, t.now().UTC().Format(dateLayout), dueBatch)
		if err != nil {
			return err
		}
		for rows.Next() {
			var d due
			if err := rows.Scan(&d.id, &d.project); err != nil {
				_ = rows.Close()
				return err
			}
			list = append(list, d)
		}
		_ = rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, d := range list {
			if _, err := tx.ExecContext(ctx, t.q(`UPDATE tracker_tasks SET due_told = due_date WHERE tenant_id = $1 AND id = $2`), tenantID, d.id); err != nil {
				return err
			}
			if err := t.raiseID(ctx, tx, tenantID, eventDue, d.id, d.project); err != nil {
				return err
			}
		}
		return nil
	})
	return len(list), err
}
