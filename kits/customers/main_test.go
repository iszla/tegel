package main

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/iszla/tegel/modules/auth"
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

// TestOverHTTP goes through the API as the screens use it.
func TestOverHTTP(t *testing.T) {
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
	if res := srv.Get("/api/customers"); res.Status != http.StatusUnauthorized {
		t.Fatalf("list without a session: %d", res.Status)
	}
	const fields = `"kind":"company","name":"Acme","number":"556016-0680","vatNumber":"","email":"a@acme.example","phone":"","website":"","address":"","postcode":"","city":"Uppsala","country":"","language":"","owner":"","tags":["vip"],"values":{}`
	var made struct{ ID string }
	if err := json.Unmarshal([]byte(do("POST", "/api/customers", `{`+fields+`,"contacts":[{"name":"Ali","title":"","email":"","phone":""}]}`, 200)), &made); err != nil {
		t.Fatal(err)
	}
	if body := do("GET", "/api/customers/"+made.ID, "", 200); !strings.Contains(body, `"name":"Acme"`) || !strings.Contains(body, `"name":"Ali"`) {
		t.Fatal(body)
	}
	do("PUT", "/api/customers/"+made.ID, `{`+strings.Replace(fields, "Acme", "Acme 2", 1)+`,"version":1}`, 204)
	if body := do("PUT", "/api/customers/"+made.ID, `{`+fields+`,"version":1}`, 409); !strings.Contains(body, "Någon annan") {
		t.Fatal(body)
	}
	if body := do("POST", "/api/customers", `{`+strings.Replace(fields, "0680", "0681", 1)+`}`, 422); !strings.Contains(body, "Organisationsnumret stämmer inte") {
		t.Fatal(body)
	}
	for q, want := range map[string]string{"q=acme&kind=company&tag=vip": `"total":1`, "kind=person": `"total":0`, "archived=true": `"total":0`} {
		if body := do("GET", "/api/customers?"+q, "", 200); !strings.Contains(body, want) {
			t.Errorf("%s: %s", q, body)
		}
	}
	if body := do("GET", "/api/customers/export?q=acme", "", 200); !strings.Contains(body, "Kontaktperson;") || !strings.Contains(body, "Acme 2;") {
		t.Fatal(body)
	}
	if body := do("GET", "/api/customers/export?q=nobody", "", 200); strings.Contains(body, "Acme") {
		t.Fatal(body)
	}
	// Larger than a usual request, as a real file is.
	file := "Namn\\n" + strings.Repeat("En kund med ett ganska långt namn AB\\n", 50_000)
	do("POST", "/api/customers/import/columns", `{"file":"`+file+`"}`, 422) // read, and refused for its rows
	if body := do("GET", "/api/workspace/search?q=ali", "", 200); !strings.Contains(body, `"kind":"contact"`) {
		t.Fatal(body)
	}
	if body := do("GET", "/api/customers/"+made.ID+"/about", "", 200); !strings.Contains(body, `"customer"`) {
		t.Fatal(body)
	}
	do("DELETE", "/api/customers/"+made.ID, "", 204)
	do("GET", "/api/customers/"+made.ID, "", 404)
}
