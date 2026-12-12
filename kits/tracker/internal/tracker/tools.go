package tracker

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/iszla/tegel/kits/tracker/internal/workspace"
	"github.com/iszla/tegel/modules/mcp"
)

// wireTools gives people's AI assistants the tracker (ADR-0028). The tools
// take and answer names where the API has ids, and call the same functions,
// which check what the person may do.
func (t *Tracker) wireTools() {
	t.ws.ExplainTools(`Tools that start with tracker_ are the issue tracker: tasks in projects.
- A task has a key such as BE-42. Use keys when you talk about tasks.
- Types have levels, such as initiative, epic, task, sub-task. A task can have a parent of the same or a higher level. Initiatives and epics are the roadmap.
- Statuses have names of the company's own, and each counts as todo, in_progress, blocked or done. Ask tracker_overview for the names of projects, types, statuses, periods, boards and labels before you use them.
- Descriptions and comments are markdown. Mention somebody with @[Name](user:id), with their id from workspace_about: they get a notification.
- Look for an existing task before you add one. Say in a comment why you changed something when it isn't obvious.`)
	add(t, mcp.Tool{Name: "tracker_overview", Title: "What the tracker has", Description: "Lists projects, types of tasks, statuses, planning periods, boards and labels by name. Other tools take these names. Call it once before you find, add or change tasks."}, t.toolOverview)
	add(t, mcp.Tool{Name: "tracker_find_tasks", Title: "Find tasks", Description: "Finds tasks that match everything you give, the most recently changed first. Leave a field out to not filter on it. Done tasks are included unless you choose categories. Returns a short form; use tracker_get_task for the description and comments."}, t.toolFind)
	add(t, mcp.Tool{Name: "tracker_get_task", Title: "Read a task", Description: "Returns a task with its description, parent, sub-tasks, links, files, own fields and comments, and its history if you ask for it."}, t.toolGet)
	add(t, mcp.Tool{Name: "tracker_create_task", Title: "Add a task", Writes: true, Description: "Adds a task to a project, or under a parent, and returns it with its key. Give it a title that says what should be done, and a description with what somebody needs to know to do it."}, t.toolCreate)
	add(t, mcp.Tool{Name: "tracker_update_task", Title: "Change a task", Writes: true, Description: "Changes the fields you give and leaves the others: status, assignee, title, description, dates, estimate, labels, parent, type or project. An empty text clears a field. Returns the task."}, t.toolUpdate)
	add(t, mcp.Tool{Name: "tracker_comment", Title: "Comment on a task", Writes: true, Description: "Adds a comment in the person's name. Those who follow the task are told."}, t.toolComment)
	add(t, mcp.Tool{Name: "tracker_link_tasks", Title: "Link two tasks", Writes: true, Description: "Says how one task relates to another, or removes such a link."}, t.toolLink)
	add(t, mcp.Tool{Name: "tracker_archive_task", Title: "Archive a task", Writes: true, Description: "Hides a task and all its sub-tasks from lists and boards, or brings them back. Nothing is deleted. Use it for what was added by mistake; finished work gets a status that counts as done instead."}, t.toolArchive)
	add(t, mcp.Tool{Name: "tracker_board", Title: "Read a board", Description: "Returns a board's columns with their tasks in order."}, t.toolBoard)
	add(t, mcp.Tool{Name: "tracker_create_board", Title: "Add a board", Writes: true, Description: "Adds a board to a project. Each column has one or more statuses. The person has to lead the project."}, t.toolCreateBoard)
	add(t, mcp.Tool{Name: "tracker_create_project", Title: "Add a project", Writes: true, Description: "Adds a project with a board. Its key comes before the number of each task and is hard to change later."}, t.toolCreateProject)
	add(t, mcp.Tool{Name: "tracker_roadmap", Title: "Read the roadmap", Description: "Lists initiatives and epics with dates, period and how much of the work under them is done, the earliest start first."}, t.toolRoadmap)
	add(t, mcp.Tool{Name: "tracker_plan", Title: "Read a period's plan", Description: "Says how much work is planned for a planning period, done and possible per project, and which tasks are due after it ends."}, t.toolPlan)
	add(t, mcp.Tool{Name: "tracker_create_period", Title: "Add a planning period", Writes: true, Description: "Adds a planning period right before the first or right after the last one. Admins only."}, t.toolCreatePeriod)
	add(t, mcp.Tool{Name: "tracker_report", Title: "How work flows", Description: "For a time range: how many tasks were finished, how long they took, what is in progress or blocked and for how long, and how the last periods went against their plan."}, t.toolReport)
	add(t, mcp.Tool{Name: "tracker_my_time", Title: "Read logged time", Description: "Lists the time the person has logged, per day."}, t.toolMyTime)
	add(t, mcp.Tool{Name: "tracker_log_time", Title: "Log time", Writes: true, Description: "Sets the person's time for a day on an initiative or epic, or on a project in general. It replaces what was logged for the same day and task; 0 minutes removes it. Only in projects that log time."}, t.toolLogTime)
}

// add is workspace.AddTool, once the company has its types and statuses.
func add[In, Out any](t *Tracker, tool mcp.Tool, fn func(context.Context, In) (Out, error)) {
	workspace.AddTool(t.ws, tool, func(ctx context.Context, in In) (Out, error) {
		if err := t.ensure(ctx); err != nil {
			var none Out
			return none, err
		}
		return fn(ctx, in)
	})
}

// names are what the tools call things by. They are read once per call.
type names struct {
	projects []Project
	types    []Type
	statuses []Status
	periods  []Period
	members  []workspace.Member
	fields   map[string][]Field // by project
}

func (t *Tracker) names(ctx context.Context) (*names, error) {
	n := &names{fields: map[string][]Field{}}
	var err error
	if n.projects, err = t.Projects(ctx, true); err != nil {
		return nil, err
	}
	if n.types, err = t.Types(ctx); err != nil {
		return nil, err
	}
	if n.statuses, err = t.Statuses(ctx); err != nil {
		return nil, err
	}
	if n.periods, err = t.Periods(ctx); err != nil {
		return nil, err
	}
	n.members, err = t.ws.Members(ctx)
	return n, err
}

func (n *names) project(name string) (Project, error) {
	return workspace.Pick("project", name, n.projects, func(p Project) []string { return []string{p.ID, p.Name, p.Key} })
}

func (n *names) kind(name string) (Type, error) {
	return workspace.Pick("type", name, n.types, func(v Type) []string { return []string{v.ID, v.Name} })
}

func (n *names) status(name string) (Status, error) {
	return workspace.Pick("status", name, n.statuses, func(v Status) []string { return []string{v.ID, v.Name} })
}

