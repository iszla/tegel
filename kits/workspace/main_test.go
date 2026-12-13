package main

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/mcp/mcptest"
	"github.com/iszla/tegel/modules/tenant"
	"github.com/iszla/tegel/tegeltest"
)

func serve(t *testing.T, env ...string) *tegeltest.Server {
	t.Helper()
	app := tegeltest.New(t, tegeltest.WithEnv(append(env, "TEGEL_DB_PATH="+filepath.Join(t.TempDir(), "test.db"))...))
	// Stands in for a session: the tests choose who asks.
	app.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if u := r.Header.Get("Test-User"); u != "" {
				r = r.WithContext(auth.WithPrincipal(r.Context(), &auth.Principal{Subject: u, Roles: strings.Fields(r.Header.Get("Test-Roles"))}))
			}
			next.ServeHTTP(w, r)
		})
	})
	wire(app, fstest.MapFS{"index.html": {Data: []byte("<div id=root></div>")}})
	return tegeltest.Start(t, app)
}

func TestServiceRuns(t *testing.T) {
	srv := serve(t)
	if res := srv.GetManagement("/health/ready"); res.Status != http.StatusOK {
		t.Fatalf("ready: %d %s", res.Status, res.Body)
	}
	if res := srv.Get("/app/settings"); res.Status != http.StatusOK || !strings.Contains(res.Body, "root") {
		t.Fatalf("page: %d %s", res.Status, res.Body)
	}
	if res := srv.Get("/api/workspace/signin"); res.Status != http.StatusOK {
		t.Fatalf("how to sign in: %d %s", res.Status, res.Body)
	}
	if res := srv.Get("/api/workspace/me"); res.Status != http.StatusUnauthorized {
		t.Fatalf("me without a session: %d", res.Status)
	}
}

// The first admin to come becomes the owner and sees what the screens need.
func TestMeOverHTTP(t *testing.T) {
	srv := serve(t)
	do := func(method, path, body string, want int) string {
		t.Helper()
		req := srv.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Test-User", "olle")
		req.Header.Set("Test-Roles", "admin")
		req.Header.Set("Accept-Language", "sv-SE")
		req.Header.Set("Content-Type", "application/json")
		res := srv.Do(req)
		if res.Status != want {
			t.Fatalf("%s %s: %d %s", method, path, res.Status, res.Body)
		}
		return res.Body
	}
	var me struct {
		Language    string
		Languages   []string
		Permissions []string
		Company     struct{ ID, Name, Base string }
		Companies   []struct{ ID string }
	}
	if err := json.Unmarshal([]byte(do("GET", "/api/workspace/me", "", 200)), &me); err != nil {
		t.Fatal(err)
	}
	if me.Language != "sv" || !slices.Equal(me.Languages, []string{"en", "sv"}) || !slices.Contains(me.Permissions, "workspace.admin") || len(me.Companies) != 1 {
		t.Fatalf("%+v", me)
	}
	// A refusal is for the person to read, so it is in their language.
	if body := do("DELETE", "/api/workspace/members/olle", "", 409); !strings.Contains(body, `"detail":"Företaget måste ha minst en ägare."`) {
		t.Fatal(body)
	}
	do("PUT", "/api/workspace/company", `{"name":"Acme","language":"en"}`, 204)
	do("PUT", "/api/workspace/company", `{"name":"Acme","language":"xx"}`, 422)
	if body := do("GET", "/api/workspace/me", "", 200); !strings.Contains(body, `"name":"Acme"`) || !strings.Contains(body, `"language":"en"`) {
		t.Fatal(body)
	}
	if body := do("GET", "/api/workspace/search?q=abc", "", 200); strings.TrimSpace(body) != "[]" {
		t.Fatalf("search: %s", body)
	}
}

