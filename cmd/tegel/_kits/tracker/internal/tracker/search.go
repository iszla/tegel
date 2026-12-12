package tracker

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/kits/tracker/internal/workspace"
	"github.com/iszla/tegel/modules/tenant"
)

// wireSearch adds tasks, projects and saved views to the workspace's
// search.
func (t *Tracker) wireSearch() {
	t.ws.Search(workspace.Source{Kind: "task", Perm: PermView, Find: t.findTasks})
	t.ws.Search(workspace.Source{Kind: "tracker.project", Perm: PermView, Find: t.findProjects})
	t.ws.Search(workspace.Source{Kind: "tracker.view", Perm: PermView, Find: t.findViews})
}

// findTasks finds the task with a key (also one it had before) first, then
// those whose title or description has the words.
func (t *Tracker) findTasks(ctx context.Context, q string, limit int) ([]workspace.Hit, error) {
	var tasks []Task
	if key := strings.ToUpper(strings.TrimSpace(q)); taskKeyPattern.FindString(key) == key {
		task, err := t.Task(ctx, key)
		if err == nil {
			tasks = append(tasks, task)
		} else if !errors.Is(err, ErrNotFound) {
			return nil, err
		}
	}
	words := strings.Fields(q)
	found, err := t.List(ctx, ListOptions{Filter: Filter{Field: FieldText, Values: []string{strings.Join(words[:min(len(words), maxFilterWords)], " ")}}, Limit: limit})
	if err != nil {
		return nil, err
	}
	hits := []workspace.Hit{}
	for _, task := range append(tasks, found...) {
		if len(hits) == limit || (len(hits) > 0 && len(tasks) > 0 && task.ID == tasks[0].ID) {
			continue
		}
		hits = append(hits, workspace.Hit{Title: task.Title, Detail: task.Key, Path: taskPath(task.Key)})
	}
	return hits, nil
}

func (t *Tracker) findProjects(ctx context.Context, q string, limit int) ([]workspace.Hit, error) {
	projects, err := t.Projects(ctx, false)
	if err != nil {
		return nil, err
	}
	hits := []workspace.Hit{}
	for _, p := range projects {
		if len(hits) < limit && (contains(p.Name, q) || strings.EqualFold(p.Key, q)) {
			hits = append(hits, workspace.Hit{Title: p.Name, Detail: p.Key, Path: "tracker/tasks?project=" + url.QueryEscape(p.ID)})
		}
	}
	return hits, nil
}

func (t *Tracker) findViews(ctx context.Context, q string, limit int) ([]workspace.Hit, error) {
	views, err := t.SavedViews(ctx)
	if err != nil {
		return nil, err
	}
	hits := []workspace.Hit{}
	for _, v := range views {
		if len(hits) < limit && contains(v.Name, q) {
			hits = append(hits, workspace.Hit{Title: v.Name, Path: strings.TrimSuffix("tracker/tasks?"+v.Query, "?")})
		}
	}
	return hits, nil
}

func contains(s, q string) bool { return strings.Contains(strings.ToLower(s), strings.ToLower(q)) }

// oldLinks sends links to the tracker from before it was part of the
// workspace, in mail and bookmarks, to where the page is now.
func oldLinks(r chi.Router) {
	to := func(w http.ResponseWriter, r *http.Request) {
		u := url.URL{Path: tenant.Prefix(r.Context()) + "/app" + newPath(chi.URLParam(r, "*"), r.URL.RawQuery != ""), RawQuery: r.URL.RawQuery}
		http.Redirect(w, r, u.String(), http.StatusFound)
	}
	r.Get("/tracker", to)
	r.Get("/tracker/*", to)
}

// newPath is where a page of the old app is in the workspace. Its first
// page was the list when the address had filters.
func newPath(path string, filters bool) string {
	path = strings.Trim(path, "/")
	first, rest, _ := strings.Cut(path, "/")
	switch {
	case path == "" && filters:
		return "/tracker/tasks"
	case path == "", first == "inbox":
		return ""
	case first == "me", path == "admin":
		return "/settings"
	case first == "admin":
		return "/settings/" + rest
	}
	return "/tracker/" + path
}