// period also knows "current", "next" and "previous".
func (n *names) period(name string, now time.Time) (Period, error) {
	today, list := now.UTC().Format(dateLayout), slices.SortedFunc(slices.Values(n.periods), func(a, b Period) int { return strings.Compare(a.Start, b.Start) })
	current := slices.IndexFunc(list, func(p Period) bool { return p.Start <= today && today <= p.End })
	if by, ok := map[string]int{"current": 0, "next": 1, "previous": -1}[strings.ToLower(strings.TrimSpace(name))]; ok {
		if at := current + by; current >= 0 && at >= 0 && at < len(list) {
			return list[at], nil
		}
		return Period{}, fmt.Errorf("%w: there is no %s period", ErrInvalid, name)
	}
	return workspace.Pick("period", name, list, func(v Period) []string { return []string{v.ID, v.Name} })
}

// person also knows "me" and, as "", "nobody".
func (n *names) person(ctx context.Context, name string) (string, error) {
	return workspace.PickMember(ctx, n.members, name)
}

func (n *names) projectKey(id string) string {
	for _, p := range n.projects {
		if p.ID == id {
			return p.Key
		}
	}
	return ""
}

func (n *names) typeName(id string) string {
	for _, v := range n.types {
		if v.ID == id {
			return v.Name
		}
	}
	return id
}

func (n *names) statusName(id string) string {
	for _, v := range n.statuses {
		if v.ID == id {
			return v.Name
		}
	}
	return id
}

func (n *names) periodName(id string) string {
	for _, v := range n.periods {
		if v.ID == id {
			return v.Name
		}
	}
	return id
}

func (n *names) personName(id string) string { return workspace.MemberName(n.members, id) }

type (
	// toolTaskDTO is a task in a list.
	toolTaskDTO struct {
		Key       string   `json:"key"`
		Title     string   `json:"title"`
		Type      string   `json:"type"`
		Status    string   `json:"status"`
		Counts    string   `json:"counts_as"`
		Assignee  string   `json:"assignee,omitempty"`
		Parent    string   `json:"parent,omitempty"`
		Start     string   `json:"start,omitempty"`
		Due       string   `json:"due,omitempty"`
		Period    string   `json:"period,omitempty"`
		Estimate  float64  `json:"estimate,omitempty"`
		Size      string   `json:"size,omitempty"`
		Labels    []string `json:"labels,omitempty"`
		BlockedBy int      `json:"blocked_by,omitempty"`
		// Under is the work below the task: "3 of 8 done".
		Under    string `json:"sub_tasks,omitempty"`
		Archived bool   `json:"archived,omitempty"`
		Updated  string `json:"updated"`
		URL      string `json:"url"`
	}
	toolTasksDTO struct {
		Tasks []toolTaskDTO `json:"tasks"`
		// More is set when there are more than were asked for.
		More bool `json:"more,omitempty"`
	}
)

// tasks writes a list of tasks, with their parents' keys.
func (t *Tracker) tasks(ctx context.Context, n *names, list []Task) ([]toolTaskDTO, error) {
	parents := map[string]string{}
	for _, k := range list {
		if k.ParentID != "" {
			parents[k.ParentID] = ""
		}
	}
	for chunk := range slices.Chunk(slices.Collect(keysOf(parents)), maxFilterValues) {
		found, err := t.List(ctx, ListOptions{Filter: Filter{Field: FieldID, Values: chunk}, Archived: true, Limit: maxFilterValues})
		if err != nil {
			return nil, err
		}
		for _, p := range found {
			parents[p.ID] = p.Key
		}
	}
	page := t.ws.PageURL(ctx, "")
	out := make([]toolTaskDTO, len(list))
	for i, k := range list {
		out[i] = toolTaskDTO{
			Key: k.Key, Title: k.Title, Type: n.typeName(k.TypeID), Status: n.statusName(k.StatusID), Counts: string(k.Category), Assignee: n.personName(k.AssigneeID),
			Parent: parents[k.ParentID], Start: k.Start, Due: k.Due, Period: n.periodName(k.PeriodID), Estimate: k.Estimate, Size: k.Size, Labels: k.Labels,
			BlockedBy: k.Blockers, Archived: k.Archived, Updated: k.Updated.UTC().Format(time.RFC3339), URL: page + taskPath(k.Key),
		}
		if p := k.Progress; p.Total > 0 {
			out[i].Under = fmt.Sprintf("%d of %d done", p.Done, p.Total)
		}
	}
	return out, nil
}

func keysOf(m map[string]string) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

func (t *Tracker) oneTask(ctx context.Context, n *names, k Task) (toolTaskDTO, error) {
	out, err := t.tasks(ctx, n, []Task{k})
	if err != nil {
		return toolTaskDTO{}, err
	}
	return out[0], nil
}

type (
	toolProjectDTO struct {
		Key       string `json:"key"`
		Name      string `json:"name"`
		Private   bool   `json:"private,omitempty"`
		Estimates string `json:"estimates"`
		LogsTime  bool   `json:"logs_time,omitempty"`
		// Fields are the project's own.
		Fields []toolFieldDTO `json:"fields,omitempty"`
		URL    string         `json:"url"`
	}
	toolFieldDTO struct {
		Name    string   `json:"name"`
		Kind    string   `json:"kind"`
		Options []string `json:"options,omitempty"`
	}
	toolTypeDTO struct {
		Name    string `json:"name"`
		Level   int    `json:"level"`
		Roadmap bool   `json:"on_roadmap,omitempty"`
	}
	toolStatusDTO struct {
		Name   string `json:"name"`
		Counts string `json:"counts_as"`
	}
	toolPeriodDTO struct {
		Name  string `json:"name"`
		Start string `json:"start"`
		End   string `json:"end"`
	}
	toolBoardDTO struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Project string `json:"project"`
	}
	toolOverviewDTO struct {
		Projects []toolProjectDTO `json:"projects"`
		Types    []toolTypeDTO    `json:"types"`
		Statuses []toolStatusDTO  `json:"statuses"`
		Periods  []toolPeriodDTO  `json:"periods"`
		Boards   []toolBoardDTO   `json:"boards"`
		Labels   []string         `json:"labels"`
		Sizes    []string         `json:"sizes,omitempty"`
	}
)

