package workspace_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/kits/customers/internal/workspace"
	"github.com/iszla/tegel/kits/customers/migrations"
	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/automations"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/i18n"
	"github.com/iszla/tegel/modules/inbox"
	"github.com/iszla/tegel/modules/jobs"
	"github.com/iszla/tegel/modules/live"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/openapi"
	"github.com/iszla/tegel/modules/tenant"
	"github.com/iszla/tegel/modules/tenant/tenanttest"
	"github.com/iszla/tegel/tegeltest"
)

// cakes is a kit with one sort of record, which people bake.
type cakes struct {
	ws *workspace.Workspace
	mu sync.Mutex
	// baker by company and name of the cake
	baker map[string]string
}

func (k *cakes) set(ctx context.Context, name, baker string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.baker[tenant.From(ctx)+name] = baker
}

func (k *cakes) get(ctx context.Context, name string) (string, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	b, ok := k.baker[tenant.From(ctx)+name]
	return b, ok
}

func (k *cakes) automation() workspace.Automation {
	return workspace.Automation{
		Subjects: []automations.Subject{{
			ID: "cake", Label: "cakes.cake",
			Fields: []automations.Field{
				{ID: "name", Label: "cakes.name", Kind: automations.Text},
				{ID: "baker", Label: "cakes.baker", Ref: "cakes.whoever", Kind: automations.Person},
			},
			Load: func(ctx context.Context, id string) (automations.Values, error) {
				if err := k.ws.Can(ctx, "cakes.view"); err != nil {
					return nil, err
				}
				b, ok := k.get(ctx, id)
				if !ok {
					return nil, nil
				}
				return automations.Values{"name": id, "baker": b}, nil
			},
		}},
		Events: []automations.EventType{{ID: "cake.baked", Label: "cakes.baked", Subject: "cake", Perm: "cakes.view"}},
		Actions: []automations.ActionType{{ID: "cake.eat", Label: "cakes.eat", Params: []automations.Field{{ID: "with", Label: "cakes.with", Kind: automations.Choice, Options: func(ctx context.Context) ([]automations.Item, error) {
			return []automations.Item{{ID: "cream", Name: k.ws.Texts.For(ctx).T("cakes.cream")}}, nil
		}}}, Run: func(context.Context, automations.Call) error {
			return workspace.Refuse(workspace.ErrConflict, "cakes.full", "Name", "Olle")
		}}},
		Records: map[string]func(context.Context, []string) (map[string]workspace.Hit, error){"cake": func(ctx context.Context, ids []string) (map[string]workspace.Hit, error) {
			out := map[string]workspace.Hit{}
			for _, id := range ids {
				if _, ok := k.get(ctx, id); ok {
					out[id] = workspace.Hit{Title: "Cake " + id, Path: "cakes/" + id}
				}
			}
			return out, k.ws.Can(ctx, "cakes.view")
		}},
		Ideas: []workspace.Idea{{Name: "cakes.idea", About: "cakes.about", Rule: func(_ context.Context, t *i18n.Printer) (automations.Rule, error) {
			return automations.Rule{Event: "cake.baked", Actions: []automations.Action{{Type: "workspace.notify", Params: map[string]string{"who": "{baker}", "message": t.T("cakes.eat")}}}}, nil
		}}},
	}
}

const cakeTexts = `cakes.cake: Cake
cakes.name: Name
cakes.baker: Baker
cakes.whoever: Whoever baked it
cakes.baked: A cake is baked
cakes.eat: Eat the cake
cakes.with: With
cakes.cream: Cream
cakes.full: "{{.Name}} is full."
cakes.idea: Tell the baker
cakes.about: When a cake is ready
`

type bakery struct {
	t     testing.TB
	srv   *tegeltest.Server
	ws    *workspace.Workspace
	db    *db.DB
	cakes *cakes
}

func openBakery(t testing.TB, app *core.App, d *db.DB) *bakery {
	t.Helper()
	migrate.New(app, d, migrations.FS)
	tenants := tenant.New(app)
	app.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if u := r.Header.Get("Test-User"); u != "" {
				r = r.WithContext(auth.WithPrincipal(r.Context(), &auth.Principal{Subject: u}))
			}
			next.ServeHTTP(w, r)
		})
	})
	az := authz.New(app, d)
	lv := live.New(app, d, live.Grants(az))
	ib := inbox.New(app, d, az, inbox.WithLive(lv))
	api := openapi.New(app)
	rules := automations.New(app, d, jobs.New(app, jobs.WithTenant(tenant.Lookup, tenant.With)), az, automations.WithQueueOptions(jobs.PollInterval(5*time.Millisecond)))
	tr := i18n.New(app, fstest.MapFS{"en.yaml": {Data: []byte(cakeTexts)}, "sv.yaml": {Data: []byte("cakes.eat: Ät tårtan\ncakes.full: \"{{.Name}} är mätt.\"\n")}})
	b := &bakery{t: t, db: d, ws: workspace.New(app, workspace.Deps{
		DB: d, Authz: az, Tenants: tenants, Texts: tr, API: api, Inbox: ib, Live: lv, Rules: rules,
		People: people{"olle": "Olle", "anna": "Anna", "bert": "Bert"},
	})}
	b.cakes = &cakes{ws: b.ws, baker: map[string]string{}}
	b.ws.Allow(workspace.Staff, "cakes.view")
	b.ws.Automate(b.cakes.automation())
	b.srv = tegeltest.Start(t, app)
	for _, company := range []string{tenanttest.TenantA, tenanttest.TenantB} {
		ctx := tenant.With(context.Background(), company)
		must(t, az.AddMember(ctx, "olle"))
		must(t, az.Grant(ctx, "user:olle", authz.Owner, authz.All))
		olle := as(company, "olle")
		must(t, b.ws.Enter(olle))
		must(t, b.ws.SetMember(olle, "anna", workspace.Staff))
	}
	return b
}

