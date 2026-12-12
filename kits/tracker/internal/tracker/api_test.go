package tracker_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iszla/tegel/kits/tracker/internal/tracker"
	"github.com/iszla/tegel/kits/tracker/internal/workspace"
	"github.com/iszla/tegel/kits/tracker/locales"
	"github.com/iszla/tegel/kits/tracker/migrations"
	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/i18n"
	"github.com/iszla/tegel/modules/inbox"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/openapi"
	"github.com/iszla/tegel/modules/storage"
	"github.com/iszla/tegel/modules/tenant"
	"github.com/iszla/tegel/tegeltest"
)

// bearer authenticates "Bearer <user>" (test only).
type bearer struct{}

func (bearer) Scheme() auth.Scheme {
	return auth.Scheme{Name: "test", Type: "http", HTTPScheme: "bearer", Challenge: "Bearer"}
}

func (bearer) Authenticate(r *http.Request) (*auth.Principal, error) {
	user, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return nil, nil
	}
	return &auth.Principal{Subject: user}, nil
}

type api struct {
	t   *testing.T
	srv *tegeltest.Server
}

func (a api) do(method, path, user string, body any, out any) int {
	a.t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req := a.srv.NewRequest(method, path, r)
	req.Header.Set("Content-Type", "application/json")
	if user != "" {
		req.Header.Set("Authorization", "Bearer "+user)
	}
	res := a.srv.Do(req)
	if res.Status >= 400 && testing.Verbose() {
		a.t.Logf("%s %s: %d %s", method, path, res.Status, res.Body)
	}
	if out != nil && res.Status < 300 {
		if err := json.Unmarshal([]byte(res.Body), out); err != nil {
			a.t.Fatalf("%s %s: %v in %s", method, path, err, res.Body)
		}
	}
	return res.Status
}