func (t *Tracker) toolOverview(ctx context.Context, _ struct{}) (toolOverviewDTO, error) {
	out := toolOverviewDTO{Projects: []toolProjectDTO{}, Types: []toolTypeDTO{}, Statuses: []toolStatusDTO{}, Periods: []toolPeriodDTO{}, Boards: []toolBoardDTO{}, Labels: []string{}}
	n, err := t.names(ctx)
	if err != nil {
		return out, err
	}
	for _, p := range n.projects {
		if p.Archived {
			continue
		}
		fields, err := t.Fields(ctx, p.ID)
		if err != nil {
			return out, err
		}
		v := toolProjectDTO{Key: p.Key, Name: p.Name, Private: p.Private, Estimates: p.Estimates, LogsTime: p.Worklogs, URL: t.ws.PageURL(ctx, "tracker/tasks?project="+p.ID)}
		for _, f := range fields {
			v.Fields = append(v.Fields, toolFieldDTO{Name: f.Name, Kind: f.Kind, Options: f.Options})
		}
		out.Projects = append(out.Projects, v)
	}
	for _, v := range n.types {
		out.Types = append(out.Types, toolTypeDTO{Name: v.Name, Level: v.Level, Roadmap: v.Planning})
	}
	for _, v := range n.statuses {
		out.Statuses = append(out.Statuses, toolStatusDTO{Name: v.Name, Counts: string(v.Category)})
	}
	for _, v := range n.periods {
		out.Periods = append(out.Periods, toolPeriodDTO{Name: v.Name, Start: v.Start, End: v.End})
	}
	boards, err := t.Boards(ctx)
	if err != nil {
		return out, err
	}
	for _, b := range boards {
		out.Boards = append(out.Boards, toolBoardDTO{ID: b.ID, Name: b.Name, Project: n.projectKey(b.ProjectID)})
	}
	labels, err := t.Labels(ctx)
	if err != nil {
		return out, err
	}
	for _, l := range labels[:min(len(labels), 200)] {
		out.Labels = append(out.Labels, l.Label)
	}
	sizes, err := t.Sizes(ctx)
	for _, s := range sizes {
		out.Sizes = append(out.Sizes, s.ID)
	}
	return out, err
}

type toolFindTasksIn struct {
	Text      string   `json:"text,omitempty" jsonschema:"words that are all in the title or description"`
	Project   []string `json:"project,omitempty" jsonschema:"keys or names of projects"`
	Status    []string `json:"status,omitempty" jsonschema:"names of statuses"`
	Category  []string `json:"counts_as,omitempty" enum:"todo,in_progress,blocked,done" jsonschema:"what the status counts as. For everything that isn't finished: todo, in_progress and blocked"`
	Type      []string `json:"type,omitempty" jsonschema:"names of types"`
	Assignee  []string `json:"assignee,omitempty" jsonschema:"names or ids of members, me, or nobody"`
	Reporter  []string `json:"reporter,omitempty" jsonschema:"who added it: names or ids of members, or me"`
	Label     []string `json:"label,omitempty" jsonschema:"any of these labels"`
	Period    []string `json:"period,omitempty" jsonschema:"names of planning periods, current, next, previous, or none"`
	Under     string   `json:"under,omitempty" jsonschema:"only tasks below this one, at any depth: its key"`
	DueBefore string   `json:"due_before,omitempty" jsonschema:"due earlier than this day, and not done. For what is late: today"`
	Archived  bool     `json:"archived,omitempty" jsonschema:"also archived ones"`
	Limit     int      `json:"limit,omitempty" jsonschema:"how many, at most 200. 50 if left out"`
	Offset    int      `json:"offset,omitempty" jsonschema:"how many to skip, for the next page"`
}

const (
	maxToolTasks = 200
	maxList      = 2001 // what List returns at most
)

func (t *Tracker) toolFind(ctx context.Context, in toolFindTasksIn) (toolTasksDTO, error) {
	n, err := t.names(ctx)
	if err != nil {
		return toolTasksDTO{}, err
	}
	filter, err := t.toolFilter(ctx, n, in)
	if err != nil {
		return toolTasksDTO{}, err
	}
	if in.Limit <= 0 {
		in.Limit = 50
	}
	in.Limit, in.Offset = min(in.Limit, maxToolTasks), max(in.Offset, 0)
	o := ListOptions{Filter: filter, Archived: in.Archived, Limit: in.Limit + 1, Offset: in.Offset}
	if in.DueBefore != "" {
		if _, err := parseDate(in.DueBefore); err != nil {
			return toolTasksDTO{}, err
		}
		o.Limit, o.Offset = maxList, 0 // dates aren't in filters: look through them here
	}
	list, err := t.List(ctx, o)
	if err != nil {
		return toolTasksDTO{}, err
	}
	if in.DueBefore != "" {
		list = slices.DeleteFunc(list, func(k Task) bool { return k.Due == "" || k.Due >= in.DueBefore || k.Category == Done })
		slices.SortStableFunc(list, func(a, b Task) int { return strings.Compare(a.Due, b.Due) })
		list = list[min(in.Offset, len(list)):]
	}
	more := len(list) > in.Limit
	out, err := t.tasks(ctx, n, list[:min(len(list), in.Limit)])
	return toolTasksDTO{Tasks: out, More: more}, err
}

func (t *Tracker) toolFilter(ctx context.Context, n *names, in toolFindTasksIn) (Filter, error) {
	f := Filter{Op: "and"}
	leaf := func(field string, values []string, id func(string) (string, error)) error {
		if len(values) == 0 {
			return nil
		}
		ids := make([]string, len(values))
		for i, v := range values {
			var err error
			if ids[i], err = id(v); err != nil {
				return err
			}
		}
		f.Children = append(f.Children, Filter{Field: field, Values: ids})
		return nil
	}
	person := func(v string) (string, error) { return n.person(ctx, v) }
	same := func(v string) (string, error) { return v, nil }
	err := errors.Join(
		leaf(FieldProject, in.Project, func(v string) (string, error) { p, err := n.project(v); return p.ID, err }),
		leaf(FieldStatus, in.Status, func(v string) (string, error) { s, err := n.status(v); return s.ID, err }),
		leaf(FieldCategory, in.Category, same),
		leaf(FieldType, in.Type, func(v string) (string, error) { k, err := n.kind(v); return k.ID, err }),
		leaf(FieldAssignee, in.Assignee, person),
		leaf(FieldReporter, in.Reporter, person),
		leaf(FieldLabel, in.Label, func(v string) (string, error) { return strings.ToLower(strings.TrimSpace(v)), nil }),
		leaf(FieldPeriod, in.Period, func(v string) (string, error) {
			if v == "" || strings.EqualFold(v, "none") {
				return "", nil
			}
			p, err := n.period(v, t.now())
			return p.ID, err
		}),
	)
	if words := strings.Fields(in.Text); len(words) > 0 {
		f.Children = append(f.Children, Filter{Field: FieldText, Values: []string{strings.Join(words, " ")}})
	}
	if in.Under != "" {
		f.Children = append(f.Children, Filter{Field: FieldDescendantOf, Values: []string{in.Under}})
	}
	if len(f.Children) == 0 {
		return Filter{}, err
	}
	return f, err
}

