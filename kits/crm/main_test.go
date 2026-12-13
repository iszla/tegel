package main

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/keyring"
	"github.com/iszla/tegel/tegeltest"
)

func serve(t *testing.T, env ...string) *tegeltest.Server {
	t.Helper()
	key, err := keyring.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	app := tegeltest.New(t, tegeltest.WithEnv(append(env, "TEGEL_DB_PATH="+filepath.Join(dir, "test.db"), "TEGEL_STORAGE_ROOT="+filepath.Join(dir, "data"), "TEGEL_KEYRING_KEYS=k1="+key)...))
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

// TestOverHTTP goes through the API as the screens use it.
func TestOverHTTP(t *testing.T) {
	srv := serve(t)
	send := func(method, path, kind string, body io.Reader, want int) tegeltest.Response {
		t.Helper()
		req := srv.NewRequest(method, path, body)
		req.Header.Set("Test-User", "olle")
		req.Header.Set("Test-Roles", "admin")
		req.Header.Set("Accept-Language", "sv-SE")
		req.Header.Set("Content-Type", kind)
		res := srv.Do(req)
		if res.Status != want {
			t.Fatalf("%s %s: %d %s", method, path, res.Status, res.Body)
		}
		return res
	}
	do := func(method, path, body string, want int) string {
		t.Helper()
		return send(method, path, "application/json", strings.NewReader(body), want).Body
	}
	has := func(body string, wants ...string) {
		t.Helper()
		for _, w := range wants {
			if !strings.Contains(body, w) {
				t.Fatalf("no %s in %s", w, body)
			}
		}
	}
	id := func(body string) string {
		t.Helper()
		var made struct{ ID string }
		if err := json.Unmarshal([]byte(body), &made); err != nil || made.ID == "" {
			t.Fatalf("%s %v", body, err)
		}
		return made.ID
	}
	for _, path := range []string{"/api/crm/board", "/api/crm/files/x"} {
		if res := srv.Get(path); res.Status != http.StatusUnauthorized {
			t.Fatalf("%s without a session: %d", path, res.Status)
		}
	}
	if res := srv.Do(srv.NewRequest("POST", "/api/crm/files", strings.NewReader("x"))); res.Status != http.StatusUnauthorized {
		t.Fatalf("upload without a session: %d", res.Status)
	}
	cust := id(do("POST", "/api/customers", `{"kind":"company","name":"Acme","number":"","vatNumber":"","email":"","phone":"","website":"","address":"","postcode":"","city":"","country":"","language":"","owner":"","tags":[],"values":{}}`, 200))
	var setup struct{ Stages []struct{ ID string } }
	if err := json.Unmarshal([]byte(do("GET", "/api/crm/setup", "", 200)), &setup); err != nil || len(setup.Stages) != 4 {
		t.Fatalf("%+v %v", setup, err)
	}

	const fields = `"name":"Tak","value":1234500,"currency":"","closes":"2099-01-31","owner":""`
	deal := id(do("POST", "/api/crm/deals", `{`+fields+`,"customer":"`+cust+`"}`, 200))
	do("PUT", "/api/crm/deals/"+deal, `{`+strings.Replace(fields, "Tak", "Nytt tak", 1)+`,"version":1}`, 204)
	has(do("PUT", "/api/crm/deals/"+deal, `{`+fields+`,"version":1}`, 409), "Någon annan")
	do("POST", "/api/crm/deals/"+deal+"/move", `{"status":"open","stage":"`+setup.Stages[2].ID+`"}`, 204)
	fol := id(do("POST", "/api/crm/followups", `{"deal":"`+deal+`","what":"Ring","due":"2020-01-01"}`, 200))
	has(do("GET", "/api/crm/followups/due", "", 200), `"count":1`)
	has(do("GET", "/api/crm/board?owner=olle", "", 200), `"name":"Nytt tak"`, `"value":1234500`, `"what":"Ring"`, `"customerName":"Acme"`)
	has(do("GET", "/api/crm/deals?status=open&q=tak&closesBy=2099-12-31", "", 200), `"total":1`)
	has(do("GET", "/api/crm/deals?status=won", "", 200), `"total":0`)
	do("PUT", "/api/crm/followups/"+fol, `{"what":"Ring igen","due":"2020-01-02"}`, 204)
	do("POST", "/api/crm/followups/"+fol+"/done", `{"done":true}`, 204)
	has(do("GET", "/api/crm/followups?done=true&deal="+deal, "", 200), "Ring igen", `"done":"`)
	do("DELETE", "/api/crm/followups/"+fol, "", 204)

	note := id(do("POST", "/api/crm/entries", `{"deal":"`+deal+`","kind":"note","text":"Hej"}`, 200))
	do("PUT", "/api/crm/entries/"+note, `{"text":"Hej hej"}`, 204)
	upload := func(name, content string, want int) {
		t.Helper()
		var b bytes.Buffer
		w := multipart.NewWriter(&b)
		_ = w.WriteField("customer", cust)
		_ = w.WriteField("text", "Ritning")
		f, _ := w.CreateFormFile("file", name)
		_, _ = io.WriteString(f, content)
		_ = w.Close()
		send("POST", "/api/crm/files", w.FormDataContentType(), &b, want)
	}
	upload("x.html", "<script>alert(1)</script>", 204)
	upload("big.bin", strings.Repeat("x", 26<<20), 413)
	var page struct {
		Entries []struct {
			Kind  string
			Files []struct{ ID string }
		}
	}
	if err := json.Unmarshal([]byte(do("GET", "/api/crm/entries?written=true&customer="+cust, "", 200)), &page); err != nil || len(page.Entries) != 2 {
		t.Fatalf("%+v %v", page, err)
	}
	// Both can be from the same millisecond, so either may be first.
	var file string
	for _, e := range page.Entries {
		if e.Kind == "file" && len(e.Files) == 1 {
			file = e.Files[0].ID
		}
	}
	res := send("GET", "/api/crm/files/"+file, "", nil, 200)
	if ct, cd := res.Header.Get("Content-Type"), res.Header.Get("Content-Disposition"); ct != "application/octet-stream" || !strings.HasPrefix(cd, "attachment") || res.Body != "<script>alert(1)</script>" {
		t.Fatalf("a page would run here: %s %s", ct, cd)
	}
	do("GET", "/api/crm/files/fil_nope", "", 404)
	do("DELETE", "/api/crm/entries/"+note, "", 204)

	has(do("POST", "/api/crm/email", `{"customer":"`+cust+`","to":"a@x.example","subject":"Hej","text":"Hej"}`, 409), "inte konfigurerat")
	has(do("GET", "/api/crm/templates", "", 200), "Tack för mötet", `"subject"`)
	has(do("PUT", "/api/crm/stages", `[{"id":"","name":"Ny","probability":5}]`, 409), "Offert skickad")
	do("POST", "/api/crm/deals/"+deal+"/move", `{"status":"lost","reason":"price"}`, 204)
	has(do("GET", "/api/crm/report", "", 200), `"reason":"price"`, `"months":[`)
	has(do("GET", "/api/crm/customers?ids="+cust+"&ids=cus_x", "", 200), `"customer":"cus_x"`)
	has(do("POST", "/api/crm/webhooks", `{"url":"https://x.example/hook","events":["deal.*"]}`, 200), `"secret":"`)
	has(do("GET", "/api/crm/webhooks", "", 200), `"events":["deal.*"]`)
	has(do("GET", "/api/workspace/search?q=tak", "", 200), `"kind":"deal"`)
	has(do("GET", "/api/workspace/inbox", "", 200), `"notices":[]`)

	// The ideas can be saved as they are, but for the template.
	var templates []struct{ ID string }
	if err := json.Unmarshal([]byte(do("GET", "/api/crm/templates", "", 200)), &templates); err != nil {
		t.Fatal(err)
	}
	var form struct {
		Ideas []struct{ Rule json.RawMessage }
	}
	if err := json.Unmarshal([]byte(do("GET", "/api/workspace/automation-form", "", 200)), &form); err != nil || len(form.Ideas) != 4 {
		t.Fatalf("%+v %v", form, err)
	}
	for _, idea := range form.Ideas {
		rule := string(idea.Rule)
		if strings.Contains(rule, `"template":""`) {
			do("POST", "/api/workspace/automations", rule, 422)
			rule = strings.Replace(rule, `"template":""`, `"template":"`+templates[0].ID+`"`, 1)
		}
		do("POST", "/api/workspace/automations", rule, 200)
	}
	has(do("GET", "/api/workspace/automations", "", 200), "Följ upp offerter", `"value":"`+setup.Stages[2].ID+`"`, "Ring {customer} om offerten")

	do("DELETE", "/api/crm/deals/"+deal, "", 204)
	do("GET", "/api/crm/deals/"+deal, "", 404)
}
