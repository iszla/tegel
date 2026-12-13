package tracker_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/jobs"
	"github.com/iszla/tegel/modules/keyring"
	"github.com/iszla/tegel/modules/tenant"
	"github.com/iszla/tegel/tegeltest"

	"github.com/iszla/tegel/kits/tracker/internal/tracker"
	"github.com/iszla/tegel/kits/tracker/internal/workspace"
)

// asCI is a context for the "ci" app's token in acme.
func (e *env) asCI() context.Context {
	return auth.WithPrincipal(e.in("acme"), &auth.Principal{Subject: "app:ci", Attrs: map[string]string{authz.SubjectAttr: "app:ci"}})
}

// An app gets a tracker role, and no more than its installer holds where
// it is granted.
func TestInstallAppGrantsNoMoreThanTheInstallerHolds(t *testing.T) {
	w := newWorld(t)
	w.must(w.az.PutRole(w.in("acme"), authz.Role{ID: "tracker-admin", Name: "Admin", Permissions: []string{tracker.PermAdmin}}))
	w.must(w.az.PutRole(w.in("acme"), authz.Role{ID: "billing-admin", Name: "Billing", Permissions: []string{"billing.manage"}}))
	w.must(w.az.Grant(w.in("acme"), "user:anna", "tracker-admin", authz.All))
	w.must(w.az.Grant(w.in("acme"), "user:anna", "tracker-lead", "project:"+w.be.ID))

	if _, err := w.tr.InstallApp(w.as("olle"), tracker.AppManifest{ID: "billing", Name: "Billing", Role: "billing-admin"}); !errors.Is(err, tracker.ErrInvalid) {
		t.Fatalf("a role beyond the tracker: %v", err)
	}
	if _, err := w.tr.InstallApp(w.as("anna"), tracker.AppManifest{ID: "lead", Name: "Lead", Role: "tracker-lead"}); !errors.Is(err, tracker.ErrForbidden) {
		t.Fatalf("tenant-wide lead from an admin who can't view SEC: %v", err)
	}
	if _, err := w.tr.InstallApp(w.as("anna"), tracker.AppManifest{ID: "lead", Name: "Lead", Role: "tracker-lead", Projects: []string{"BE", "FE"}}); !errors.Is(err, tracker.ErrForbidden) {
		t.Fatalf("lead on FE, which anna doesn't lead: %v", err)
	}
	if _, err := w.tr.InstallApp(w.as("anna"), tracker.AppManifest{ID: "lead", Name: "Lead", Role: "tracker-lead", Projects: []string{"BE"}}); err != nil {
		t.Fatalf("lead on BE, which anna leads: %v", err)
	}
	if _, err := w.tr.InstallApp(w.as("olle"), tracker.AppManifest{ID: "all", Name: "All", Role: "tracker-lead"}); err != nil {
		t.Fatalf("owner, tenant-wide: %v", err)
	}
	if grants, _ := w.az.Grants(w.in("acme"), authz.GrantFilter{Subject: "app:billing"}); len(grants) != 0 {
		t.Fatalf("refused install left grants %+v", grants)
	}
}