type (
	toolGetTaskIn struct {
		Key     string `json:"key" jsonschema:"the task's key, such as BE-42"`
		History bool   `json:"history,omitempty" jsonschema:"also what was changed, when and by whom"`
	}
	toolWholeTaskDTO struct {
		toolTaskDTO
		Project     string              `json:"project"`
		Description string              `json:"description,omitempty"`
		Reporter    string              `json:"reporter,omitempty"`
		Created     string              `json:"created"`
		ParentTitle string              `json:"parent_title,omitempty"`
		Fields      map[string][]string `json:"fields,omitempty"`
		Children    []toolShortDTO      `json:"children,omitempty"`
		Links       []toolLinkDTO       `json:"links,omitempty"`
		Files       []string            `json:"files,omitempty"`
		Minutes     int                 `json:"minutes_logged,omitempty"`
		Comments    []toolCommentDTO    `json:"comments"`
		History     []toolChangeDTO     `json:"history,omitempty"`
	}
	toolShortDTO struct {
		Key      string `json:"key"`
		Title    string `json:"title"`
		Status   string `json:"status"`
		Assignee string `json:"assignee,omitempty"`
	}
	toolLinkDTO struct {
		Kind string `json:"kind"`
		toolShortDTO
	}
	toolCommentDTO struct {
		ID      string `json:"id"`
		ReplyTo string `json:"reply_to,omitempty"`
		By      string `json:"by"`
		At      string `json:"at"`
		Text    string `json:"text"`
	}
	toolChangeDTO struct {
		At    string `json:"at"`
		By    string `json:"by"`
		Field string `json:"field"`
		From  string `json:"from,omitempty"`
		To    string `json:"to,omitempty"`
	}
)

func (n *names) short(k Task) toolShortDTO {
	return toolShortDTO{Key: k.Key, Title: k.Title, Status: n.statusName(k.StatusID), Assignee: n.personName(k.AssigneeID)}
}

func (t *Tracker) toolGet(ctx context.Context, in toolGetTaskIn) (toolWholeTaskDTO, error) {
	n, err := t.names(ctx)
	if err != nil {
		return toolWholeTaskDTO{}, err
	}
	k, err := t.Task(ctx, in.Key)
	if err != nil {
		return toolWholeTaskDTO{}, err
	}
	brief, err := t.oneTask(ctx, n, k)
	if err != nil {
		return toolWholeTaskDTO{}, err
	}
	out := toolWholeTaskDTO{toolTaskDTO: brief, Project: n.projectKey(k.ProjectID), Description: k.Description, Reporter: n.personName(k.ReporterID), Created: k.Created.UTC().Format(time.RFC3339), Comments: []toolCommentDTO{}}
	if k.ParentID != "" {
		parent, err := t.Task(ctx, k.ParentID)
		if err != nil {
			return out, err
		}
		out.ParentTitle = parent.Title
	}
	children, err := t.List(ctx, ListOptions{Filter: Filter{Field: FieldParent, Values: []string{k.ID}}, Limit: maxToolTasks})
	if err != nil {
		return out, err
	}
	for _, c := range children {
		out.Children = append(out.Children, n.short(c))
	}
	return out, errors.Join(t.getFields(ctx, n, k, &out), t.getLinks(ctx, n, k, &out), t.getTalk(ctx, n, k, in.History, &out))
}

func (t *Tracker) getFields(ctx context.Context, n *names, k Task, out *toolWholeTaskDTO) error {
	fields, err := t.Fields(ctx, k.ProjectID)
	if err != nil {
		return err
	}
	for _, f := range fields {
		values := k.Fields[f.ID]
		if len(values) == 0 {
			continue
		}
		if f.Kind == KindPerson {
			values = slices.Clone(values)
			for i, id := range values {
				values[i] = n.personName(id)
			}
		}
		if out.Fields == nil {
			out.Fields = map[string][]string{}
		}
		out.Fields[f.Name] = values
	}
	if t.files != nil {
		list, err := t.Attachments(ctx, k.ID)
		if err != nil {
			return err
		}
		for _, a := range list {
			out.Files = append(out.Files, a.Name)
		}
	}
	out.Minutes, err = t.WorklogTotal(ctx, k.ID)
	return err
}

func (t *Tracker) getLinks(ctx context.Context, n *names, k Task, out *toolWholeTaskDTO) error {
	links, err := t.Links(ctx, k.ID)
	if err != nil || len(links.Links) == 0 {
		return err
	}
	ids := make([]string, len(links.Links))
	for i, l := range links.Links {
		ids[i] = l.TaskID
	}
	others, err := t.List(ctx, ListOptions{Filter: Filter{Field: FieldID, Values: ids[:min(len(ids), maxFilterValues)]}, Archived: true})
	for _, l := range links.Links {
		if i := slices.IndexFunc(others, func(o Task) bool { return o.ID == l.TaskID }); i >= 0 {
			out.Links = append(out.Links, toolLinkDTO{Kind: l.Kind, toolShortDTO: n.short(others[i])})
		}
	}
	return err
}

// getTalk adds the latest comments, and the latest history when asked for.
func (t *Tracker) getTalk(ctx context.Context, n *names, k Task, history bool, out *toolWholeTaskDTO) error {
	const latest = 50
	comments, err := t.Comments(ctx, k.ID)
	if err != nil {
		return err
	}
	for _, c := range comments[max(0, len(comments)-latest):] {
		if !c.Deleted {
			out.Comments = append(out.Comments, toolCommentDTO{ID: c.ID, ReplyTo: c.ParentID, By: n.personName(c.Author), At: c.Created.UTC().Format(time.RFC3339), Text: c.Body})
		}
	}
	if !history {
		return nil
	}
	changes, err := t.History(ctx, k.ID)
	for _, c := range changes[max(0, len(changes)-latest):] {
		v := toolChangeDTO{At: c.Time.UTC().Format(time.RFC3339), By: n.personName(c.Actor), Field: c.Field, From: n.valueName(c.Field, c.Old), To: n.valueName(c.Field, c.New)}
		out.History = append(out.History, v)
	}
	return err
}

// valueName writes a value in the history, where things are kept by id.
func (n *names) valueName(field, v string) string {
	switch {
	case v == "":
		return ""
	case field == "status":
		return n.statusName(v)
	case field == "assignee" || field == "reporter":
		return n.personName(v)
	case field == "type":
		return n.typeName(v)
	case field == "project":
		return n.projectKey(v)
	case field == "period":
		return n.periodName(v)
	case field == "link":
		kind, _, _ := strings.Cut(v, ":")
		return kind
	case len(v) > 300:
		return strings.ToValidUTF8(v[:300], "") + "…"
	}
	return v
}

