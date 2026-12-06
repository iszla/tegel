package tracker_test

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"

	"github.com/iszla/tegel/kits/tracker/internal/tracker"
)

func TestCollaborationAPI(t *testing.T) {
	a := startAPI(t)
	var be tracker.ProjectDTO
	a.do(http.MethodPost, "/api/tracker/projects", "olle", map[string]any{"key": "BE", "name": "Backend"}, &be)
	var task tracker.TaskDTO
	if s := a.do(http.MethodPost, "/api/tracker/tasks", "olle", map[string]any{"projectId": be.ID, "typeId": "task", "title": "Login"}, &task); s != 201 {
		t.Fatalf("create %d", s)
	}

	var c tracker.CommentDTO
	if s := a.do(http.MethodPost, "/api/tracker/tasks/BE-1/comments", "anna", map[string]any{"body": "Hi @[Olle](user:olle)"}, &c); s != 201 || c.Author != "anna" || c.HTML == "" {
		t.Fatalf("comment %d %+v", s, c)
	}
	if s := a.do(http.MethodPatch, "/api/tracker/comments/"+c.ID, "olle", map[string]any{"body": "x"}, nil); s != http.StatusForbidden {
		t.Fatalf("edit someone else's: %d", s)
	}
	var list []tracker.CommentDTO
	if s := a.do(http.MethodGet, "/api/tracker/tasks/BE-1/comments", "olle", nil, &list); s != 200 || len(list) != 1 {
		t.Fatalf("list %d %+v", s, list)
	}

	var w tracker.WatchersDTO
	if s := a.do(http.MethodGet, "/api/tracker/tasks/BE-1/watchers", "anna", nil, &w); s != 200 || !w.Watching || len(w.Watchers) != 2 {
		t.Fatalf("watchers %d %+v", s, w)
	}
	if s := a.do(http.MethodDelete, "/api/tracker/tasks/BE-1/watch", "anna", nil, nil); s != http.StatusNoContent {
		t.Fatalf("unwatch %d", s)
	}

	if s := a.do(http.MethodPut, "/api/tracker/tasks/BE-1/labels", "anna", map[string]any{"labels": []string{"auth"}}, nil); s != http.StatusNoContent {
		t.Fatalf("labels %d", s)
	}
	a.do(http.MethodGet, "/api/tracker/tasks/BE-1", "anna", nil, &task)
	if len(task.Labels) != 1 || task.Labels[0] != "auth" {
		t.Fatalf("task labels %+v", task.Labels)
	}

	var page tracker.InboxPageDTO
	if s := a.do(http.MethodGet, "/api/tracker/inbox", "olle", nil, &page); s != 200 || page.Unread != 1 || len(page.Entries) != 1 || page.Entries[0].Title != "BE-1 Login" || page.Entries[0].Kind != tracker.KindMention {
		t.Fatalf("inbox %d %+v", s, page)
	}
	if s := a.do(http.MethodPost, "/api/tracker/inbox/"+page.Entries[0].ID+"/read", "olle", nil, nil); s != http.StatusNoContent {
		t.Fatalf("read %d", s)
	}
	var unread tracker.UnreadDTO
	if a.do(http.MethodGet, "/api/tracker/inbox/unread", "olle", nil, &unread); unread.Unread != 0 {
		t.Fatalf("unread %+v", unread)
	}
	var prefs []tracker.InboxPrefDTO
	if s := a.do(http.MethodGet, "/api/tracker/inbox/prefs", "olle", nil, &prefs); s != 200 || len(prefs) != 5 {
		t.Fatalf("prefs %d %+v", s, prefs)
	}
	if s := a.do(http.MethodPut, "/api/tracker/inbox/prefs/nope", "olle", map[string]any{"on": true}, nil); s != 422 {
		t.Fatalf("unknown kind %d", s)
	}
}

