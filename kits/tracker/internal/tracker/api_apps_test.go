package tracker_test

import (
	"net/http"
	"testing"

	"github.com/iszla/tegel/kits/tracker/internal/tracker"
)

// TestAppAPI installs an app and uses its real token over HTTP.
func TestAppAPI(t *testing.T) {
	a := startAPI(t)
	a.do(http.MethodPost, "/api/tracker/projects", "olle", map[string]any{"key": "BE", "name": "Backend"}, nil)
	a.do(http.MethodPost, "/api/tracker/projects", "olle", map[string]any{"key": "FE", "name": "Frontend"}, nil)
	manifest := map[string]any{"id": "ci", "name": "CI", "role": "tracker-member", "projects": []string{"BE"}}
	if s := a.do(http.MethodPost, "/api/tracker/apps", "anna", manifest, nil); s != 403 {
		t.Fatalf("member installs %d", s)
	}
	var got tracker.InstalledAppDTO
	if s := a.do(http.MethodPost, "/api/tracker/apps", "olle", manifest, &got); s != 201 || got.Token == "" || got.App.Projects[0] == "BE" {
		t.Fatalf("install %d %+v", s, got)
	}
	var task tracker.TaskDTO
	if s := a.do(http.MethodPost, "/api/tracker/tasks", got.Token, map[string]any{"projectId": got.App.Projects[0], "typeId": "task", "title": "Flaky test"}, &task); s != 201 || task.Key != "BE-1" {
		t.Fatalf("app creates %d %+v", s, task)
	}
	if s := a.do(http.MethodGet, "/api/tracker/projects/FE", got.Token, nil, nil); s != 404 {
		t.Fatalf("app sees FE %d", s)
	}
	if s := a.do(http.MethodGet, "/api/tracker/apps", got.Token, nil, nil); s != 403 {
		t.Fatalf("app lists apps %d", s)
	}
	link := map[string]any{"url": "https://git.example/pr/7", "title": "PR #7", "status": "checks passing", "tone": "good"}
	if s := a.do(http.MethodPut, "/api/tracker/tasks/BE-1/remote-links", got.Token, link, nil); s != 200 {
		t.Fatalf("link %d", s)
	}
	var links []tracker.RemoteLinkDTO
	if s := a.do(http.MethodGet, "/api/tracker/tasks/BE-1/remote-links", "anna", nil, &links); s != 200 || len(links) != 1 || links[0].OwnerName != "CI" || links[0].Tone != "good" {
		t.Fatalf("links %d %+v", s, links)
	}
	var people []tracker.PersonDTO
	if s := a.do(http.MethodGet, "/api/tracker/people?ids=app:ci,olle", "anna", nil, &people); s != 200 || len(people) != 2 || people[0].ID != "app:ci" || people[0].Name != "CI" {
		t.Fatalf("people %d %+v", s, people)
	}
	var apps []tracker.AppDTO
	if s := a.do(http.MethodGet, "/api/tracker/apps", "olle", nil, &apps); s != 200 || len(apps) != 1 || apps[0].Webhook != nil {
		t.Fatalf("apps %d %+v", s, apps)
	}
	var rotated struct{ Value string }
	if s := a.do(http.MethodPost, "/api/tracker/apps/ci/token", "olle", nil, &rotated); s != 201 || rotated.Value == "" {
		t.Fatalf("rotate %d", s)
	}
	// A dead token is no app any more (the test authenticator then takes
	// it for an unknown user, who sees nothing).
	if s := a.do(http.MethodGet, "/api/tracker/tasks/BE-1", got.Token, nil, nil); s == 200 {
		t.Fatalf("old token %d", s)
	}
	if s := a.do(http.MethodGet, "/api/tracker/tasks/BE-1", rotated.Value, nil, nil); s != 200 {
		t.Fatalf("new token %d", s)
	}
	if s := a.do(http.MethodDelete, "/api/tracker/apps/ci", "olle", nil, nil); s != 204 {
		t.Fatalf("uninstall %d", s)
	}
	if s := a.do(http.MethodGet, "/api/tracker/tasks/BE-1", rotated.Value, nil, nil); s == 200 {
		t.Fatalf("token after uninstall %d", s)
	}
}
