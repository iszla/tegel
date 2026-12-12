package tracker_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/iszla/tegel/kits/tracker/internal/tracker"
	"github.com/iszla/tegel/kits/tracker/internal/workspace"
	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/mcp"
	"github.com/iszla/tegel/modules/mcp/mcptest"
	"github.com/iszla/tegel/tegeltest"

	"github.com/iszla/tegel/core"
)

type toolEnv struct {
	*env
	mcp *mcp.Server
}

func startTools(t *testing.T) toolEnv {
	t.Helper()
	dir := t.TempDir()
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_PATH="+filepath.Join(dir, "t.db"), "TEGEL_STORAGE_ROOT="+filepath.Join(dir, "data"), "TEGEL_TENANT_MODE=path", "TEGEL_TENANT_TENANTS=acme,other"))
	e := toolEnv{}
	e.env = startWith(t, app, sqlite.New(app), func(app *core.App, parts *workspace.Deps, deps *tracker.Deps) {
		auth.New(app, deps.Tokens)
		e.mcp = mcp.New(app, deps.Tokens)
		parts.MCP = e.mcp
	})
	return e
}

func (e toolEnv) assistant(user string, writes bool) *mcptest.Assistant {
	e.t.Helper()
	t := e.t.(*testing.T)
	key, _, err := e.mcp.Issue(e.as(user), mcp.NewKey{Name: "Claude", Writes: writes})
	e.must(err)
	a, err := mcptest.Connect(t, e.srv, "/acme", key)
	e.must(err)
	return a
}

type args = map[string]any

type gotTask struct {
	Key, Title, Type, Status, Assignee, Parent, Start, Due, Period, Description, Reporter, URL, Project string

	Counts   string `json:"counts_as"`
	Under    string `json:"sub_tasks"`
	Blocked  int    `json:"blocked_by"`
	Labels   []string
	Archived bool
	Fields   map[string][]string
	Children []struct{ Key, Title string }
	Links    []struct{ Kind, Key string }
	Comments []struct{ ID, By, Text string }
	History  []struct{ By, Field, From, To string }
}

type gotTasks struct {
	Tasks []gotTask
	More  bool
}

func one(a *mcptest.Assistant, tool string, in args) gotTask {
	var out gotTask // a new one, as what is left out of the answer keeps its value
	a.Call(tool, in, &out)
	return out
}

func (g gotTasks) keys() string {
	var out []string
	for _, k := range g.Tasks {
		out = append(out, k.Key)
	}
	return strings.Join(out, " ")
}