type toolCreateTaskIn struct {
	Project     string              `json:"project,omitempty" jsonschema:"key or name of the project. May be left out with a parent"`
	Title       string              `json:"title"`
	Description string              `json:"description,omitempty" jsonschema:"markdown"`
	Type        string              `json:"type,omitempty" jsonschema:"name of the type. A plain task if left out"`
	Parent      string              `json:"parent,omitempty" jsonschema:"key of the task it belongs to"`
	Status      string              `json:"status,omitempty" jsonschema:"name of the status. The first one if left out"`
	Assignee    string              `json:"assignee,omitempty" jsonschema:"name or id of a member, or me"`
	Labels      []string            `json:"labels,omitempty"`
	Estimate    float64             `json:"estimate,omitempty" jsonschema:"points, in projects that use them"`
	Size        string              `json:"size,omitempty" jsonschema:"in projects that use sizes"`
	Period      string              `json:"period,omitempty" jsonschema:"name of a planning period, current or next"`
	Start       string              `json:"start,omitempty" jsonschema:"planned start, 2026-12-31"`
	Due         string              `json:"due,omitempty" jsonschema:"when it has to be done, 2026-12-31"`
	Fields      map[string][]string `json:"fields,omitempty" jsonschema:"the project's own fields, by name"`
}

func (t *Tracker) toolCreate(ctx context.Context, in toolCreateTaskIn) (toolTaskDTO, error) {
	n, err := t.names(ctx)
	if err != nil {
		return toolTaskDTO{}, err
	}
	nt := NewTask{Title: in.Title, Description: in.Description, Estimate: in.Estimate, Size: in.Size, Start: in.Start, Due: in.Due}
	if in.Project != "" {
		p, err := n.project(in.Project)
		if err != nil {
			return toolTaskDTO{}, err
		}
		nt.ProjectID = p.ID
	}
	var level int
	if in.Parent != "" {
		parent, err := t.Task(ctx, in.Parent)
		if err != nil {
			return toolTaskDTO{}, fmt.Errorf("%w: there is no task %q to put it under", ErrInvalid, in.Parent)
		}
		nt.ParentID = parent.ID
		if nt.ProjectID == "" {
			nt.ProjectID = parent.ProjectID
		}
		for _, v := range n.types {
			if v.ID == parent.TypeID {
				level = v.Level
			}
		}
	}
	if nt.ProjectID == "" {
		return toolTaskDTO{}, fmt.Errorf("%w: say which project, or a parent", ErrInvalid)
	}
	if in.Type != "" {
		v, err := n.kind(in.Type)
		if err != nil {
			return toolTaskDTO{}, err
		}
		nt.TypeID = v.ID
	} else {
		nt.TypeID = n.plainType(level)
	}
	if in.Status != "" {
		s, err := n.status(in.Status)
		if err != nil {
			return toolTaskDTO{}, err
		}
		nt.StatusID = s.ID
	}
	if nt.AssigneeID, err = n.person(ctx, in.Assignee); err != nil {
		return toolTaskDTO{}, err
	}
	if in.Period != "" {
		p, err := n.period(in.Period, t.now())
		if err != nil {
			return toolTaskDTO{}, err
		}
		nt.PeriodID = p.ID
	}
	if nt.Fields, err = t.fieldIDs(ctx, n, nt.ProjectID, in.Fields); err != nil {
		return toolTaskDTO{}, err
	}
	labels, err := checkLabels(in.Labels)
	if err != nil {
		return toolTaskDTO{}, err // before there is a task without them
	}
	k, err := t.CreateTask(ctx, nt)
	if err != nil {
		return toolTaskDTO{}, err
	}
	if len(labels) > 0 {
		if err := t.SetLabels(ctx, k.ID, labels); err != nil {
			return toolTaskDTO{}, err
		}
		k.Labels = labels
	}
	return t.oneTask(ctx, n, k)
}

// plainType is the first type that isn't for the roadmap and may be under a
// parent of a level.
func (n *names) plainType(parentLevel int) string {
	for _, v := range n.types {
		if !v.Planning && v.Level >= parentLevel {
			return v.ID
		}
	}
	return ""
}

// fieldIDs turns values by field name into values by field id.
func (t *Tracker) fieldIDs(ctx context.Context, n *names, project string, in map[string][]string) (map[string][]string, error) {
	if len(in) == 0 {
		return nil, nil
	}
	fields, err := t.Fields(ctx, project)
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for name, values := range in {
		f, err := workspace.Pick("field in this project", name, fields, func(f Field) []string { return []string{f.ID, f.Name} })
		if err != nil {
			return nil, err
		}
		if f.Kind == KindPerson {
			values = slices.Clone(values)
			for i, v := range values {
				if values[i], err = n.person(ctx, v); err != nil {
					return nil, err
				}
			}
		}
		out[f.ID] = values
	}
	return out, nil
}

type toolUpdateTaskIn struct {
	Key         string              `json:"key" jsonschema:"the task's key, such as BE-42"`
	Title       *string             `json:"title,omitempty"`
	Description *string             `json:"description,omitempty" jsonschema:"markdown. It replaces the whole description: read the task first"`
	Status      *string             `json:"status,omitempty" jsonschema:"name of the status"`
	Assignee    *string             `json:"assignee,omitempty" jsonschema:"name or id of a member, me, or nobody"`
	Type        *string             `json:"type,omitempty" jsonschema:"name of the type"`
	Parent      *string             `json:"parent,omitempty" jsonschema:"key of the task to put it under; empty for the top"`
	Project     *string             `json:"project,omitempty" jsonschema:"key or name of a project to move it to. It gets a new key"`
	Labels      *[]string           `json:"labels,omitempty" jsonschema:"all its labels, replacing those it has"`
	Estimate    *float64            `json:"estimate,omitempty"`
	Size        *string             `json:"size,omitempty"`
	Period      *string             `json:"period,omitempty" jsonschema:"name of a planning period, current, next, or none"`
	Start       *string             `json:"start,omitempty" jsonschema:"2026-12-31, or empty for none"`
	Due         *string             `json:"due,omitempty" jsonschema:"2026-12-31, or empty for none"`
	Fields      map[string][]string `json:"fields,omitempty" jsonschema:"the project's own fields by name; an empty list clears one"`
}