func startAPI(t *testing.T) api {
	t.Helper()
	dir := t.TempDir()
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_PATH="+filepath.Join(dir, "tracker.db"), "TEGEL_STORAGE_ROOT="+filepath.Join(dir, "data")))
	d := sqlite.New(app)
	migrate.New(app, d, migrations.FS)
	tenants := tenant.New(app)
	tokens := auth.NewTokens(app, d)
	auth.New(app, tokens, bearer{})
	az := authz.New(app, d)
	ib := inbox.New(app, d, az)
	ws := workspace.New(app, workspace.Deps{DB: d, Authz: az, Inbox: ib, Tenants: tenants, Texts: i18n.New(app, locales.FS), API: openapi.New(app), People: fakePeople{"olle": "Olle", "anna": "Anna", "eve": "Eve"}})
	tracker.New(app, tracker.Deps{Workspace: ws, Tokens: tokens, Attachments: storage.New(app).Dir("attachments")})
	srv := tegeltest.Start(t, app)
	ctx := tenant.With(context.Background(), "default")
	for _, u := range []string{"olle", "anna"} {
		if err := az.AddMember(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	if err := az.Grant(ctx, "user:olle", authz.Owner, authz.All); err != nil {
		t.Fatal(err)
	}
	return api{t: t, srv: srv}
}

func TestAPIIsForMembersOnly(t *testing.T) {
	a := startAPI(t)
	// eve is a user of the service, but not a member of the tenant.
	for _, path := range []string{"/api/tracker/statuses", "/api/tracker/types", "/api/tracker/people?q=e", "/api/tracker/people?ids=olle"} {
		if s := a.do(http.MethodGet, path, "eve", nil, nil); s != http.StatusForbidden {
			t.Errorf("non-member GET %s: %d", path, s)
		}
	}
	if s := a.do(http.MethodPut, "/api/tracker/prefs/list", "eve", map[string]any{"prefs": map[string]any{"columns": []string{"key"}}}, nil); s != http.StatusForbidden {
		t.Errorf("non-member stores prefs: %d", s)
	}
	var people []tracker.PersonDTO
	if s := a.do(http.MethodGet, "/api/tracker/people?q=e", "anna", nil, &people); s != 200 || len(people) != 1 || people[0].ID != "olle" {
		t.Fatalf("search finds members only: %d %+v", s, people)
	}
}

func TestAPI(t *testing.T) {
	a := startAPI(t)
	if s := a.do(http.MethodGet, "/api/tracker/projects", "", nil, nil); s != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", s)
	}
	var people []tracker.PersonDTO
	if s := a.do(http.MethodGet, "/api/tracker/people?ids=olle,anna,ghost", "anna", nil, &people); s != 200 || len(people) != 2 || people[0].ID != "anna" || people[1].Name != "Olle" {
		t.Fatalf("people by ids %d %+v", s, people)
	}
	var types []tracker.TypeDTO
	if s := a.do(http.MethodGet, "/api/tracker/types", "anna", nil, &types); s != 200 || len(types) != 5 {
		t.Fatalf("types %d %+v", s, types)
	}

	if s := a.do(http.MethodPut, "/api/tracker/statuses/review", "anna", map[string]any{"name": "Review", "category": "in_progress"}, nil); s != http.StatusForbidden {
		t.Fatalf("member puts status: %d", s)
	}
	var review tracker.StatusDTO
	if s := a.do(http.MethodPut, "/api/tracker/statuses/review", "olle", map[string]any{"name": "Review", "category": "in_progress"}, &review); s != 200 || review.ID != "review" {
		t.Fatalf("put status %d %+v", s, review)
	}
	if s := a.do(http.MethodDelete, "/api/tracker/statuses/review", "olle", nil, nil); s != http.StatusNoContent {
		t.Fatalf("delete status %d", s)
	}

	var be tracker.ProjectDTO
	if s := a.do(http.MethodPost, "/api/tracker/projects", "anna", map[string]any{"key": "BE", "name": "Backend"}, nil); s != http.StatusForbidden {
		t.Fatalf("member creates project: %d", s)
	}
	if s := a.do(http.MethodPost, "/api/tracker/projects", "olle", map[string]any{"key": "BE", "name": "Backend"}, &be); s != 201 || be.Key != "BE" {
		t.Fatalf("create project %d %+v", s, be)
	}
	if s := a.do(http.MethodPost, "/api/tracker/projects", "olle", map[string]any{"key": "BE", "name": "Again"}, nil); s != http.StatusConflict {
		t.Fatalf("duplicate key: %d", s)
	}

	var epic, task tracker.TaskDTO
	if s := a.do(http.MethodPost, "/api/tracker/tasks", "anna", map[string]any{"projectId": be.ID, "typeId": "epic", "title": "Email"}, &epic); s != 201 || epic.Key != "BE-1" {
		t.Fatalf("create epic %d %+v", s, epic)
	}
	body := map[string]any{"parentId": epic.Key, "typeId": "task", "title": "SMTP", "description": "Ask @[Olle](user:olle) about BE-1 and BE-99", "estimate": 3}
	if s := a.do(http.MethodPost, "/api/tracker/tasks", "anna", body, &task); s != 201 || task.ParentID != epic.ID {
		t.Fatalf("create task %d %+v", s, task)
	}
	if s := a.do(http.MethodPost, "/api/tracker/tasks", "anna", map[string]any{"parentId": task.ID, "typeId": "epic", "title": "x"}, nil); s != http.StatusUnprocessableEntity {
		t.Fatalf("epic under task: %d", s)
	}

	var got tracker.TaskDTO
	if s := a.do(http.MethodGet, "/api/tracker/tasks/be-2", "anna", nil, &got); s != 200 {
		t.Fatalf("get %d", s)
	}
	if got.Description != body["description"] || !strings.Contains(got.DescriptionHTML, `>@Olle</span>`) ||
		!strings.Contains(got.DescriptionHTML, `class="reference" title="Email">BE-1</a>`) || strings.Contains(got.DescriptionHTML, `>BE-99</a>`) {
		t.Fatalf("description %q\n%s", got.Description, got.DescriptionHTML)
	}

	var patched tracker.TaskDTO
	if s := a.do(http.MethodPatch, "/api/tracker/tasks/"+task.ID, "anna", map[string]any{"statusId": "done", "assigneeId": "anna"}, &patched); s != 200 ||
		patched.Category != "done" || patched.AssigneeID != "anna" || patched.Version != 2 {
		t.Fatalf("patch %d %+v", s, patched)
	}
	if s := a.do(http.MethodGet, "/api/tracker/tasks/"+epic.Key, "anna", nil, &got); s != 200 || got.Progress.Done != 1 || got.Progress.DonePoints != 3 {
		t.Fatalf("epic progress %d %+v", s, got.Progress)
	}

	var found []tracker.TaskDTO
	query := map[string]any{"filter": map[string]any{"op": "and", "children": []any{
		map[string]any{"field": "descendant_of", "values": []string{"BE-1"}},
		map[string]any{"field": "text", "values": []string{"smtp"}},
	}}}
	if s := a.do(http.MethodPost, "/api/tracker/tasks/query", "anna", query, &found); s != 200 || len(found) != 1 || found[0].ID != task.ID {
		t.Fatalf("query %d %+v", s, found)
	}
	if s := a.do(http.MethodPost, "/api/tracker/tasks/query", "anna", map[string]any{"filter": map[string]any{"field": "nope", "values": []string{"x"}}}, nil); s != http.StatusUnprocessableEntity {
		t.Fatalf("bad filter: %d", s)
	}

	var boards []tracker.BoardDTO
	if s := a.do(http.MethodGet, "/api/tracker/boards", "anna", nil, &boards); s != 200 || len(boards) != 1 || boards[0].Columns[0].Statuses[0] != "todo" {
		t.Fatalf("boards %d %+v", s, boards)
	}
	newBoard := map[string]any{
		"projectId": be.ID, "name": "Team", "groupBy": "assignee",
		"filter":  map[string]any{"field": "project", "values": []string{be.ID}},
		"columns": []any{map[string]any{"name": "Open", "statuses": []string{"todo", "in-progress"}}, map[string]any{"name": "Done", "statuses": []string{"done"}}},
	}
	if s := a.do(http.MethodPost, "/api/tracker/boards", "anna", newBoard, nil); s != http.StatusForbidden {
		t.Fatalf("member creates board: %d", s)
	}
	var team tracker.BoardDTO
	if s := a.do(http.MethodPost, "/api/tracker/boards", "olle", newBoard, &team); s != 201 || team.DoneDays != 14 || team.GroupBy != "assignee" {
		t.Fatalf("create board %d %+v", s, team)
	}
	var view tracker.BoardViewDTO
	if s := a.do(http.MethodGet, "/api/tracker/boards/"+team.ID+"/view", "anna", nil, &view); s != 200 || len(view.Columns) != 2 ||
		len(view.Columns[0].Cards) != 1 || view.Columns[0].Cards[0].Key != "BE-1" || len(view.Columns[1].Cards) != 1 {
		t.Fatalf("view %d %+v", s, view)
	}
	team.Name = "Team 2"
	if s := a.do(http.MethodPut, "/api/tracker/boards/"+team.ID, "olle", team, &team); s != 200 || team.Name != "Team 2" {
		t.Fatalf("update board %d %+v", s, team)
	}
	if s := a.do(http.MethodDelete, "/api/tracker/boards/"+team.ID, "olle", nil, nil); s != http.StatusNoContent {
		t.Fatalf("delete board %d", s)
	}

	var group tracker.FieldGroupDTO
	if s := a.do(http.MethodPost, "/api/tracker/field-groups", "olle", map[string]any{"name": "Finance", "restricted": true}, &group); s != 201 {
		t.Fatalf("create group %d", s)
	}
	var cost, prio tracker.FieldDTO
	if s := a.do(http.MethodPost, "/api/tracker/projects/BE/fields", "olle", map[string]any{"name": "Cost", "kind": "number", "groupId": group.ID}, &cost); s != 201 {
		t.Fatalf("create field %d", s)
	}
	if s := a.do(http.MethodPost, "/api/tracker/projects/BE/fields", "olle", map[string]any{"name": "Priority", "kind": "select", "options": []string{"low", "high"}}, &prio); s != 201 {
		t.Fatalf("create field %d", s)
	}
	if s := a.do(http.MethodPatch, "/api/tracker/tasks/BE-1", "olle", map[string]any{"fields": map[string][]string{cost.ID: {"10"}, prio.ID: {"high"}}}, nil); s != 200 {
		t.Fatalf("set fields %d", s)
	}
	var fields []tracker.FieldDTO
	if s := a.do(http.MethodGet, "/api/tracker/projects/BE/fields", "anna", nil, &fields); s != 200 || len(fields) != 1 || fields[0].Name != "Priority" {
		t.Fatalf("member's fields %d %+v", s, fields)
	}
	var seen tracker.TaskDTO
	if s := a.do(http.MethodGet, "/api/tracker/tasks/BE-1", "anna", nil, &seen); s != 200 || len(seen.Fields) != 1 || seen.Fields[prio.ID][0] != "high" {
		t.Fatalf("member's task %d %+v", s, seen.Fields)
	}
	if s := a.do(http.MethodPut, "/api/tracker/field-groups/"+group.ID+"/access", "olle", map[string]any{"subject": "user:anna", "role": "tracker-field-viewer"}, nil); s != 204 {
		t.Fatalf("grant group %d", s)
	}
	if s := a.do(http.MethodGet, "/api/tracker/tasks/BE-1", "anna", nil, &seen); s != 200 || seen.Fields[cost.ID][0] != "10" {
		t.Fatalf("granted member's task %d %+v", s, seen.Fields)
	}

	if s := a.do(http.MethodPut, "/api/tracker/prefs/list", "anna", map[string]any{"prefs": map[string]any{"columns": []string{"key"}}}, nil); s != 204 {
		t.Fatalf("set prefs %d", s)
	}
	var prefs map[string]any
	if s := a.do(http.MethodGet, "/api/tracker/prefs/list", "anna", nil, &prefs); s != 200 || fmt.Sprint(prefs["prefs"]) != "map[columns:[key]]" {
		t.Fatalf("prefs %d %v", s, prefs)
	}

	var target tracker.TaskDTO
	if s := a.do(http.MethodPost, "/api/tracker/tasks", "anna", map[string]any{"projectId": be.ID, "typeId": "task", "title": "Blocked one"}, &target); s != 201 {
		t.Fatalf("create %d", s)
	}
	if s := a.do(http.MethodPost, "/api/tracker/tasks/BE-1/links", "anna", map[string]any{"kind": "blocks", "taskId": target.Key}, nil); s != 204 {
		t.Fatalf("link %d", s)
	}
	var links tracker.LinksDTO
	if s := a.do(http.MethodGet, "/api/tracker/tasks/"+target.Key+"/links", "anna", nil, &links); s != 200 || len(links.Links) != 1 || links.Links[0].Kind != "blocked_by" {
		t.Fatalf("links %d %+v", s, links)
	}
	var blocked tracker.TaskDTO
	if s := a.do(http.MethodGet, "/api/tracker/tasks/"+target.Key, "anna", nil, &blocked); s != 200 || blocked.Blockers != 1 {
		t.Fatalf("blockers %d %+v", s, blocked.Blockers)
	}
	if s := a.do(http.MethodDelete, "/api/tracker/tasks/"+target.Key+"/links/blocked_by/BE-1", "anna", nil, nil); s != 204 {
		t.Fatalf("unlink %d", s)
	}
	if s := a.do(http.MethodPost, "/api/tracker/tasks/"+target.Key+"/archive", "anna", map[string]any{"archived": true}, nil); s >= 300 {
		t.Fatalf("archive %d", s) // out of the way of the lists below
	}

	if s := a.do(http.MethodPut, "/api/tracker/projects/BE/estimates", "olle", map[string]any{"estimates": "sizes"}, nil); s != 204 {
		t.Fatalf("scheme %d", s)
	}
	var sizes []tracker.SizeDTO
	if s := a.do(http.MethodGet, "/api/tracker/sizes", "anna", nil, &sizes); s != 200 || len(sizes) != 5 {
		t.Fatalf("sizes %d %+v", s, sizes)
	}
	var sized tracker.TaskDTO
	if s := a.do(http.MethodPost, "/api/tracker/tasks", "olle", map[string]any{"projectId": be.ID, "typeId": "task", "title": "Sized", "size": "M"}, &sized); s != 201 || sized.Estimate != 3 {
		t.Fatalf("sized %d %+v", s, sized)
	}
	if s := a.do(http.MethodPut, "/api/tracker/sizes/M", "olle", map[string]any{"value": 4}, nil); s != 204 {
		t.Fatalf("put size %d", s)
	}
	if s := a.do(http.MethodPost, "/api/tracker/tasks/"+sized.Key+"/archive", "olle", map[string]any{"archived": true}, nil); s >= 300 {
		t.Fatalf("archive %d", s)
	}
	if s := a.do(http.MethodPut, "/api/tracker/projects/BE/estimates", "olle", map[string]any{"estimates": "points"}, nil); s != 204 {
		t.Fatalf("scheme back %d", s)
	}

	var history []tracker.ChangeDTO
	if s := a.do(http.MethodGet, "/api/tracker/tasks/"+task.ID+"/history", "anna", nil, &history); s != 200 || len(history) != 3 || history[1].Field != "status" {
		t.Fatalf("history %d %+v", s, history)
	}

	var sec tracker.ProjectDTO
	a.do(http.MethodPost, "/api/tracker/projects", "olle", map[string]any{"key": "SEC", "name": "Security", "private": true}, &sec)
	var secret tracker.TaskDTO
	a.do(http.MethodPost, "/api/tracker/tasks", "olle", map[string]any{"projectId": sec.ID, "typeId": "task", "title": "Hidden"}, &secret)
	if s := a.do(http.MethodGet, "/api/tracker/tasks/SEC-1", "anna", nil, nil); s != http.StatusNotFound {
		t.Fatalf("hidden task: %d", s)
	}
	var projects []tracker.ProjectDTO
	if s := a.do(http.MethodGet, "/api/tracker/projects", "anna", nil, &projects); s != 200 || len(projects) != 1 {
		t.Fatalf("projects %d %+v", s, projects)
	}

	if s := a.do(http.MethodPut, "/api/tracker/projects/SEC/access", "olle", map[string]any{"subject": "user:anna", "role": "tracker-viewer"}, nil); s != http.StatusNoContent {
		t.Fatalf("set role %d", s)
	}
	var access []tracker.AccessDTO
	if s := a.do(http.MethodGet, "/api/tracker/projects/SEC/access", "olle", nil, &access); s != 200 || len(access) != 2 {
		t.Fatalf("access %d %+v", s, access)
	}
	if s := a.do(http.MethodGet, "/api/tracker/tasks/SEC-1", "anna", nil, nil); s != 200 {
		t.Fatalf("viewer reads: %d", s)
	}
	if s := a.do(http.MethodPut, "/api/tracker/projects/SEC/access", "olle", map[string]any{"subject": "user:anna", "role": "owner"}, nil); s != http.StatusUnprocessableEntity {
		t.Fatalf("owner on project: %d", s)
	}

	if s := a.do(http.MethodPost, "/api/tracker/tasks/"+epic.Key+"/archive", "anna", map[string]any{"archived": true}, nil); s != http.StatusNoContent {
		t.Fatalf("archive %d", s)
	}
	if s := a.do(http.MethodPost, "/api/tracker/tasks/query", "anna", map[string]any{}, &found); s != 200 || len(found) != 1 || found[0].Key != "SEC-1" {
		t.Fatalf("after archive %d %+v", s, found)
	}
}

// What somebody can run into is explained in their language, and notices
// lead into the workspace.
func TestTrackerInTheWorkspace(t *testing.T) {
	a := startAPI(t)
	if s := a.do(http.MethodPut, "/api/workspace/me", "olle", map[string]any{"language": "sv", "theme": "", "email": ""}, nil); s != http.StatusNoContent {
		t.Fatalf("choose Swedish: %d", s)
	}
	ask := func(method, path, user, body string) tegeltest.Response {
		req := a.srv.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+user)
		return a.srv.Do(req)
	}
	if res := ask(http.MethodPost, "/api/tracker/projects", "olle", `{"key":"BE","name":"Backend"}`); res.Status != http.StatusCreated {
		t.Fatalf("%d %s", res.Status, res.Body)
	}
	if res := ask(http.MethodPost, "/api/tracker/projects", "olle", `{"key":"BE","name":"Igen"}`); res.Status != http.StatusConflict || !strings.Contains(res.Body, "Nyckeln BE används redan.") {
		t.Fatalf("%d %s", res.Status, res.Body)
	}
	if res := ask(http.MethodPost, "/api/tracker/tasks", "anna", `{"projectId":"`+project(t, a, "BE").ID+`","typeId":"task","title":"Login","assigneeId":"olle"}`); res.Status != http.StatusCreated {
		t.Fatalf("%d %s", res.Status, res.Body)
	}
	if res := ask(http.MethodGet, "/api/workspace/inbox", "olle", ""); !strings.Contains(res.Body, `"path":"tracker/tasks/BE-1"`) || !strings.Contains(res.Body, `"kind":"tracker.assigned"`) {
		t.Fatalf("inbox %s", res.Body)
	}
	if res := ask(http.MethodGet, "/api/workspace/search?q=be-1", "olle", ""); !strings.Contains(res.Body, `{"kind":"task","hits":[{"title":"Login","detail":"BE-1","path":"tracker/tasks/BE-1"}]}`) {
		t.Fatalf("search %s", res.Body)
	}
	if res := ask(http.MethodGet, "/api/workspace/me", "olle", ""); !strings.Contains(res.Body, `"tracker.admin"`) || !strings.Contains(res.Body, `"tracker.project.create"`) {
		t.Fatalf("an owner's permissions %s", res.Body)
	}
}

func project(t *testing.T, a api, key string) tracker.ProjectDTO {
	t.Helper()
	var p tracker.ProjectDTO
	if s := a.do(http.MethodGet, "/api/tracker/projects/"+key, "olle", nil, &p); s != http.StatusOK {
		t.Fatalf("project %s: %d", key, s)
	}
	return p
}