// An assistant plans a project, works on it and reads how it goes, by
// names only.
func TestAssistantWorksInTheTracker(t *testing.T) {
	e := startTools(t)
	a := e.assistant("olle", true)

	var project struct{ Key, URL string }
	a.Call("tracker_create_project", args{"key": "be", "name": "Backend"}, &project)
	if project.Key != "BE" || !strings.Contains(project.URL, "/acme/app/tracker/tasks?project=prj_") {
		t.Fatalf("%+v", project)
	}
	year := time.Now().UTC().Format("2006")
	a.Call("tracker_create_period", args{"name": "The year", "start": year + "-01-01", "end": year + "-12-31"}, nil)

	p, err := e.tr.Project(e.as("olle"), "BE")
	e.must(err)
	_, err = e.tr.CreateField(e.as("olle"), tracker.Field{ProjectID: p.ID, Name: "Customer", Kind: tracker.KindText})
	e.must(err)
	_, err = e.tr.CreateField(e.as("olle"), tracker.Field{ProjectID: p.ID, Name: "Tester", Kind: tracker.KindPerson})
	e.must(err)

	var has struct {
		Projects []struct {
			Key    string
			Fields []struct{ Name, Kind string }
		}
		Types, Statuses, Periods, Boards []struct{ Name string }
	}
	a.Call("tracker_overview", nil, &has)
	if len(has.Projects) != 1 || len(has.Projects[0].Fields) != 2 || len(has.Types) < 4 || len(has.Statuses) < 4 || len(has.Periods) != 1 || len(has.Boards) != 1 {
		t.Fatalf("%+v", has)
	}

	epic := one(a, "tracker_create_task", args{"project": "backend", "type": "epic", "title": "Search", "period": "current", "start": year + "-02-01"})
	task := one(a, "tracker_create_task", args{"parent": epic.Key, "title": "Index the titles", "description": "In **batches**.", "assignee": "Anna", "labels": []string{"DB", "fast"}, "estimate": 3, "due": "2020-01-02", "fields": args{"customer": []string{"Acme"}, "Tester": []string{"me"}}})
	other := one(a, "tracker_create_task", args{"project": "BE", "title": "Upgrade the database", "assignee": "me"})
	if epic.Key != "BE-1" || epic.Type != "Epic" || epic.Period != "The year" || task.Parent != "BE-1" || task.Type != "Task" || task.Status != "To do" || task.Counts != "todo" || task.Assignee != "Anna" || !slices.Equal(task.Labels, []string{"db", "fast"}) || !strings.HasSuffix(task.URL, "/acme/app/tracker/tasks/BE-2") || other.Assignee != "Olle" {
		t.Fatalf("%+v\n%+v\n%+v", epic, task, other)
	}

	task = one(a, "tracker_update_task", args{"key": "be-2", "status": "in progress", "title": "Index titles", "labels": []string{}})
	if task.Status != "In progress" || task.Title != "Index titles" || task.Assignee != "Anna" || len(task.Labels) != 0 || task.Due != "2020-01-02" {
		t.Fatalf("%+v", task)
	}
	task = one(a, "tracker_update_task", args{"key": "BE-2", "assignee": "nobody", "parent": ""})
	if task.Assignee != "" || task.Parent != "" {
		t.Fatalf("%+v", task)
	}
	a.Call("tracker_update_task", args{"key": "BE-2", "assignee": "bert", "parent": "BE-1"}, nil)
	a.Call("tracker_link_tasks", args{"key": "BE-2", "kind": "blocked_by", "other": "BE-3"}, nil)
	a.Call("tracker_comment", args{"key": "BE-2", "text": "Waits for BE-3, @[Anna](user:anna)."}, nil)

	task = one(a, "tracker_get_task", args{"key": "BE-2", "history": true})
	if task.Description != "In **batches**." || task.Project != "BE" || task.Reporter != "Olle" || task.Blocked != 1 || len(task.Links) != 1 || task.Links[0].Key != "BE-3" || task.Links[0].Kind != "blocked_by" ||
		len(task.Comments) != 1 || task.Comments[0].By != "Olle" || task.Fields["Customer"][0] != "Acme" || task.Fields["Tester"][0] != "Olle" {
		t.Fatalf("%+v", task)
	}
	if !slices.ContainsFunc(task.History, func(h struct{ By, Field, From, To string }) bool {
		return h.By == "Olle" && h.Field == "status" && h.From == "To do" && h.To == "In progress"
	}) {
		t.Fatalf("%+v", task.History)
	}
	a.Call("tracker_comment", args{"key": "BE-2", "text": "Done now.", "reply_to": task.Comments[0].ID}, nil)
	epic = one(a, "tracker_get_task", args{"key": "BE-1"})
	if len(epic.Children) != 1 || epic.Children[0].Key != "BE-2" || epic.Under != "0 of 1 done" {
		t.Fatalf("%+v", epic)
	}
	// The history says that an assistant did it.
	changes, err := e.tr.History(e.as("olle"), "BE-2")
	e.must(err)
	if c := changes[len(changes)-1]; c.Actor != "olle" || c.Automation != "mcp:assistant" {
		t.Fatalf("%+v", c)
	}

	for name, c := range map[string]struct {
		in   args
		want string
	}{
		"all":         {args{}, "BE-1 BE-2 BE-3"},
		"text":        {args{"text": "titles index"}, "BE-2"},
		"category":    {args{"counts_as": []string{"in_progress"}}, "BE-2"},
		"status":      {args{"status": []string{"To do"}, "type": []string{"task"}}, "BE-3"},
		"mine":        {args{"assignee": []string{"me"}}, "BE-3"},
		"somebody's":  {args{"assignee": []string{"Bert", "nobody"}}, "BE-1 BE-2"},
		"under":       {args{"under": "BE-1"}, "BE-2"},
		"period":      {args{"period": []string{"current"}}, "BE-1"},
		"none":        {args{"period": []string{"none"}, "project": []string{"BE"}}, "BE-2 BE-3"},
		"late":        {args{"due_before": "2026-01-01"}, "BE-2"},
		"not yet due": {args{"due_before": "2020-01-02"}, ""},
	} {
		var got gotTasks
		a.Call("tracker_find_tasks", c.in, &got)
		keys := strings.Fields(got.keys())
		slices.Sort(keys)
		if strings.Join(keys, " ") != c.want {
			t.Errorf("%s: %v, not %s", name, keys, c.want)
		}
	}
	var page gotTasks
	a.Call("tracker_find_tasks", args{"limit": 2}, &page)
	if len(page.Tasks) != 2 || !page.More {
		t.Fatalf("%+v", page)
	}
	page = gotTasks{}
	a.Call("tracker_find_tasks", args{"limit": 2, "offset": 2}, &page)
	if len(page.Tasks) != 1 || page.More {
		t.Fatalf("%+v", page)
	}

	var board struct {
		Name    string
		Columns []struct {
			Name  string
			Count int
			Tasks []gotTask
		}
	}
	a.Call("tracker_board", nil, &board)
	if len(board.Columns) != 4 || board.Columns[1].Count != 1 || board.Columns[1].Tasks[0].Key != "BE-2" {
		t.Fatalf("%+v", board)
	}
	a.Call("tracker_create_board", args{"project": "BE", "name": "Simple", "type": []string{"Task"}, "columns": []args{{"name": "Open", "statuses": []string{"To do", "In progress", "Blocked"}}, {"name": "Done", "statuses": []string{"done"}}}}, nil)
	a.Call("tracker_board", args{"board": "simple", "project": "Backend"}, &board)
	if board.Name != "Simple" || board.Columns[0].Count != 2 {
		t.Fatalf("%+v", board)
	}

	var road gotTasks
	a.Call("tracker_roadmap", nil, &road)
	if road.keys() != "BE-1" {
		t.Fatalf("%+v", road)
	}
	var plan struct {
		Period struct{ Name string }
		Counts map[string]int `json:"tasks_by_category"`
	}
	a.Call("tracker_plan", nil, &plan)
	if plan.Period.Name != "The year" || plan.Counts["todo"] != 1 {
		t.Fatalf("%+v", plan)
	}

	a.Call("tracker_update_task", args{"key": "BE-2", "status": "Done"}, nil)
	var report struct {
		Finished int
		Points   float64                `json:"finished_points"`
		Tasks    []struct{ Key string } `json:"finished_tasks"`
		InWork   []struct{ Key string } `json:"in_work"`
	}
	a.Call("tracker_report", args{"project": []string{"BE"}}, &report)
	if report.Finished != 1 || report.Points != 3 || report.Tasks[0].Key != "BE-2" || len(report.InWork) != 0 {
		t.Fatalf("%+v", report)
	}

	e.must(e.tr.SetProjectWorklogs(e.as("olle"), "BE", true))
	a.Call("tracker_log_time", args{"day": "2026-03-02", "minutes": 90, "task": "BE-1"}, nil)
	a.Call("tracker_log_time", args{"day": "2026-03-03", "minutes": 30, "project": "BE"}, nil)
	var times []struct {
		Day, Task, Project string
		Minutes            int
	}
	a.Call("tracker_my_time", args{"from": "2026-03-01", "to": "2026-03-31"}, &times)
	if len(times) != 2 || times[0].Task != "BE-1" || times[0].Minutes != 90 || times[1].Task != "" || times[1].Project != "BE" {
		t.Fatalf("%+v", times)
	}

	a.Call("tracker_archive_task", args{"key": "BE-3"}, nil)
	if _, err := a.Try("tracker_link_tasks", args{"key": "BE-2", "kind": "blocked_by", "other": "BE-3", "remove": true}); err != nil {
		t.Fatal(err)
	}
	a.Call("tracker_archive_task", args{"key": "BE-3", "restore": true}, &struct{}{})
}