func TestInstallApp(t *testing.T) {
	w := newWorld(t)
	m := tracker.AppManifest{ID: "ci", Name: "CI", Role: "tracker-member", Projects: []string{"BE"}}
	if _, err := w.tr.InstallApp(w.as("anna"), m); !errors.Is(err, tracker.ErrForbidden) {
		t.Fatalf("member installs: %v", err)
	}
	for name, bad := range map[string]tracker.AppManifest{
		"id":         {ID: "C I", Name: "CI", Role: "tracker-member"},
		"no name":    {ID: "ci", Role: "tracker-member"},
		"owner role": {ID: "ci", Name: "CI", Role: authz.Owner},
		"no role":    {ID: "ci", Name: "CI", Role: "nope"},
		"project":    {ID: "ci", Name: "CI", Role: "tracker-member", Projects: []string{"NOPE"}},
		"events":     {ID: "ci", Name: "CI", Role: "tracker-member", Events: []string{"task.*"}},
		"url":        {ID: "ci", Name: "CI", Role: "tracker-member", WebhookURL: "ftp://x", Events: []string{"task.*"}},
	} {
		if _, err := w.tr.InstallApp(w.as("olle"), bad); !errors.Is(err, tracker.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	got, err := w.tr.InstallApp(w.as("olle"), m)
	w.must(err)
	if got.Token == "" || got.Secret != "" || got.App.InstalledBy != "olle" || len(got.App.Projects) != 1 || got.App.Projects[0] != w.be.ID {
		t.Fatalf("installed %+v", got)
	}
	if _, err := w.tr.InstallApp(w.as("olle"), m); !errors.Is(err, tracker.ErrConflict) {
		t.Fatalf("twice: %v", err)
	}
	p, err := w.tokens.Authenticate(tokenRequest(got.Token))
	w.must(err)
	if authz.SubjectOf(p) != "app:ci" {
		t.Fatalf("token principal %+v", p)
	}

	// The app has its role on BE only, and isn't in everyone.
	task, err := w.tr.CreateTask(w.asCI(), tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "From CI"})
	w.must(err)
	if task.ReporterID != "app:ci" {
		t.Fatalf("reporter %q", task.ReporterID)
	}
	if _, err := w.tr.CreateTask(w.asCI(), tracker.NewTask{ProjectID: w.fe.ID, TypeID: "task", Title: "x"}); !errors.Is(err, tracker.ErrNotFound) {
		t.Fatalf("FE: %v", err)
	}
	apps, err := w.tr.Apps(w.as("olle"))
	w.must(err)
	if len(apps) != 1 || apps[0].Name != "CI" {
		t.Fatalf("apps %+v", apps)
	}
	if _, err := w.tr.Apps(w.as("anna")); !errors.Is(err, tracker.ErrForbidden) {
		t.Fatalf("member lists apps: %v", err)
	}

	// Remote links: the app writes them, readers of the task see them.
	link := tracker.RemoteLink{URL: "https://git.example/pr/42", Title: "PR #42", Status: "open", Tone: "neutral"}
	_, err = w.tr.SetRemoteLink(w.asCI(), task.Key, link)
	w.must(err)
	link.Status, link.Tone = "merged", "good"
	_, err = w.tr.SetRemoteLink(w.asCI(), task.Key, link) // same url: replaced
	w.must(err)
	for name, bad := range map[string]tracker.RemoteLink{
		"scheme": {URL: "javascript:alert(1)", Title: "x"},
		"title":  {URL: "https://x.example"},
		"tone":   {URL: "https://x.example", Title: "x", Tone: "pink"},
	} {
		if _, err := w.tr.SetRemoteLink(w.asCI(), task.Key, bad); !errors.Is(err, tracker.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	links, err := w.tr.RemoteLinks(w.as("bert"), task.Key)
	w.must(err)
	if len(links) != 1 || links[0].Status != "merged" || links[0].Tone != "good" || links[0].Owner != "app:ci" || links[0].OwnerName != "CI" {
		t.Fatalf("links %+v", links)
	}
	if err := w.tr.DeleteRemoteLink(w.as("anna"), links[0].ID); !errors.Is(err, tracker.ErrForbidden) {
		t.Fatalf("member deletes the app's link: %v", err)
	}

	// Uninstalling takes the token, the grants and the links.
	if err := w.tr.UninstallApp(w.as("anna"), "ci"); !errors.Is(err, tracker.ErrForbidden) {
		t.Fatalf("member uninstalls: %v", err)
	}
	w.must(w.tr.UninstallApp(w.as("olle"), "ci"))
	if _, err := w.tokens.Authenticate(tokenRequest(got.Token)); err == nil {
		t.Fatal("token still works")
	}
	if _, err := w.tr.Task(w.asCI(), task.Key); !errors.Is(err, tracker.ErrNotFound) {
		t.Fatalf("after uninstall: %v", err)
	}
	if links, _ := w.tr.RemoteLinks(w.as("bert"), task.Key); len(links) != 0 {
		t.Fatalf("links left %+v", links)
	}
	// A user's own link stays theirs.
	_, err = w.tr.SetRemoteLink(w.as("anna"), task.Key, tracker.RemoteLink{URL: "https://docs.example/spec", Title: "Spec"})
	w.must(err)
	links, _ = w.tr.RemoteLinks(w.as("bert"), task.Key)
	if len(links) != 1 || links[0].Owner != "user:anna" || links[0].OwnerName != "Anna" {
		t.Fatalf("user link %+v", links)
	}
	w.must(w.tr.DeleteRemoteLink(w.as("olle"), links[0].ID)) // a lead may
}

func tokenRequest(tok string) *http.Request {
	r := httptest.NewRequestWithContext(tenant.With(context.Background(), "acme"), http.MethodGet, "/", nil)
	r.Header.Set("Authorization", "Bearer "+tok)
	return r
}

// receiver collects webhook deliveries.
type receiver struct {
	*httptest.Server
	mu  sync.Mutex
	got []map[string]any
}

func newReceiver(t *testing.T) *receiver {
	r := &receiver{}
	r.Server = httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		var m map[string]any
		_ = json.Unmarshal(body, &m)
		r.mu.Lock()
		r.got = append(r.got, m)
		r.mu.Unlock()
	}))
	t.Cleanup(r.Close)
	return r
}