func (t *Tracker) toolUpdate(ctx context.Context, in toolUpdateTaskIn) (toolTaskDTO, error) {
	n, err := t.names(ctx)
	if err != nil {
		return toolTaskDTO{}, err
	}
	k, err := t.Task(ctx, in.Key)
	if err != nil {
		return toolTaskDTO{}, err
	}
	p, err := t.toolPatch(ctx, n, k, in)
	if err != nil {
		return toolTaskDTO{}, err
	}
	if in.Labels != nil {
		if _, err := checkLabels(*in.Labels); err != nil {
			return toolTaskDTO{}, err
		}
	}
	if _, err = t.Update(ctx, k.ID, p); err != nil {
		return toolTaskDTO{}, err
	}
	if in.Labels != nil {
		if err := t.SetLabels(ctx, k.ID, *in.Labels); err != nil {
			return toolTaskDTO{}, err
		}
	}
	if k, err = t.Task(ctx, k.ID); err != nil {
		return toolTaskDTO{}, err
	}
	return t.oneTask(ctx, n, k)
}

func (t *Tracker) toolPatch(ctx context.Context, n *names, k Task, in toolUpdateTaskIn) (Patch, error) {
	p := Patch{Title: in.Title, Description: in.Description, Estimate: in.Estimate, Size: in.Size, Start: in.Start, Due: in.Due}
	project := k.ProjectID
	// set turns a name that was given into an id.
	set := func(name *string, to **string, id func(string) (string, error)) error {
		if name == nil {
			return nil
		}
		v, err := id(*name)
		*to = &v
		return err
	}
	err := errors.Join(
		set(in.Status, &p.StatusID, func(v string) (string, error) { s, err := n.status(v); return s.ID, err }),
		set(in.Assignee, &p.AssigneeID, func(v string) (string, error) { return n.person(ctx, v) }),
		set(in.Type, &p.TypeID, func(v string) (string, error) { k, err := n.kind(v); return k.ID, err }),
		set(in.Project, &p.ProjectID, func(v string) (string, error) { p, err := n.project(v); project = p.ID; return p.ID, err }),
		set(in.Parent, &p.ParentID, func(v string) (string, error) {
			if v == "" || strings.EqualFold(v, "none") {
				return "", nil
			}
			parent, err := t.Task(ctx, v)
			if errors.Is(err, ErrNotFound) {
				err = fmt.Errorf("%w: there is no task %q to put it under", ErrInvalid, v)
			}
			return parent.ID, err
		}),
		set(in.Period, &p.PeriodID, func(v string) (string, error) {
			if v == "" || strings.EqualFold(v, "none") {
				return "", nil
			}
			p, err := n.period(v, t.now())
			return p.ID, err
		}),
	)
	if err != nil {
		return p, err
	}
	p.Fields, err = t.fieldIDs(ctx, n, project, in.Fields)
	return p, err
}

type (
	toolCommentIn struct {
		Key     string `json:"key" jsonschema:"the task's key"`
		Text    string `json:"text" jsonschema:"markdown"`
		ReplyTo string `json:"reply_to,omitempty" jsonschema:"id of the comment it answers"`
	}
	toolLinkIn struct {
		Key    string `json:"key" jsonschema:"the task the link is seen from"`
		Kind   string `json:"kind" enum:"blocks,blocked_by,relates,duplicates,duplicated_by"`
		Other  string `json:"other" jsonschema:"key of the other task"`
		Remove bool   `json:"remove,omitempty" jsonschema:"take the link away instead"`
	}
	toolArchiveIn struct {
		Key     string `json:"key"`
		Restore bool   `json:"restore,omitempty" jsonschema:"bring it back instead"`
	}
	toolDoneDTO struct {
		Done string `json:"done"`
		URL  string `json:"url,omitempty"`
	}
)

func (t *Tracker) toolComment(ctx context.Context, in toolCommentIn) (toolDoneDTO, error) {
	c, err := t.AddComment(ctx, in.Key, NewComment{ParentID: in.ReplyTo, Body: in.Text})
	if err != nil {
		return toolDoneDTO{}, err
	}
	return toolDoneDTO{Done: "commented, id " + c.ID, URL: t.ws.PageURL(ctx, taskPath(strings.ToUpper(in.Key)))}, nil
}

func (t *Tracker) toolLink(ctx context.Context, in toolLinkIn) (toolDoneDTO, error) {
	if in.Remove {
		return toolDoneDTO{Done: "link removed"}, t.Unlink(ctx, in.Key, in.Kind, in.Other)
	}
	return toolDoneDTO{Done: "linked"}, t.Link(ctx, in.Key, in.Kind, in.Other)
}

func (t *Tracker) toolArchive(ctx context.Context, in toolArchiveIn) (toolDoneDTO, error) {
	done := "archived"
	if in.Restore {
		done = "restored"
	}
	return toolDoneDTO{Done: done}, t.Archive(ctx, in.Key, !in.Restore)
}

type (
	toolBoardIn struct {
		Board   string `json:"board,omitempty" jsonschema:"name or id of the board. The project's first one if left out"`
		Project string `json:"project,omitempty" jsonschema:"key or name of its project"`
	}
	toolColumnDTO struct {
		Name     string        `json:"name"`
		Statuses []string      `json:"statuses"`
		Tasks    []toolTaskDTO `json:"tasks"`
		// Count is how many there are when only the first are shown.
		Count int `json:"count"`
	}
	toolBoardTasksDTO struct {
		Name    string          `json:"name"`
		Project string          `json:"project"`
		Columns []toolColumnDTO `json:"columns"`
		URL     string          `json:"url"`
	}
	toolCreateBoardIn struct {
		Project string `json:"project" jsonschema:"key or name of the project"`
		Name    string `json:"name"`
		Columns []struct {
			Name     string   `json:"name"`
			Statuses []string `json:"statuses" jsonschema:"names of statuses"`
		} `json:"columns" jsonschema:"from left to right"`
		GroupBy string   `json:"group_by,omitempty" enum:"assignee,parent,type" jsonschema:"a row for each"`
		Type    []string `json:"type,omitempty" jsonschema:"only tasks of these types"`
		Label   []string `json:"label,omitempty" jsonschema:"only tasks with any of these labels"`
	}
)

func (t *Tracker) toolBoard(ctx context.Context, in toolBoardIn) (toolBoardTasksDTO, error) {
	n, err := t.names(ctx)
	if err != nil {
		return toolBoardTasksDTO{}, err
	}
	boards, err := t.Boards(ctx)
	if err != nil {
		return toolBoardTasksDTO{}, err
	}
	if in.Project != "" {
		p, err := n.project(in.Project)
		if err != nil {
			return toolBoardTasksDTO{}, err
		}
		boards = slices.DeleteFunc(boards, func(b Board) bool { return b.ProjectID != p.ID })
	}
	if len(boards) == 0 {
		return toolBoardTasksDTO{}, fmt.Errorf("%w: there is no board", ErrNotFound)
	}
	b := boards[0]
	if in.Board != "" {
		if b, err = workspace.Pick("board", in.Board, boards, func(b Board) []string { return []string{b.ID, b.Name} }); err != nil {
			return toolBoardTasksDTO{}, err
		}
	}
	view, err := t.BoardView(ctx, b.ID)
	if err != nil {
		return toolBoardTasksDTO{}, err
	}
	out := toolBoardTasksDTO{Name: b.Name, Project: n.projectKey(b.ProjectID), Columns: []toolColumnDTO{}, URL: t.ws.PageURL(ctx, "tracker/boards/"+b.ID)}
	const perColumn = 50
	for _, c := range view.Columns {
		if c.Fallback && len(c.Cards) == 0 {
			continue
		}
		tasks, err := t.tasks(ctx, n, c.Cards[:min(len(c.Cards), perColumn)])
		if err != nil {
			return out, err
		}
		v := toolColumnDTO{Name: c.Name, Statuses: []string{}, Tasks: tasks, Count: len(c.Cards)}
		for _, s := range c.Statuses {
			v.Statuses = append(v.Statuses, n.statusName(s))
		}
		out.Columns = append(out.Columns, v)
	}
	return out, nil
}