func TestAssistantIsToldWhatIsWrong(t *testing.T) {
	e := startTools(t)
	a := e.assistant("olle", true)
	a.Call("tracker_create_project", args{"key": "BE", "name": "Backend"}, nil)
	a.Call("tracker_create_task", args{"project": "BE", "title": "One"}, nil)
	for name, c := range map[string]struct {
		tool string
		in   args
		want string
	}{
		"status":     {"tracker_update_task", args{"key": "BE-1", "status": "finished"}, "In progress"},
		"project":    {"tracker_create_task", args{"title": "x", "project": "FE"}, "BE"},
		"no project": {"tracker_create_task", args{"title": "x"}, "which project"},
		"person":     {"tracker_create_task", args{"title": "x", "project": "BE", "assignee": "Zorro"}, "Anna"},
		"parent":     {"tracker_create_task", args{"title": "x", "parent": "BE-99"}, "BE-99"},
		"field":      {"tracker_create_task", args{"title": "x", "project": "BE", "fields": args{"Colour": []string{"red"}}}, "Colour"},
		"label":      {"tracker_create_task", args{"title": "x", "project": "BE", "labels": []string{"two words"}}, "two words"},
		"date":       {"tracker_update_task", args{"key": "BE-1", "due": "tomorrow"}, ""},
		"no task":    {"tracker_get_task", args{"key": "BE-42"}, "not found"},
		"period":     {"tracker_plan", args{}, "no current period"},
		"board":      {"tracker_board", args{"board": "Nope"}, "Nope"},
		"nobody":     {"tracker_update_task", args{"key": "BE-1", "assignee": ""}, "-"},
	} {
		got, err := a.Try(c.tool, c.in)
		if c.want == "-" {
			if err != nil {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "internal") {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
	// Nothing was made by the calls that failed.
	var got gotTasks
	a.Call("tracker_find_tasks", nil, &got)
	if len(got.Tasks) != 1 {
		t.Fatalf("%+v", got)
	}
}

// Assistants see and change what their person may, and no more.
func TestAssistantHasItsPersonsRights(t *testing.T) {
	e := startTools(t)
	olle, anna := e.assistant("olle", true), e.assistant("anna", true)
	olle.Call("tracker_create_project", args{"key": "SEC", "name": "Secret", "private": true}, nil)
	olle.Call("tracker_create_task", args{"project": "SEC", "title": "Hidden"}, nil)
	olle.Call("tracker_create_project", args{"key": "PUB", "name": "Public"}, nil)
	olle.Call("tracker_create_task", args{"project": "PUB", "title": "Seen"}, nil)

	var got gotTasks
	anna.Call("tracker_find_tasks", nil, &got)
	if got.keys() != "PUB-1" {
		t.Fatalf("%+v", got)
	}
	for _, c := range []struct {
		tool string
		in   args
	}{
		{"tracker_get_task", args{"key": "SEC-1"}},
		{"tracker_update_task", args{"key": "SEC-1", "title": "Mine"}},
		{"tracker_create_period", args{"name": "x", "start": "2026-01-01", "end": "2026-01-31"}},
		{"tracker_create_board", args{"project": "PUB", "name": "x", "columns": []args{{"name": "x", "statuses": []string{"Done"}}}}},
	} {
		if text, err := anna.Try(c.tool, c.in); err == nil {
			t.Errorf("%s: %s", c.tool, text)
		}
	}
	if _, err := anna.Try("tracker_create_task", args{"project": "SEC", "title": "x"}); err == nil || strings.Contains(err.Error(), "SEC-") || strings.Contains(err.Error(), "Secret") {
		t.Errorf("%v", err)
	}
	for _, name := range e.assistant("olle", false).Tools() {
		if strings.Contains(name, "create") || strings.Contains(name, "update") || strings.Contains(name, "comment") || strings.Contains(name, "log_time") {
			t.Errorf("a key that only reads has %s", name)
		}
	}
}