// wait returns the deliveries once there are n.
func (r *receiver) wait(t *testing.T, n int) []map[string]any {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		r.mu.Lock()
		if len(r.got) >= n {
			out := append([]map[string]any(nil), r.got...)
			r.mu.Unlock()
			return out
		}
		r.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	t.Fatalf("got %d deliveries, want %d: %v", len(r.got), n, r.got)
	return nil
}

// hookedWorld is a world wired with webhooks that may reach a local
// receiver.
func hookedWorld(t *testing.T) *world {
	t.Helper()
	return hookedWorldWith(t, "TEGEL_WEBHOOKS_ALLOW_HTTP=true")
}

func hookedWorldWith(t *testing.T, env ...string) *world {
	t.Helper()
	key, err := keyring.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	app := tegeltest.New(t, tegeltest.WithEnv(append(env, "TEGEL_DB_PATH="+filepath.Join(dir, "tracker.db"), "TEGEL_STORAGE_ROOT="+filepath.Join(dir, "data"),
		"TEGEL_KEYRING_KEYS=k1="+key, "TEGEL_HTTPCLIENT_WEBHOOKS_ALLOW_PRIVATE=127.0.0.1/32")...))
	return newWorldOn(t, startWith(t, app, sqlite.New(app), withHooks(jobs.PollInterval(5*time.Millisecond))))
}

// What an admin sees is in their language, not webhooks' own error.
func TestAnAppsWebhookMustBeHTTPS(t *testing.T) {
	w := hookedWorldWith(t)
	_, err := w.tr.InstallApp(w.as("olle"), tracker.AppManifest{
		ID: "ci", Name: "CI", Role: "tracker-viewer", WebhookURL: "http://example.com/hook", Events: []string{"task.updated"},
	})
	var r *workspace.RefusalError
	if !errors.As(err, &r) || r.Text != "tracker.url" {
		t.Fatalf("%v", err)
	}
}

func TestArchivingAndLabelsEmitTaskUpdated(t *testing.T) {
	w := hookedWorld(t)
	recv := newReceiver(t)
	_, err := w.tr.InstallApp(w.as("olle"), tracker.AppManifest{
		ID: "ci", Name: "CI", Role: "tracker-viewer", Projects: []string{"BE"}, WebhookURL: recv.URL, Events: []string{"task.updated"},
	})
	w.must(err)
	epic := w.create("anna", tracker.NewTask{ProjectID: w.be.ID, TypeID: "epic", Title: "Epic"})
	child := w.create("anna", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "Child", ParentID: epic.ID})
	w.must(w.tr.SetLabels(w.as("anna"), child.Key, []string{"backend"}))
	w.must(w.tr.Archive(w.as("anna"), epic.Key, true))

	type event struct {
		key, changes string
		archived     bool
		labels       int
	}
	var got []event
	for _, d := range recv.wait(t, 3) {
		data := d["data"].(map[string]any)
		task := data["task"].(map[string]any)
		var changes []string
		for _, c := range data["changes"].([]any) {
			changes = append(changes, c.(string))
		}
		got = append(got, event{key: task["key"].(string), changes: strings.Join(changes, ","), archived: task["archived"].(bool), labels: len(task["labels"].([]any))})
	}
	want := map[event]bool{
		{key: child.Key, changes: "labels", labels: 1}:                   true,
		{key: epic.Key, changes: "archived", archived: true}:             true,
		{key: child.Key, changes: "archived", archived: true, labels: 1}: true,
	}
	for _, g := range got {
		if !want[g] {
			t.Errorf("unexpected task.updated %+v", g)
		}
		delete(want, g)
	}
	if len(want) != 0 {
		t.Fatalf("missing task.updated %+v; got %+v", want, got)
	}
}