func startBakery(t testing.TB) *bakery {
	t.Helper()
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_PATH="+filepath.Join(t.TempDir(), "test.db"), "TEGEL_TENANT_MODE=path", "TEGEL_TENANT_TENANTS="+tenanttest.TenantA+","+tenanttest.TenantB))
	return openBakery(t, app, sqlite.New(app))
}

// call asks the API of a company as a user, and returns the answer's JSON.
func (b *bakery) call(company, user, method, path string, body any, want int) any {
	b.t.Helper()
	send, err := json.Marshal(body)
	must(b.t, err)
	req := b.srv.NewRequest(method, "/"+company+"/api/workspace"+path, strings.NewReader(string(send)))
	req.Header.Set("Test-User", user)
	req.Header.Set("Content-Type", "application/json")
	res := b.srv.Do(req)
	if res.Status != want {
		b.t.Fatalf("%s %s as %s: %d %s", method, path, user, res.Status, res.Body)
	}
	var out any
	if res.Body != "" {
		must(b.t, json.Unmarshal([]byte(res.Body), &out))
	}
	return out
}

// at follows a path such as "0.latest.status" in JSON.
func at(v any, path string) any {
	for p := range strings.SplitSeq(path, ".") {
		switch x := v.(type) {
		case map[string]any:
			v = x[p]
		case []any:
			i := int(p[0] - '0')
			if i >= len(x) {
				return nil
			}
			v = x[i]
		default:
			return nil
		}
	}
	return v
}

func (b *bakery) bake(company, name, baker string) {
	b.t.Helper()
	ctx := as(company, "anna")
	b.cakes.set(ctx, name, baker)
	must(b.t, b.db.Tx(ctx, func(tx *sql.Tx) error {
		return b.ws.Raise(ctx, tx, automations.Event{Type: "cake.baked", Record: name, Scope: authz.All, Values: automations.Values{"name": name, "baker": baker}})
	}))
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if len(b.call(company, "olle", http.MethodGet, "/automation-runs?status=waiting", nil, 200).([]any)) == 0 {
			return
		}
	}
	b.t.Fatal("still waiting")
}

type obj = map[string]any

func rule(name string, params obj) obj {
	return obj{"name": name, "event": "cake.baked", "conditions": []any{}, "waitMs": 0, "enabled": true, "version": 0, "actions": []any{obj{"type": "cake.eat", "params": params}}}
}

func (b *bakery) expect(v any, want obj) {
	b.t.Helper()
	for path, x := range want {
		if got := at(v, path); got != x {
			b.t.Errorf("%s: got %v, want %v", path, got, x)
		}
	}
}

const a, bb = tenanttest.TenantA, tenanttest.TenantB