func (t *Tracker) toolCreateBoard(ctx context.Context, in toolCreateBoardIn) (toolBoardDTO, error) {
	n, err := t.names(ctx)
	if err != nil {
		return toolBoardDTO{}, err
	}
	p, err := n.project(in.Project)
	if err != nil {
		return toolBoardDTO{}, err
	}
	filter, err := t.toolFilter(ctx, n, toolFindTasksIn{Project: []string{p.ID}, Type: in.Type, Label: in.Label})
	if err != nil {
		return toolBoardDTO{}, err
	}
	nb := NewBoard{ProjectID: p.ID, Name: in.Name, GroupBy: in.GroupBy, Filter: filter}
	for _, c := range in.Columns {
		column := Column{Name: c.Name}
		for _, name := range c.Statuses {
			s, err := n.status(name)
			if err != nil {
				return toolBoardDTO{}, err
			}
			column.Statuses = append(column.Statuses, s.ID)
		}
		nb.Columns = append(nb.Columns, column)
	}
	b, err := t.CreateBoard(ctx, nb)
	return toolBoardDTO{ID: b.ID, Name: b.Name, Project: p.Key}, err
}

type toolCreateProjectIn struct {
	Key     string `json:"key" jsonschema:"2 to 10 letters and digits that start with a letter, such as BE"`
	Name    string `json:"name"`
	Private bool   `json:"private,omitempty" jsonschema:"only for those who are added to it"`
}

func (t *Tracker) toolCreateProject(ctx context.Context, in toolCreateProjectIn) (toolProjectDTO, error) {
	p, err := t.CreateProject(ctx, NewProject{Key: strings.ToUpper(strings.TrimSpace(in.Key)), Name: in.Name, Private: in.Private})
	if err != nil {
		return toolProjectDTO{}, err
	}
	return toolProjectDTO{Key: p.Key, Name: p.Name, Private: p.Private, Estimates: p.Estimates, URL: t.ws.PageURL(ctx, "tracker/tasks?project="+p.ID)}, nil
}

type toolRoadmapIn struct {
	Project []string `json:"project,omitempty" jsonschema:"keys or names of projects"`
	Done    bool     `json:"done,omitempty" jsonschema:"also what is done"`
}

func (t *Tracker) toolRoadmap(ctx context.Context, in toolRoadmapIn) (toolTasksDTO, error) {
	n, err := t.names(ctx)
	if err != nil {
		return toolTasksDTO{}, err
	}
	find := toolFindTasksIn{Project: in.Project}
	for _, v := range n.types {
		if v.Planning {
			find.Type = append(find.Type, v.ID)
		}
	}
	if !in.Done {
		find.Category = []string{string(ToDo), string(InProgress), string(Blocked)}
	}
	filter, err := t.toolFilter(ctx, n, find)
	if err != nil {
		return toolTasksDTO{}, err
	}
	list, err := t.List(ctx, ListOptions{Filter: filter, Limit: maxToolTasks + 1})
	if err != nil {
		return toolTasksDTO{}, err
	}
	// Without a date last.
	start := func(k Task) string {
		for _, p := range n.periods {
			if k.Start == "" && p.ID == k.PeriodID {
				return p.Start
			}
		}
		if day := k.Start; day != "" {
			return day
		}
		return "~"
	}
	slices.SortStableFunc(list, func(a, b Task) int { return strings.Compare(start(a), start(b)) })
	out, err := t.tasks(ctx, n, list[:min(len(list), maxToolTasks)])
	return toolTasksDTO{Tasks: out, More: len(list) > maxToolTasks}, err
}

type (
	toolPlanIn struct {
		Period string `json:"period,omitempty" jsonschema:"name of the period, next or previous. The current one if left out"`
	}
	toolLoadDTO struct {
		Project  string  `json:"project"`
		Tasks    int     `json:"tasks"`
		Planned  float64 `json:"planned_points"`
		Done     float64 `json:"done_points"`
		Capacity float64 `json:"possible_points,omitempty" jsonschema:"from how much was done in earlier periods"`
	}
	toolPlanDTO struct {
		Period   toolPeriodDTO  `json:"period"`
		Projects []toolLoadDTO  `json:"projects"`
		Counts   map[string]int `json:"tasks_by_category"`
		Late     []toolShortDTO `json:"due_after_the_period"`
	}
)

func (t *Tracker) toolPlan(ctx context.Context, in toolPlanIn) (toolPlanDTO, error) {
	n, err := t.names(ctx)
	if err != nil {
		return toolPlanDTO{}, err
	}
	if in.Period == "" {
		in.Period = "current"
	}
	p, err := n.period(in.Period, t.now())
	if err != nil {
		return toolPlanDTO{}, err
	}
	plan, err := t.Plan(ctx, p.ID)
	if err != nil {
		return toolPlanDTO{}, err
	}
	out := toolPlanDTO{Period: toolPeriodDTO{Name: p.Name, Start: p.Start, End: p.End}, Projects: []toolLoadDTO{}, Counts: map[string]int{}, Late: []toolShortDTO{}}
	for _, l := range plan.Projects {
		out.Projects = append(out.Projects, toolLoadDTO{Project: n.projectKey(l.ProjectID), Tasks: l.Tasks, Planned: l.Committed, Done: l.Done, Capacity: l.Capacity})
	}
	for _, k := range plan.Tasks {
		out.Counts[string(k.Category)]++
		if plan.Late[k.ID] {
			out.Late = append(out.Late, n.short(k))
		}
	}
	return out, nil
}

func (t *Tracker) toolCreatePeriod(ctx context.Context, in struct {
	Name  string `json:"name"`
	Start string `json:"start" jsonschema:"first day, 2026-12-31"`
	End   string `json:"end" jsonschema:"last day"`
},
) (toolPeriodDTO, error) {
	p, err := t.CreatePeriod(ctx, NewPeriod{Name: in.Name, Start: in.Start, End: in.End})
	return toolPeriodDTO{Name: p.Name, Start: p.Start, End: p.End}, err
}