func TestWebhooksHideAParentTheOwnerCantSee(t *testing.T) {
	w := hookedWorld(t)
	recv := newReceiver(t)
	_, err := w.tr.InstallApp(w.as("olle"), tracker.AppManifest{
		ID: "ci", Name: "CI", Role: "tracker-viewer", Projects: []string{"BE"}, WebhookURL: recv.URL, Events: []string{"task.*"},
	})
	w.must(err)
	secret := w.create("olle", tracker.NewTask{ProjectID: w.sec.ID, TypeID: "epic", Title: "Secret epic"})
	child := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "Child", ParentID: secret.ID})
	// anna can't see the parent either: her edit must not look like a
	// parent change.
	_, err = w.tr.Update(w.as("anna"), child.Key, tracker.Patch{Title: new("Child, renamed")})
	w.must(err)
	for _, d := range recv.wait(t, 2) {
		data := d["data"].(map[string]any)
		task := data["task"].(map[string]any)
		if _, ok := task["parentId"]; ok || task["parentHidden"] != true {
			t.Errorf("%s: parentId %v parentHidden %v", d["type"], task["parentId"], task["parentHidden"])
		}
		if d["type"] == "task.updated" && fmt.Sprint(data["changes"]) != "[title]" {
			t.Errorf("changes %v", data["changes"])
		}
	}
}

func TestAppWebhooks(t *testing.T) {
	w := hookedWorld(t)
	recv := newReceiver(t)
	got, err := w.tr.InstallApp(w.as("olle"), tracker.AppManifest{
		ID: "ci", Name: "CI", Role: "tracker-viewer", Projects: []string{"BE"}, WebhookURL: recv.URL, Events: []string{"task.*", "comment.created"},
	})
	w.must(err)
	if got.Secret == "" || got.App.Webhook == nil || !got.App.Webhook.Enabled {
		t.Fatalf("webhook %+v", got)
	}
	task := w.create("anna", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "Hooked"})
	w.create("anna", tracker.NewTask{ProjectID: w.fe.ID, TypeID: "task", Title: "Not for CI"})
	_, err = w.tr.Update(w.as("anna"), task.ID, tracker.Patch{StatusID: new("in-progress"), Title: new("Hooked up")})
	w.must(err)
	_, err = w.tr.AddComment(w.as("bert"), task.Key, tracker.NewComment{Body: "Looks good"})
	w.must(err)

	byType := map[string]map[string]any{}
	for _, d := range recv.wait(t, 3) {
		byType[d["type"].(string)] = d["data"].(map[string]any)
	}
	time.Sleep(100 * time.Millisecond)
	if n := len(recv.wait(t, 3)); n != 3 {
		t.Fatalf("%d deliveries (FE leaked?)", n)
	}
	created := byType["task.created"]["task"].(map[string]any)
	if created["key"] != "BE-1" || created["title"] != "Hooked" || byType["task.created"]["actor"] != "user:anna" {
		t.Fatalf("created %+v", byType["task.created"])
	}
	upd := byType["task.updated"]
	if upd["task"].(map[string]any)["statusId"] != "in-progress" || len(upd["changes"].([]any)) != 2 {
		t.Fatalf("updated %+v", upd)
	}
	attempts, err := w.tr.AppAttempts(w.as("olle"), "ci")
	w.must(err)
	if len(attempts) != 3 || attempts[0].Status == "" {
		t.Fatalf("attempts %+v", attempts)
	}
	if _, err := w.tr.AppAttempts(w.as("anna"), "ci"); !errors.Is(err, tracker.ErrForbidden) {
		t.Fatalf("member reads attempts: %v", err)
	}
	w.must(w.tr.RedeliverApp(w.as("olle"), "ci", attempts[0].DeliveryID))
	recv.wait(t, 4)
	if err := w.tr.RedeliverApp(w.as("olle"), "ci", "msg_nope"); !errors.Is(err, tracker.ErrNotFound) {
		t.Fatalf("unknown delivery: %v", err)
	}
	c := byType["comment.created"]
	if c["comment"].(map[string]any)["body"] != "Looks good" || c["task"].(map[string]any)["key"] != "BE-1" {
		t.Fatalf("comment %+v", c)
	}
}