func (b *bakery) everything() {
	t := b.t
	form := b.call(a, "olle", http.MethodGet, "/automation-form", nil, 200)
	b.expect(form, obj{
		"subjects.0.label": "Cake", "subjects.0.fields.1.ref": "Whoever baked it", "subjects.0.fields.0.ref": "Name", "events.0.label": "A cake is baked",
		"actions.0.label": "Notify somebody", "actions.1.params.0.options.0.name": "Cream", "ideas.0.name": "Tell the baker", "ideas.0.rule.actions.0.params.message": "Eat the cake", "ideas.0.rule.enabled": true,
	})

	// An idea is saved as it is, and the baker told.
	saved := b.call(a, "olle", http.MethodPost, "/automations", at(form, "ideas.0.rule"), 200)
	b.expect(saved, obj{"name": "Tell the baker", "owner": "Olle", "version": 1.0, "latest": nil})
	id := saved.(obj)["id"].(string)
	b.bake(a, "Sacher", "anna")
	b.expect(b.call(a, "anna", http.MethodGet, "/inbox", nil, 200), obj{"unread": 1.0, "notices.0.title": "Eat the cake", "notices.0.text": "Tell the baker", "notices.0.path": "cakes/Sacher", "notices.0.kind": "workspace.automation_message"})
	b.expect(b.call(a, "olle", http.MethodGet, "/automation-runs?rule="+id, nil, 200), obj{"0.record": "Cake Sacher", "0.path": "cakes/Sacher", "0.status": "done", "0.did.0": "Notify somebody"})
	b.expect(b.call(a, "olle", http.MethodGet, "/automations", nil, 200), obj{"0.latest.status": "done", "0.paused": ""})

	// Changed to something that is refused: the owner hears why, in their
	// language.
	must(t, b.ws.SetChoices(as(a, "olle"), workspace.Choices{Language: "sv"}))
	change := rule("Eat", obj{"with": "cream"})
	change["version"] = 1
	b.call(a, "olle", http.MethodPut, "/automations/"+id, change, 200)
	b.bake(a, "Napoleon", "")
	b.expect(b.call(a, "olle", http.MethodGet, "/automation-runs?status=failed", nil, 200), obj{"0.record": "Cake Napoleon", "0.action": "Ät tårtan", "0.message": "Olle är mätt.", "0.reason": "refused"})
	b.expect(b.call(a, "olle", http.MethodGet, "/inbox", nil, 200), obj{"unread": 1.0, "notices.0.title": "Eat", "notices.0.text": "Olle är mätt.", "notices.0.path": "settings/automations/" + id})

	b.call(a, "olle", http.MethodPut, "/automations/"+id+"/enabled", obj{"enabled": false}, 204)
	b.expect(b.call(a, "olle", http.MethodGet, "/automations/"+id, nil, 200), obj{"enabled": false, "paused": "manual"})
	b.call(a, "olle", http.MethodDelete, "/automations/"+id, nil, 204)
	b.call(a, "olle", http.MethodDelete, "/automations/"+id, nil, 404)
	// Its message can't be put together any more.
	b.expect(b.call(a, "anna", http.MethodGet, "/inbox", nil, 200), obj{"notices.0.title": ""})
}

func TestAutomations(t *testing.T) { startBakery(t).everything() }

func TestAutomationsAreForAdminsOfTheCompany(t *testing.T) {
	b := startBakery(t)
	id := b.call(a, "olle", http.MethodPost, "/automations", rule("R", obj{}), 200).(obj)["id"].(string)
	b.bake(a, "Sacher", "anna")
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/automation-form", nil},
		{http.MethodGet, "/automations", nil},
		{http.MethodGet, "/automation-runs", nil},
		{http.MethodGet, "/automations/" + id, nil},
		{http.MethodPost, "/automations", rule("R", obj{})},
		{http.MethodPut, "/automations/" + id, rule("R", obj{})},
		{http.MethodPut, "/automations/" + id + "/enabled", obj{"enabled": false}},
		{http.MethodDelete, "/automations/" + id, nil},
	} {
		b.call(a, "anna", c.method, c.path, c.body, http.StatusForbidden)
		if strings.Contains(c.path, id) {
			b.call(bb, "olle", c.method, c.path, c.body, http.StatusNotFound)
		}
	}
	for _, path := range []string{"/automations", "/automation-runs"} {
		if got := b.call(bb, "olle", http.MethodGet, path, nil, 200).([]any); len(got) != 0 {
			t.Errorf("%s of another company: %v", path, got)
		}
	}
	b.expect(b.call(a, "olle", http.MethodGet, "/me", nil, 200), obj{"automates": true})
	b.expect(b.call(a, "anna", http.MethodGet, "/me", nil, 200), obj{"automates": false})
}

func TestWhatIsWrongWithAnAutomation(t *testing.T) {
	b := startBakery(t)
	for want, change := range map[string]func(r obj){
		"Give the automation a name.":   func(r obj) { r["name"] = " " },
		"Choose when it should run.":    func(r obj) { r["event"] = "" },
		"It can wait at most 366 days.": func(r obj) { r["waitMs"] = int64(1) << 60 },
		"Condition 2 isn't complete.": func(r obj) {
			r["conditions"] = []any{obj{"field": "name", "op": "empty", "value": ""}, obj{"field": "name", "op": "is", "value": ""}}
		},
		"Choose 1 to 10 things to do.":      func(r obj) { r["actions"] = []any{} },
		"Choose what to do in number 1.":    func(r obj) { r["actions"] = []any{obj{"type": "", "params": obj{}}} },
		"Notify somebody: check “Message”.": func(r obj) { r["actions"] = []any{obj{"type": "workspace.notify", "params": obj{"who": "olle"}}} },
	} {
		r := rule("R", obj{})
		change(r)
		b.expect(b.call(a, "olle", http.MethodPost, "/automations", r, 422), obj{"detail": want})
	}
	id := b.call(a, "olle", http.MethodPost, "/automations", rule("R", obj{}), 200).(obj)["id"].(string)
	b.expect(b.call(a, "olle", http.MethodPut, "/automations/"+id, rule("R", obj{}), 409), obj{"detail": "Somebody else changed this automation. Reload the page and try again."})
}