type (
	toolReportIn struct {
		Project []string `json:"project,omitempty" jsonschema:"keys or names of projects"`
		From    string   `json:"from,omitempty" jsonschema:"first day. 30 days ago if left out"`
		To      string   `json:"to,omitempty" jsonschema:"last day. Today if left out"`
	}
	toolFinishedDTO struct {
		Key      string  `json:"key"`
		Title    string  `json:"title"`
		Done     string  `json:"done"`
		Days     float64 `json:"days_in_work"`
		Estimate float64 `json:"estimate,omitempty"`
	}
	toolAgingDTO struct {
		Key      string  `json:"key"`
		Title    string  `json:"title"`
		Assignee string  `json:"assignee,omitempty"`
		Counts   string  `json:"counts_as"`
		Days     float64 `json:"days"`
	}
	toolResultDTO struct {
		Period      string `json:"period"`
		Planned     int    `json:"planned"`
		PlannedDone int    `json:"planned_done"`
		Added       int    `json:"added_later"`
		AddedDone   int    `json:"added_done"`
		Dropped     int    `json:"dropped"`
	}
	toolReportDTO struct {
		From       string            `json:"from"`
		To         string            `json:"to"`
		Finished   int               `json:"finished"`
		Points     float64           `json:"finished_points"`
		MedianDays float64           `json:"median_days_in_work"`
		MedianLead float64           `json:"median_days_from_added"`
		Tasks      []toolFinishedDTO `json:"finished_tasks" jsonschema:"the latest"`
		InWork     []toolAgingDTO    `json:"in_work" jsonschema:"the oldest first"`
		Periods    []toolResultDTO   `json:"periods"`
	}
)

func (t *Tracker) toolReport(ctx context.Context, in toolReportIn) (toolReportDTO, error) {
	n, err := t.names(ctx)
	if err != nil {
		return toolReportDTO{}, err
	}
	filter, err := t.toolFilter(ctx, n, toolFindTasksIn{Project: in.Project})
	if err != nil {
		return toolReportDTO{}, err
	}
	now := t.now().UTC()
	if in.To == "" {
		in.To = now.Format(dateLayout)
	}
	if in.From == "" {
		in.From = now.AddDate(0, 0, -30).Format(dateLayout)
	}
	out := toolReportDTO{From: in.From, To: in.To, Tasks: []toolFinishedDTO{}, InWork: []toolAgingDTO{}, Periods: []toolResultDTO{}}
	done, err := t.Completions(ctx, filter, in.From, in.To)
	if err != nil {
		return out, err
	}
	var cycle, lead []float64
	const shown = 30
	for i, c := range done {
		out.Points += c.Estimate
		cycle, lead = append(cycle, c.CycleDays), append(lead, c.LeadDays)
		if i >= len(done)-shown {
			out.Tasks = append(out.Tasks, toolFinishedDTO{Key: c.Key, Title: c.Title, Done: c.Done.UTC().Format(dateLayout), Days: tenths(c.CycleDays), Estimate: c.Estimate})
		}
	}
	out.Finished, out.MedianDays, out.MedianLead = len(done), median(cycle), median(lead)
	aging, err := t.AgingWork(ctx, filter)
	if err != nil {
		return out, err
	}
	slices.SortStableFunc(aging, func(a, b Aging) int { return a.Since.Compare(b.Since) })
	for _, a := range aging[:min(len(aging), shown)] {
		out.InWork = append(out.InWork, toolAgingDTO{Key: a.Key, Title: a.Title, Assignee: n.personName(a.AssigneeID), Counts: string(a.Category), Days: tenths(a.Days)})
	}
	results, err := t.PlannedDelivered(ctx, filter)
	for _, r := range results {
		out.Periods = append(out.Periods, toolResultDTO{Period: r.Name, Planned: r.Planned, PlannedDone: r.PlannedDone, Added: r.Added, AddedDone: r.AddedDone, Dropped: r.Dropped})
	}
	return out, err
}

func tenths(v float64) float64 { return float64(int64(v*10+0.5)) / 10 }

func median(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	slices.Sort(v)
	n := len(v) / 2
	if len(v)%2 == 1 {
		return tenths(v[n])
	}
	return tenths((v[n-1] + v[n]) / 2)
}

type (
	toolTimeIn struct {
		From string `json:"from" jsonschema:"first day, 2026-12-31"`
		To   string `json:"to" jsonschema:"last day"`
	}
	toolTimeDTO struct {
		Day     string `json:"day"`
		Task    string `json:"task,omitempty"`
		Title   string `json:"title,omitempty"`
		Project string `json:"project"`
		Minutes int    `json:"minutes"`
	}
	toolLogTimeIn struct {
		Day     string `json:"day" jsonschema:"2026-12-31"`
		Minutes int    `json:"minutes"`
		Task    string `json:"task,omitempty" jsonschema:"key of an initiative or epic"`
		Project string `json:"project,omitempty" jsonschema:"key or name of a project, for time on no epic"`
	}
)

func (t *Tracker) toolMyTime(ctx context.Context, in toolTimeIn) ([]toolTimeDTO, error) {
	n, err := t.names(ctx)
	if err != nil {
		return nil, err
	}
	list, err := t.MyWorklogs(ctx, in.From, in.To)
	if err != nil {
		return nil, err
	}
	out := []toolTimeDTO{}
	epics := map[string]Task{}
	for _, e := range list {
		v := toolTimeDTO{Day: e.Day, Project: n.projectKey(e.ProjectID), Minutes: e.Minutes}
		if e.TaskID != "" {
			k, ok := epics[e.TaskID]
			if !ok {
				if k, err = t.Task(ctx, e.TaskID); err != nil && !errors.Is(err, ErrNotFound) {
					return nil, err
				}
				epics[e.TaskID] = k
			}
			v.Task, v.Title = k.Key, k.Title
		}
		out = append(out, v)
	}
	return out, nil
}

func (t *Tracker) toolLogTime(ctx context.Context, in toolLogTimeIn) (toolDoneDTO, error) {
	e := WorklogEntry{Day: in.Day, Minutes: in.Minutes, TaskID: in.Task}
	if in.Task == "" && in.Project != "" {
		n, err := t.names(ctx)
		if err != nil {
			return toolDoneDTO{}, err
		}
		p, err := n.project(in.Project)
		if err != nil {
			return toolDoneDTO{}, err
		}
		e.ProjectID = p.ID
	}
	return toolDoneDTO{Done: "logged"}, t.LogTime(ctx, e)
}