func TestAttachmentAPI(t *testing.T) {
	a := startAPI(t)
	var be tracker.ProjectDTO
	a.do(http.MethodPost, "/api/tracker/projects", "olle", map[string]any{"key": "BE", "name": "Backend"}, &be)
	a.do(http.MethodPost, "/api/tracker/tasks", "olle", map[string]any{"projectId": be.ID, "typeId": "task", "title": "Login"}, nil)

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "page.html")
	_, _ = fw.Write([]byte("<script>alert(1)</script>"))
	_ = mw.Close()
	req := a.srv.NewRequest(http.MethodPost, "/api/tracker/tasks/BE-1/attachments", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer anna")
	res := a.srv.Do(req)
	var got []tracker.AttachmentDTO
	if res.Status != 201 || json.Unmarshal([]byte(res.Body), &got) != nil || len(got) != 1 || got[0].Name != "page.html" {
		t.Fatalf("upload %d %s", res.Status, res.Body)
	}

	req = a.srv.NewRequest(http.MethodGet, got[0].URL, nil)
	req.Header.Set("Authorization", "Bearer olle")
	res = a.srv.Do(req)
	if res.Status != 200 || res.Body != "<script>alert(1)</script>" {
		t.Fatalf("download %d %s", res.Status, res.Body)
	}
	if ct := res.Header.Get("Content-Type"); ct != "application/octet-stream" || !strings.HasPrefix(res.Header.Get("Content-Disposition"), "attachment") {
		t.Fatalf("html must download: %s %s", ct, res.Header.Get("Content-Disposition"))
	}
	if s := a.do(http.MethodGet, got[0].URL, "", nil, nil); s != http.StatusUnauthorized {
		t.Fatalf("anonymous download %d", s)
	}
	var list []tracker.AttachmentDTO
	if s := a.do(http.MethodGet, "/api/tracker/tasks/BE-1/attachments", "olle", nil, &list); s != 200 || len(list) != 1 {
		t.Fatalf("list %d %+v", s, list)
	}
	if s := a.do(http.MethodDelete, "/api/tracker/attachments/"+got[0].ID, "anna", nil, nil); s != http.StatusNoContent {
		t.Fatalf("delete %d", s)
	}
}

// upload posts files (name -> size in bytes) to a task in one request.
func (a api) upload(t *testing.T, ref, user string, sizes map[string]int) (int, []tracker.AttachmentDTO) {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for name, size := range sizes {
		fw, err := mw.CreateFormFile("file", name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fw.Write(bytes.Repeat([]byte("x"), size))
	}
	_ = mw.Close()
	req := a.srv.NewRequest(http.MethodPost, "/api/tracker/tasks/"+ref+"/attachments", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+user)
	res := a.srv.Do(req)
	var got []tracker.AttachmentDTO
	if res.Status == http.StatusCreated {
		if err := json.Unmarshal([]byte(res.Body), &got); err != nil {
			t.Fatal(err)
		}
	}
	return res.Status, got
}

func TestUploadLimitsEachFileNotTheirSum(t *testing.T) {
	a := startAPI(t)
	var be tracker.ProjectDTO
	a.do(http.MethodPost, "/api/tracker/projects", "olle", map[string]any{"key": "BE", "name": "Backend"}, &be)
	a.do(http.MethodPost, "/api/tracker/tasks", "olle", map[string]any{"projectId": be.ID, "typeId": "task", "title": "Login"}, nil)

	const mib = 1 << 20
	if s, got := a.upload(t, "BE-1", "anna", map[string]int{"a.txt": 10 * mib, "b.txt": 10 * mib, "c.txt": 10 * mib}); s != http.StatusCreated || len(got) != 3 {
		t.Fatalf("three 10 MiB files: %d, %d attached", s, len(got))
	}
	if s, _ := a.upload(t, "BE-1", "anna", map[string]int{"big.bin": tracker.MaxAttachmentBytes + 1}); s != http.StatusRequestEntityTooLarge {
		t.Fatalf("a file over the limit: %d", s)
	}
}