// People choose which notifications they get.
func TestNotificationChoices(t *testing.T) {
	srv := serve(t)
	do := func(method, path, body string, want int) string {
		t.Helper()
		req := srv.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Test-User", "olle")
		req.Header.Set("Test-Roles", "admin")
		req.Header.Set("Content-Type", "application/json")
		res := srv.Do(req)
		if res.Status != want {
			t.Fatalf("%s %s: %d %s", method, path, res.Status, res.Body)
		}
		return res.Body
	}
	const kind = "workspace.automation_message"
	type choice struct {
		ID string
		On bool
	}
	on := func() bool {
		var kinds []choice
		if err := json.Unmarshal([]byte(do("GET", "/api/workspace/inbox/kinds", "", 200)), &kinds); err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(kinds, func(k choice) bool { return k.ID == kind })
		if i < 0 {
			t.Fatalf("%s isn't among %+v", kind, kinds)
		}
		return kinds[i].On
	}
	if !on() {
		t.Fatal("off from the start")
	}
	do("PUT", "/api/workspace/inbox/kinds/"+kind, `{"on":false}`, 204)
	if on() {
		t.Fatal("still on")
	}
	do("PUT", "/api/workspace/inbox/kinds/nope", `{"on":false}`, 422)
	do("POST", "/api/workspace/inbox/nope/read", "", 404)
}

func TestTenantPaths(t *testing.T) {
	srv := serve(t, "TEGEL_TENANT_MODE="+tenant.Path, "TEGEL_TENANT_TENANTS=acme,beta")
	if res := srv.Get("/acme/app/settings"); res.Status != http.StatusOK || !strings.Contains(res.Body, "root") {
		t.Fatalf("page: %d", res.Status)
	}
	if res := srv.Get("/acme/api/workspace/me"); res.Status != http.StatusUnauthorized {
		t.Fatalf("me without a session: %d", res.Status)
	}
	req := srv.NewRequest(http.MethodGet, "/beta/api/workspace/me", nil)
	req.Header.Set("Test-User", "stranger")
	if res := srv.Do(req); res.Status != http.StatusForbidden {
		t.Fatalf("somebody who isn't a member: %d", res.Status)
	}
}

// Olle connects an assistant, which sees the company with Olle's eyes.
func TestAssistants(t *testing.T) {
	srv := serve(t, "TEGEL_TENANT_MODE=path", "TEGEL_TENANT_TENANTS=lindo,other", "TEGEL_AUTHZ_BOOTSTRAP_TENANTS=lindo")
	do := func(method, path, body string, want int) string {
		t.Helper()
		req := srv.NewRequest(method, "/lindo/api/workspace"+path, strings.NewReader(body))
		req.Header.Set("Test-User", "olle")
		req.Header.Set("Test-Roles", "admin")
		req.Header.Set("Content-Type", "application/json")
		res := srv.Do(req)
		if res.Status != want {
			t.Fatalf("%s %s: %d %s", method, path, res.Status, res.Body)
		}
		return res.Body
	}
	if me := do("GET", "/me", "", 200); !strings.Contains(me, `"assists":true`) {
		t.Fatal(me)
	}
	do("PUT", "/company", `{"name":"Lindö Fönster","language":"sv"}`, 204)
	do("POST", "/assistants", `{"name":" ","writes":false,"days":0}`, 422)
	var made struct{ Key string }
	if err := json.Unmarshal([]byte(do("POST", "/assistants", `{"name":"Claude","writes":false,"days":90}`, 200)), &made); err != nil {
		t.Fatal(err)
	}
	a, err := mcptest.Connect(t, srv, "/lindo", made.Key)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(a.Instructions(), "workspace_about") {
		t.Fatal(a.Instructions())
	}
	var about struct {
		Company, Language, URL string
		You                    struct{ ID, Role string }
		Members                []struct{ ID string }
	}
	a.Call("workspace_about", nil, &about)
	if about.Company != "Lindö Fönster" || about.Language != "sv" || about.You.ID != "olle" || about.You.Role != "owner" || len(about.Members) != 1 || !strings.HasPrefix(about.URL, "http://") || !strings.HasSuffix(about.URL, "/lindo/app") {
		t.Fatalf("%+v", about)
	}
	if got := a.Call("workspace_search", map[string]any{"text": "xyz"}, nil); got != "[]" {
		t.Fatal(got)
	}

	var list []struct {
		ID, Name, Used, Expires string
		Writes                  bool
	}
	if err := json.Unmarshal([]byte(do("GET", "/assistants", "", 200)), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Name != "Claude" || list[0].Writes || list[0].Used == "" || list[0].Expires == "" {
		t.Fatalf("%+v", list)
	}
	do("DELETE", "/assistants/"+list[0].ID, "", 204)
	do("DELETE", "/assistants/"+list[0].ID, "", 404)
	if _, err := a.Try("workspace_about", nil); err == nil {
		t.Fatal("the key still works")
	}
}
