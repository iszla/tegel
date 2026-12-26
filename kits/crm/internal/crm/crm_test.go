package crm_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/kits/crm/internal/crm"
	"github.com/iszla/tegel/kits/crm/internal/customers"
	"github.com/iszla/tegel/kits/crm/internal/workspace"
	"github.com/iszla/tegel/kits/crm/locales"
	"github.com/iszla/tegel/kits/crm/migrations"
	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/automations"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/i18n"
	"github.com/iszla/tegel/modules/inbox"
	"github.com/iszla/tegel/modules/jobs"
	"github.com/iszla/tegel/modules/keyring"
	"github.com/iszla/tegel/modules/live"
	"github.com/iszla/tegel/modules/mail"
	"github.com/iszla/tegel/modules/mail/mailtest"
	"github.com/iszla/tegel/modules/mcp"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/storage"
	"github.com/iszla/tegel/modules/tenant"
	"github.com/iszla/tegel/modules/tenant/tenanttest"
	"github.com/iszla/tegel/modules/webhooks"
	"github.com/iszla/tegel/tegeltest"
)

// people are the service's users, id → name.
type people map[string]string

func (p people) People(_ context.Context, ids []string) (map[string]auth.Person, error) {
	out := map[string]auth.Person{}
	for _, id := range ids {
		if n, ok := p[id]; ok {
			out[id] = auth.Person{ID: id, Name: n}
		}
	}
	return out, nil
}

func (p people) SearchPeople(_ context.Context, _ string, _ int) ([]auth.Person, error) {
	return nil, nil
}

func (people) SignInURL() string { return "" }

const a, b = tenanttest.TenantA, tenanttest.TenantB

// clock starts on Thursday 10 December 2026 at 09:00 in Stockholm.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(time.Millisecond) // a moment later each time, so order is certain
	return c.t
}

func (c *clock) set(s string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	zone, _ := time.LoadLocation("Europe/Stockholm")
	c.t, _ = time.ParseInLocation("2006-01-02 15:04", s, zone)
}

type env struct {
	mcp   *mcp.Server
	srv   *tegeltest.Server
	t     testing.TB
	db    *db.DB
	az    *authz.Authz
	au    *automations.Automations
	ws    *workspace.Workspace
	cust  *customers.Customers
	c     *crm.CRM
	ib    *inbox.Inbox
	lv    *live.Live
	files *storage.Dir
	mail  *mailtest.Outbox
	clock *clock
	hooks *webhooks.Webhooks
	seen  map[string]bool // runs of automations
}

// as is user in a company.
func as(company, user string) context.Context {
	return auth.WithPrincipal(tenant.With(context.Background(), company), &auth.Principal{Subject: user})
}

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// refused checks that err is a refusal with the text's id.
func refused(t testing.TB, err error, text string) {
	t.Helper()
	if r, ok := errors.AsType[*workspace.RefusalError](err); !ok || r.Text != text {
		t.Fatalf("want %s, got %v", text, err)
	}
}

func settings(t testing.TB, more ...string) tegeltest.Option {
	key, err := keyring.GenerateKey()
	must(t, err)
	return tegeltest.WithEnv(append(more, "TEGEL_TENANT_MODE=path", "TEGEL_TENANT_TENANTS="+a+","+b, "TEGEL_KEYRING_KEYS=k1="+key,
		"TEGEL_STORAGE_ROOT="+filepath.Join(t.TempDir(), "data"), "TEGEL_MAIL_FROM=CRM <crm@a.example>", "TEGEL_CRM_URL=https://crm.example.com",
		"TEGEL_HTTPCLIENT_WEBHOOKS_ALLOW_PRIVATE=127.0.0.1/32", "TEGEL_WEBHOOKS_ALLOW_HTTP=true")...)
}

// startOn starts a service with the companies a and b, owned by olle. In a,
// anna is staff and elin the accountant.
func startOn(t testing.TB, app *core.App, d *db.DB) *env {
	t.Helper()
	migrate.New(app, d, migrations.FS)
	e := &env{t: t, db: d, mail: mailtest.New(), clock: &clock{}, seen: map[string]bool{}}
	e.clock.set("2026-12-10 09:00")
	az := authz.New(app, d)
	e.az = az
	e.lv = live.New(app, d, live.Grants(az))
	e.ib = inbox.New(app, d, az)
	j := jobs.New(app, jobs.WithStore(jobs.NewSQLStore(d)), jobs.WithTenant(tenant.Lookup, tenant.With))
	e.au = automations.New(app, d, j, az, automations.WithQueueOptions(jobs.PollInterval(5*time.Millisecond)))
	mailer := mail.New(app, d, j, mail.WithSender(e.mail))
	hooks := webhooks.New(app, d, j, keyring.New(app), webhooks.AuthzAccess(az, "webhooks.receive"))
	e.hooks = hooks
	e.files = storage.New(app).Dir("crm")
	tenants := tenant.New(app)
	tokens := auth.NewTokens(app, d)
	auth.New(app, tokens)
	e.mcp = mcp.New(app, tokens)
	e.ws = workspace.New(app, workspace.Deps{
		MCP: e.mcp, DB: d, Authz: az, Tenants: tenants, Texts: i18n.New(app, locales.FS), Rules: e.au, Inbox: e.ib, Live: e.lv,
		People: people{"olle": "Olle", "anna": "Anna", "elin": "Elin"},
	})
	e.cust = customers.New(app, e.ws)
	e.c = crm.New(app, crm.Deps{Workspace: e.ws, Customers: e.cust, Jobs: j, Mail: mailer, Files: e.files, Webhooks: hooks}, crm.WithClock(e.clock.now))
	e.srv = tegeltest.Start(t, app)
	for _, company := range []string{a, b} {
		ctx := tenant.With(context.Background(), company)
		must(t, az.AddMember(ctx, "olle"))
		must(t, az.Grant(ctx, "user:olle", authz.Owner, authz.All))
		must(t, e.ws.Enter(as(company, "olle")))
	}
	must(t, e.ws.SetMember(as(a, "olle"), "anna", workspace.Staff))
	must(t, e.ws.SetMember(as(a, "olle"), "elin", workspace.Accountant))
	return e
}

func start(t testing.TB) *env {
	t.Helper()
	app := tegeltest.New(t, settings(t, "TEGEL_DB_PATH="+filepath.Join(t.TempDir(), "test.db")))
	return startOn(t, app, sqlite.New(app))
}

func (e *env) customer(ctx context.Context, name string, contacts ...customers.Contact) string {
	e.t.Helper()
	id, err := e.cust.Create(ctx, customers.Customer{Kind: customers.KindCompany, Name: name, Contacts: contacts})
	must(e.t, err)
	return id
}

func (e *env) deal(ctx context.Context, d crm.Deal) string {
	e.t.Helper()
	id, err := e.c.CreateDeal(ctx, d)
	must(e.t, err)
	return id
}

func (e *env) get(ctx context.Context, id string) crm.Deal {
	e.t.Helper()
	d, err := e.c.Deal(ctx, id)
	must(e.t, err)
	return d
}

func (e *env) followUp(ctx context.Context, f crm.FollowUp) string {
	e.t.Helper()
	id, err := e.c.PutFollowUp(ctx, f)
	must(e.t, err)
	return id
}

// stages are the stages' ids in order.
func (e *env) stages(ctx context.Context) []string {
	e.t.Helper()
	list, err := e.c.Stages(ctx)
	must(e.t, err)
	out := make([]string, len(list))
	for i, s := range list {
		out[i] = s.ID
	}
	return out
}

// story is a timeline in short, the latest first.
func (e *env) story(ctx context.Context, t crm.Timeline) string {
	e.t.Helper()
	var out []string
	for {
		list, next, err := e.c.Entries(ctx, t)
		must(e.t, err)
		for _, x := range list {
			s := x.Kind
			if x.Kind == crm.Event {
				s = x.Data["what"]
				if x.Data["to"] != "" {
					s += ">" + x.Data["to"]
				}
			} else if x.Text != "" {
				s += ":" + x.Text
			}
			out = append(out, s)
		}
		if t.After = next; next == "" {
			return strings.Join(out, " | ")
		}
	}
}

func eventually(t testing.TB, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("waited for " + what)
}

func file(name, content string) crm.FileIn {
	return crm.FileIn{Name: name, Open: func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(content)), nil }}
}

// every goes through all the CRM does; also run on Postgres.
func (e *env) every() {
	t, ctx := e.t, as(a, "anna")
	acme := e.customer(ctx, "Acme", customers.Contact{Name: "Ali", Email: "ali@acme.example"})
	beta := e.customer(ctx, "Beta")
	st := e.stages(ctx)
	if len(st) != 4 {
		t.Fatalf("stages: %v", st)
	}

	// Deals.
	roof := e.deal(ctx, crm.Deal{Customer: acme, Name: "New  roof", Value: 100_00, Closes: "2026-12-20"})
	e.clock.set("2026-12-10 10:00")
	e.deal(ctx, crm.Deal{Customer: beta, Name: "Solar 100%", Value: 50_00, Stage: st[1], Owner: "olle"})
	d := e.get(ctx, roof)
	if d.Name != "New roof" || d.CustomerName != "Acme" || d.Currency != "SEK" || d.Stage != st[0] || d.Owner != "anna" || d.Status != crm.Open || d.Version != 1 || d.Next != nil {
		t.Fatalf("%+v", d)
	}
	d.Value, d.Owner = 200_00, "olle"
	must(t, e.c.UpdateDeal(ctx, d))
	refused(t, e.c.UpdateDeal(ctx, d), "crm.changed")
	must(t, e.c.Move(ctx, roof, crm.Open, st[2], ""))
	must(t, e.c.Move(ctx, roof, crm.Open, st[2], "")) // where it was: nothing happens
	refused(t, e.c.Move(ctx, roof, crm.Lost, "", ""), "crm.reason")
	must(t, e.c.Move(ctx, roof, crm.Lost, "", "price"))
	if d = e.get(ctx, roof); d.Status != crm.Lost || d.Reason != "price" || d.Closed.IsZero() || d.Stage != st[2] {
		t.Fatalf("%+v", d)
	}
	must(t, e.c.Move(ctx, roof, crm.Won, "", ""))
	if d = e.get(ctx, roof); d.Status != crm.Won || d.Reason != "" {
		t.Fatalf("%+v", d)
	}
	must(t, e.c.Move(ctx, roof, crm.Open, st[3], ""))
	if d = e.get(ctx, roof); d.Status != crm.Open || !d.Closed.IsZero() {
		t.Fatalf("%+v", d)
	}
	if got, want := e.story(ctx, crm.Timeline{Deal: roof, Limit: 2}), "reopened>Negotiation | won | lost | stage>Quote sent | value>20000 SEK | deal_created>Enquiry"; got != want {
		t.Fatalf("timeline:\n%s\n%s", got, want)
	}
	for q, want := range map[string]int{"roof NEW": 1, "100%": 1, "100_": 0, "": 2} {
		if _, n, err := e.c.Deals(ctx, crm.DealFilter{Q: q}); err != nil || n != want {
			t.Fatalf("%q: %d %v", q, n, err)
		}
	}
	for want, f := range map[string]crm.DealFilter{
		"New roof,Solar 100%": {Status: crm.Open, Owner: "olle"}, // those without a date last
		"Solar 100%":          {Stage: st[1]},
		"New roof":            {Customer: acme, ClosesBy: "2026-12-31"},
		"":                    {ClosesBy: "2026-12-19"},
	} {
		list, _, err := e.c.Deals(ctx, f)
		must(t, err)
		var names []string
		for _, d := range list {
			names = append(names, d.Name)
		}
		if got := strings.Join(names, ","); got != want {
			t.Fatalf("%+v: %s", f, got)
		}
	}

	// Follow-ups: several on one deal, and on the customer.
	late := e.followUp(ctx, crm.FollowUp{Deal: roof, What: "Call about the quote", Due: "2026-12-09"})
	e.followUp(ctx, crm.FollowUp{Deal: roof, What: "Book a visit", Due: "2026-12-15", Person: "olle"})
	e.followUp(ctx, crm.FollowUp{Customer: acme, What: "Ask about next year", Due: "2027-01-10"})
	d = e.get(ctx, roof)
	if d.Next == nil || d.Next.What != "Call about the quote" || d.More != 1 {
		t.Fatalf("%+v %+v", d, d.Next)
	}
	list, err := e.c.FollowUps(ctx, crm.FollowUpFilter{Customer: acme})
	if err != nil || len(list) != 3 || list[0].DealName != "New roof" || list[2].CustomerName != "Acme" || list[2].DealName != "" {
		t.Fatalf("%+v %v", list, err)
	}
	if n, err := e.c.DueCount(ctx); err != nil || n != 1 {
		t.Fatalf("due: %d %v", n, err)
	}
	must(t, e.c.SetDone(ctx, late, true))
	if list, err = e.c.FollowUps(ctx, crm.FollowUpFilter{Deal: roof, Done: true}); err != nil || len(list) != 1 || list[0].Done.IsZero() {
		t.Fatalf("%+v %v", list, err)
	}
	must(t, e.c.SetDone(ctx, late, false))
	e.followUp(ctx, crm.FollowUp{ID: late, What: "Call again", Due: "2026-12-10", Person: "anna"})
	if list, err = e.c.FollowUps(ctx, crm.FollowUpFilter{Person: "anna"}); err != nil || len(list) != 2 || list[0].What != "Call again" || list[0].Deal != roof {
		t.Fatalf("%+v %v", list, err)
	}
	must(t, e.c.Remind(ctx))

	// The timeline.
	call, err := e.c.Write(ctx, crm.Entry{Deal: roof, Kind: crm.Call, Text: " He will think about it ", At: e.clock.now().Add(-2 * time.Hour)})
	must(t, err)
	must(t, e.c.Rewrite(ctx, call, "She will think about it"))
	if _, err := e.c.AddFiles(ctx, crm.Entry{Customer: acme, Text: "Drawings"}, []crm.FileIn{file("roof.pdf", "pdf!"), file("../../etc/x.txt", "x")}); err != nil {
		t.Fatal(err)
	}
	entries, _, err := e.c.Entries(ctx, crm.Timeline{Customer: acme, Written: true})
	if err != nil || len(entries) != 2 || entries[0].Kind != crm.Upload || len(entries[0].Files) != 2 || entries[1].Text != "She will think about it" || entries[1].DealName != "New roof" {
		t.Fatalf("%+v %v", entries, err)
	}
	for _, f := range entries[0].Files {
		if strings.ContainsAny(f.Name, `/\`) || f.Size == 0 {
			t.Fatalf("%+v", f)
		}
	}
	_, err = e.c.SendEmail(ctx, crm.Letter{Customer: acme, To: "ali@acme.example", Subject: "The quote", Text: "Hello"})
	must(t, err)
	eventually(t, "the email to be sent", func() bool {
		list, _, err := e.c.Entries(ctx, crm.Timeline{Customer: acme, Limit: 1})
		must(t, err)
		return list[0].Mail == "sent"
	})

	// Reports and lists.
	r, err := e.c.Report(ctx, "", "")
	must(t, err)
	if len(r.Stages) != 4 || r.Stages[3].Value != 200_00 || r.Stages[1].Count != 1 || len(r.Months) != 12 || r.Months[11].Month != "2026-12" {
		t.Fatalf("%+v", r)
	}
	if len(r.Forecast) != 2 || r.Forecast[0].Month != "2026-12" || r.Forecast[0].Expected != 160_00 || r.Forecast[1].Month != "" || r.Forecast[1].Expected != 15_00 {
		t.Fatalf("%+v", r.Forecast)
	}
	about, err := e.c.Customers(ctx, []string{acme, beta})
	if err != nil || about[0].Open["SEK"] != 200_00 || about[0].LastContact.IsZero() || about[1].Open["SEK"] != 50_00 || !about[1].LastContact.IsZero() {
		t.Fatalf("%+v %v", about, err)
	}
	board, err := e.c.Board(ctx, "")
	if err != nil || len(board.Deals) != 2 || len(board.Stages) != 4 || board.Won+board.Lost != 0 {
		t.Fatalf("%+v %v", board, err)
	}
	if _, err := e.c.Board(ctx, "anna"); err != nil {
		t.Fatal(err)
	}

	// Deleting a deal keeps what was written and what is left to do.
	must(t, e.c.DeleteDeal(ctx, roof))
	if _, err := e.c.Deal(ctx, roof); !errors.Is(err, workspace.ErrNotFound) {
		t.Fatal(err)
	}
	if list, err = e.c.FollowUps(ctx, crm.FollowUpFilter{Customer: acme}); err != nil || len(list) != 3 || list[0].Deal != "" {
		t.Fatalf("%+v %v", list, err)
	}
	if s := e.story(ctx, crm.Timeline{Customer: acme}); !strings.HasPrefix(s, "deal_deleted | email:Hello") || !strings.Contains(s, "call:She will") {
		t.Fatal(s)
	}

	// Erasing the customer takes it all, files too.
	ctx = as(a, "olle")
	x, err := e.cust.About(ctx, acme, "")
	must(t, err)
	if s := fmt.Sprint(x); !strings.Contains(s, "She will think about it") || !strings.Contains(s, "Ask about next year") {
		t.Fatal(s)
	}
	must(t, e.cust.Erase(ctx, acme, ""))
	if s := e.story(ctx, crm.Timeline{Customer: acme}); s != "" {
		t.Fatal(s)
	}
	if list, err = e.c.FollowUps(ctx, crm.FollowUpFilter{Customer: acme}); err != nil || len(list) != 0 {
		t.Fatalf("%+v %v", list, err)
	}
	must(t, e.c.CleanFiles(ctx))
	if keys, _ := e.files.List(ctx, ""); len(keys) != 2 {
		t.Fatalf("a file may still be uploading: %v", keys)
	}
	e.clock.t = time.Now().Add(2 * time.Hour)
	must(t, e.c.CleanFiles(ctx))
	if keys, _ := e.files.List(ctx, ""); len(keys) != 0 {
		t.Fatalf("left: %v", keys)
	}
}

func TestEverything(t *testing.T) { start(t).every() }

func TestFirstStagesAreInTheCompanysLanguage(t *testing.T) {
	e := start(t)
	must(t, e.ws.SetCompany(as(b, "olle"), "B", "sv"))
	for company, want := range map[string]string{a: "Enquiry", b: "Förfrågan"} {
		list, err := e.c.Stages(as(company, "olle"))
		if err != nil || list[0].Name != want || list[0].Probability != 10 {
			t.Fatalf("%+v %v", list, err)
		}
		tpl, err := e.c.Templates(as(company, "olle"))
		if err != nil || len(tpl) != 2 || !strings.Contains(tpl[0].Texts["sv"].Text, "Hej {contact}!") || !strings.Contains(tpl[0].Texts["en"].Text, "{me}") {
			t.Fatalf("%+v %v", tpl, err)
		}
	}
}

func TestStages(t *testing.T) {
	e := start(t)
	ctx := as(a, "olle")
	list, err := e.c.Stages(ctx)
	must(t, err)
	e.deal(ctx, crm.Deal{Customer: e.customer(ctx, "Acme"), Name: "Roof", Stage: list[1].ID})
	refused(t, e.c.SetStages(ctx, []crm.Stage{list[0]}), "crm.stage_in_use")
	must(t, e.c.SetStages(ctx, []crm.Stage{{Name: "First"}, {ID: list[1].ID, Name: "Visit", Probability: 40}}))
	got, err := e.c.Stages(ctx)
	if err != nil || len(got) != 2 || got[0].Name != "First" || got[1] != (crm.Stage{ID: list[1].ID, Name: "Visit", Probability: 40}) {
		t.Fatalf("%+v %v", got, err)
	}
	for text, bad := range map[string][]crm.Stage{
		"crm.stages":        {},
		"crm.stage_name":    {got[1], {Name: "visit"}},
		"crm.probability":   {got[1], {Name: "x", Probability: 101}},
		"crm.no_such_stage": {got[1], {ID: "stg_else", Name: "x"}},
	} {
		refused(t, e.c.SetStages(ctx, bad), text)
	}
	must(t, e.c.SetTemplates(ctx, []crm.Template{{Name: "Hi", Texts: map[string]crm.TemplateText{"sv": {Subject: "Hej", Text: "Hej"}, "en": {}}}}))
	if tpl, err := e.c.Templates(ctx); err != nil || len(tpl) != 1 || len(tpl[0].Texts) != 1 {
		t.Fatalf("%+v %v", tpl, err)
	}
	refused(t, e.c.SetTemplates(ctx, []crm.Template{{Name: "Hi", Texts: map[string]crm.TemplateText{"xx": {Subject: "x"}}}}), "crm.template_language")
}

func TestRefusals(t *testing.T) {
	e := start(t)
	ctx := as(a, "anna")
	acme := e.customer(ctx, "Acme")
	for text, d := range map[string]crm.Deal{
		"crm.deal_name":     {Customer: acme, Name: " "},
		"crm.customer":      {Customer: "cus_else", Name: "x"},
		"crm.value":         {Customer: acme, Name: "x", Value: -1},
		"crm.currency":      {Customer: acme, Name: "x", Currency: "kronor"},
		"crm.date":          {Customer: acme, Name: "x", Closes: "2026-02-30"},
		"crm.person":        {Customer: acme, Name: "x", Owner: "stranger"},
		"crm.no_such_stage": {Customer: acme, Name: "x", Stage: "stg_else"},
	} {
		_, err := e.c.CreateDeal(ctx, d)
		refused(t, err, text)
	}
	for text, f := range map[string]crm.FollowUp{
		"crm.what":     {Customer: acme, Due: "2026-12-10"},
		"crm.date":     {Customer: acme, What: "x", Due: "tomorrow"},
		"crm.person":   {Customer: acme, What: "x", Due: "2026-12-10", Person: "stranger"},
		"crm.customer": {What: "x", Due: "2026-12-10"},
	} {
		_, err := e.c.PutFollowUp(ctx, f)
		refused(t, err, text)
	}
	for text, x := range map[string]crm.Entry{
		"crm.empty":      {Customer: acme, Kind: crm.Note, Text: " "},
		"crm.entry_kind": {Customer: acme, Kind: crm.Event, Text: "x"},
		"crm.future":     {Customer: acme, Kind: crm.Note, Text: "x", At: e.clock.now().AddDate(0, 0, 2)},
		"crm.too_long":   {Customer: acme, Kind: crm.Note, Text: strings.Repeat("å", 20_001)},
	} {
		_, err := e.c.Write(ctx, x)
		refused(t, err, text)
	}
	for text, l := range map[string]crm.Letter{
		"crm.email":       {Customer: acme, To: "a@x.example, b@x.example", Subject: "x", Text: "x"},
		"crm.empty_email": {Customer: acme, To: "a@x.example", Subject: "x"},
	} {
		_, err := e.c.SendEmail(ctx, l)
		refused(t, err, text)
	}
	if len(e.mail.Attempts()) > 0 {
		t.Fatal("sent")
	}
}

// Only who wrote something, or an owner, changes it. What happened and what
// was sent stays as it was.
func TestWhoChangesEntries(t *testing.T) {
	e := start(t)
	olle, anna := as(a, "olle"), as(a, "anna")
	acme := e.customer(anna, "Acme")
	mine, err := e.c.Write(olle, crm.Entry{Customer: acme, Kind: crm.Note, Text: "Olle's"})
	must(t, err)
	hers, err := e.c.Write(anna, crm.Entry{Customer: acme, Kind: crm.Note, Text: "Anna's"})
	must(t, err)
	sent, err := e.c.SendEmail(anna, crm.Letter{Customer: acme, To: "a@x.example", Subject: "x", Text: "x"})
	must(t, err)
	list, _, err := e.c.Entries(anna, crm.Timeline{Customer: acme})
	must(t, err)
	made := list[len(list)-1].ID
	for what, err := range map[string]error{
		"rewrite somebody's": e.c.Rewrite(anna, mine, "x"), "delete somebody's": e.c.DeleteEntry(anna, mine),
		"rewrite an email": e.c.Rewrite(anna, sent, "x"), "delete an event": e.c.DeleteEntry(olle, made),
	} {
		if !errors.Is(err, workspace.ErrForbidden) {
			t.Errorf("%s: %v", what, err)
		}
	}
	must(t, e.c.Rewrite(olle, hers, "x"))
	must(t, e.c.DeleteEntry(anna, hers))
}

func TestRoles(t *testing.T) {
	e := start(t)
	anna, elin := as(a, "anna"), as(a, "elin")
	id := e.deal(anna, crm.Deal{Customer: e.customer(anna, "Acme"), Name: "Roof"})
	for what, fn := range map[string]func() error{
		"deal":       func() error { _, err := e.c.Deal(elin, id); return err },
		"deals":      func() error { _, _, err := e.c.Deals(elin, crm.DealFilter{}); return err },
		"board":      func() error { _, err := e.c.Board(elin, ""); return err },
		"entries":    func() error { _, _, err := e.c.Entries(elin, crm.Timeline{}); return err },
		"follow-ups": func() error { _, err := e.c.FollowUps(elin, crm.FollowUpFilter{}); return err },
		"due":        func() error { _, err := e.c.DueCount(elin); return err },
		"report":     func() error { _, err := e.c.Report(elin, "", ""); return err },
		"customers":  func() error { _, err := e.c.Customers(elin, nil); return err },
		"file":       func() error { _, _, err := e.c.File(elin, "x"); return err },
		"templates":  func() error { _, err := e.c.Templates(elin); return err },
		"move":       func() error { return e.c.Move(elin, id, crm.Won, "", "") },
		"delete":     func() error { return e.c.DeleteDeal(elin, id) },
		"done":       func() error { return e.c.SetDone(elin, "x", true) },
		"email":      func() error { _, err := e.c.SendEmail(elin, crm.Letter{}); return err },
		// Staff leave the settings alone.
		"stages":    func() error { return e.c.SetStages(anna, nil) },
		"write tpl": func() error { return e.c.SetTemplates(anna, nil) },
		"hooks":     func() error { _, err := e.c.Hooks(anna); return err },
		"add hook":  func() error { _, err := e.c.AddHook(anna, "https://x.example", []string{"*"}); return err },
	} {
		if err := fn(); !errors.Is(err, workspace.ErrForbidden) {
			t.Errorf("%s: %v", what, err)
		}
	}
	for user, want := range map[string]int{"anna": 1, "elin": 0} {
		hits, err := e.ws.Find(as(a, user), "roof")
		if err != nil || len(hits) != want {
			t.Errorf("%s finds %+v %v", user, hits, err)
		}
	}
}

// Nothing of one company is seen or changed from the other, with olle a
// member of both.
func TestCompaniesAreApart(t *testing.T) {
	e := start(t)
	here, there := as(a, "olle"), as(b, "olle")
	acme := e.customer(here, "Acme")
	deal := e.deal(here, crm.Deal{Customer: acme, Name: "Roof", Value: 1})
	fol := e.followUp(here, crm.FollowUp{Deal: deal, What: "Call", Due: "2026-12-01"})
	note, err := e.c.Write(here, crm.Entry{Deal: deal, Kind: crm.Note, Text: "Secret"})
	must(t, err)
	_, err = e.c.AddFiles(here, crm.Entry{Customer: acme}, []crm.FileIn{file("a.txt", "secret")})
	must(t, err)
	list, _, err := e.c.Entries(here, crm.Timeline{Customer: acme, Limit: 1})
	must(t, err)
	st := e.stages(here)[0]
	for what, fn := range map[string]func() error{
		"deal":   func() error { _, err := e.c.Deal(there, deal); return err },
		"update": func() error { return e.c.UpdateDeal(there, crm.Deal{ID: deal, Name: "x", Version: 1}) },
		"move":   func() error { return e.c.Move(there, deal, crm.Won, "", "") },
		"delete": func() error { return e.c.DeleteDeal(there, deal) },
		"done":   func() error { return e.c.SetDone(there, fol, true) },
		"change": func() error {
			_, err := e.c.PutFollowUp(there, crm.FollowUp{ID: fol, What: "x", Due: "2026-12-01"})
			return err
		},
		"remove":    func() error { return e.c.DeleteFollowUp(there, fol) },
		"rewrite":   func() error { return e.c.Rewrite(there, note, "x") },
		"erase":     func() error { return e.c.DeleteEntry(there, note) },
		"file":      func() error { _, _, err := e.c.File(there, list[0].Files[0].ID); return err },
		"on a deal": func() error { _, err := e.c.Write(there, crm.Entry{Deal: deal, Kind: crm.Note, Text: "x"}); return err },
		"email": func() error {
			_, err := e.c.SendEmail(there, crm.Letter{Deal: deal, To: "a@x.example", Subject: "x", Text: "x"})
			return err
		},
	} {
		if err := fn(); !errors.Is(err, workspace.ErrNotFound) {
			t.Errorf("%s: %v", what, err)
		}
	}
	_, err = e.c.CreateDeal(there, crm.Deal{Customer: acme, Name: "x"})
	refused(t, err, "crm.customer")
	_, err = e.c.CreateDeal(there, crm.Deal{Customer: e.customer(there, "Other"), Name: "x", Stage: st})
	refused(t, err, "crm.no_such_stage")
	if s := e.story(there, crm.Timeline{}); s != "customer_created" {
		t.Errorf("timeline: %s", s)
	}
	if _, n, _ := e.c.Deals(there, crm.DealFilter{}); n != 0 {
		t.Error("deals")
	}
	if l, _ := e.c.FollowUps(there, crm.FollowUpFilter{}); len(l) != 0 {
		t.Error("follow-ups")
	}
	if x, _ := e.c.Customers(there, []string{acme}); len(x[0].Open) != 0 || !x[0].LastContact.IsZero() {
		t.Error("customers")
	}
	if r, _ := e.c.Report(there, "", ""); r.Stages[0].Count != 0 {
		t.Error("report")
	}
	if n, _ := e.c.DueCount(there); n != 0 {
		t.Error("due")
	}
	if hits, err := e.ws.Find(there, "roof"); err != nil || len(hits) != 0 {
		t.Errorf("search: %v %v", hits, err)
	}
}

// People hear once about what is due, in their own language, and at once
// about what somebody else gives them.
func TestReminders(t *testing.T) {
	e := start(t)
	olle, anna := as(a, "olle"), as(a, "anna")
	must(t, e.ws.SetChoices(anna, workspace.Choices{Language: "sv", Email: "anna@a.example"}))
	acme := e.customer(olle, "Acme")
	notices := func(ctx context.Context) string {
		t.Helper()
		page, err := e.ib.List(ctx, inbox.ListOptions{})
		must(t, err)
		var out []string
		for _, n := range page.Entries {
			out = append(out, n.Kind+" "+n.Item.Title+" "+n.Item.Text+" "+strings.SplitN(n.Item.Link, "/", 2)[0])
		}
		slices.Sort(out)
		return strings.Join(out, " | ")
	}
	e.clock.set("2026-12-10 06:30")
	id := e.followUp(olle, crm.FollowUp{Customer: acme, What: "Call Ali", Due: "2026-12-10", Person: "anna"})
	e.followUp(olle, crm.FollowUp{Customer: acme, What: "Later", Due: "2026-12-11", Person: "anna"})
	e.followUp(olle, crm.FollowUp{Customer: acme, What: "Mine", Due: "2026-12-01"})
	if got, want := notices(anna), "crm.assigned Call Ali Acme customers | crm.assigned Later Acme customers"; got != want {
		t.Fatal(got)
	}
	all := tenant.With(context.Background(), "")
	must(t, e.c.Remind(all)) // before remind_at
	if s := notices(olle); s != "" {
		t.Fatal(s)
	}
	e.clock.set("2026-12-10 07:00")
	for range 3 {
		must(t, e.c.Remind(all))
	}
	if got, want := notices(olle), "crm.due Mine Acme customers"; got != want {
		t.Fatal(got)
	}
	if got := notices(anna); strings.Count(got, "crm.due") != 1 || !strings.Contains(got, "crm.due Call Ali") {
		t.Fatal(got)
	}
	eventually(t, "the reminder", func() bool { return len(e.mail.Messages()) > 0 })
	m := e.mail.Messages()
	if len(m) != 1 || m[0].To[0].Email != "anna@a.example" || m[0].Subject != "1 uppföljning i dag" || !strings.Contains(m[0].Text, "- Call Ali (Acme)") || !strings.Contains(m[0].Text, "https://crm.example.com/"+a+"/app/followups") {
		t.Fatalf("%+v", m)
	}
	// Moved to another day: reminded again then. Done: not at all.
	e.followUp(anna, crm.FollowUp{ID: id, What: "Call Ali", Due: "2026-12-12"})
	l, err := e.c.FollowUps(anna, crm.FollowUpFilter{Person: "anna"})
	must(t, err)
	must(t, e.c.SetDone(anna, l[0].ID, true))
	e.clock.set("2026-12-12 08:00")
	must(t, e.c.Remind(all))
	eventually(t, "the second reminder", func() bool { return len(e.mail.Messages()) > 1 })
	if m = e.mail.Messages(); len(m) != 2 || strings.Contains(m[1].Text, "Later") {
		t.Fatalf("%+v", m)
	}
	// Somebody who lost access is told nothing.
	must(t, e.ws.SetMember(olle, "anna", workspace.Accountant))
	e.followUp(olle, crm.FollowUp{ID: id, What: "Call Ali", Due: "2026-12-11", Person: "anna"})
	must(t, e.c.Remind(all))
	time.Sleep(100 * time.Millisecond)
	if n := len(e.mail.Messages()); n != 2 {
		t.Fatalf("%d messages", n)
	}
}

func TestEmail(t *testing.T) {
	e := start(t)
	ctx := as(a, "anna")
	must(t, e.ws.SetChoices(ctx, workspace.Choices{Email: "anna@a.example"}))
	acme := e.customer(ctx, "Acme", customers.Contact{Name: "Ali"})
	x, err := e.cust.Get(ctx, acme)
	must(t, err)
	e.mail.Fail(1, mail.Permanent(errors.New("no such mailbox")))
	id, err := e.c.SendEmail(ctx, crm.Letter{Customer: acme, Contact: x.Contacts[0].ID, To: "ali@acme.example", Subject: "The\r\nBcc: quote", Text: "Hello"})
	must(t, err)
	state := func(want string) func() bool {
		return func() bool {
			list, _, err := e.c.Entries(ctx, crm.Timeline{Customer: acme, Limit: 1})
			must(t, err)
			return list[0].Mail == want
		}
	}
	eventually(t, "the failure", state("failed"))
	must(t, e.c.RetryEmail(ctx, id))
	eventually(t, "the email", state("sent"))
	m := e.mail.Messages()[0]
	if m.To[0].Name != "Ali" || m.ReplyTo == nil || m.ReplyTo.Email != "anna@a.example" || m.Subject != "The Bcc: quote" {
		t.Fatalf("%+v", m)
	}
	refused(t, e.c.RetryEmail(ctx, id), "crm.no_retry")
	// Erasing the contact takes the email to them, and leaves the rest.
	_, err = e.c.Write(ctx, crm.Entry{Customer: acme, Contact: x.Contacts[0].ID, Kind: crm.Call, Text: "Talked"})
	must(t, err)
	must(t, e.cust.Erase(as(a, "olle"), acme, x.Contacts[0].ID))
	if s := e.story(ctx, crm.Timeline{Customer: acme}); s != "call:Talked | customer_created" {
		t.Fatal(s)
	}
}

// Every change is told to webhooks by a name of its own, once it is saved.
func TestWebhooks(t *testing.T) {
	e := start(t)
	var mu sync.Mutex
	got := map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		got[r.Header.Get("Webhook-Id")] = string(body)
	}))
	t.Cleanup(srv.Close)
	ctx := as(a, "olle")
	secret, err := e.c.AddHook(ctx, srv.URL, []string{"*"})
	if err != nil || secret == "" {
		t.Fatal(err)
	}
	_, err = e.c.AddHook(ctx, "ftp://x.example", []string{"*"})
	refused(t, err, "crm.webhook")

	acme := e.customer(ctx, "Acme")
	st := e.stages(ctx)
	id := e.deal(ctx, crm.Deal{Customer: acme, Name: "Roof", Value: 7})
	must(t, e.c.UpdateDeal(ctx, crm.Deal{ID: id, Name: "Roof 2", Version: 1}))
	must(t, e.c.Move(ctx, id, crm.Open, st[1], ""))
	must(t, e.c.Move(ctx, id, crm.Won, "", ""))
	must(t, e.c.Move(ctx, id, crm.Open, st[0], ""))
	must(t, e.c.Move(ctx, id, crm.Lost, "", "price"))
	f := e.followUp(ctx, crm.FollowUp{Deal: id, What: "Call", Due: "2026-12-12"})
	must(t, e.c.SetDone(ctx, f, true))
	_, err = e.c.Write(ctx, crm.Entry{Deal: id, Kind: crm.Note, Text: "Hi"})
	must(t, err)
	must(t, e.c.DeleteDeal(ctx, id))
	must(t, e.cust.Erase(ctx, acme, ""))
	e.deal(as(b, "olle"), crm.Deal{Customer: e.customer(as(b, "olle"), "Other"), Name: "Elsewhere"})

	want := []string{"activity.created", "customer.created", "customer.erased", "deal.created", "deal.deleted", "deal.lost", "deal.moved", "deal.reopened", "deal.updated", "deal.won", "followup.created", "followup.done"}
	eventually(t, "every event", func() bool { mu.Lock(); defer mu.Unlock(); return len(got) >= len(want) })
	mu.Lock()
	defer mu.Unlock()
	all := strings.Join(slices.Collect(maps.Values(got)), "\n")
	for _, name := range want {
		if strings.Count(all, `"`+name+`"`) != 1 {
			t.Errorf("%s: %d times", name, strings.Count(all, `"`+name+`"`))
		}
	}
	if len(got) != len(want) || strings.Contains(all, "Elsewhere") || strings.Contains(all, "Other") {
		t.Errorf("%d events\n%s", len(got), all)
	}
	hooks, err := e.c.Hooks(ctx)
	if err != nil || len(hooks) != 1 {
		t.Fatalf("%+v %v", hooks, err)
	}
	if err := e.c.DeleteHook(as(b, "olle"), hooks[0].ID); !errors.Is(err, workspace.ErrNotFound) {
		t.Fatalf("another company's: %v", err)
	}
	must(t, e.c.DeleteHook(ctx, hooks[0].ID))
}

// An app's webhook, which another kit installed, isn't the CRM's to list or
// remove: that would break the app.
func TestAppsWebhooksAreLeftAlone(t *testing.T) {
	e := start(t)
	ctx := as(a, "olle")
	app, _, err := e.hooks.Subscribe(ctx, webhooks.NewSubscription{URL: "https://x.example", Owner: "app:ci", Events: []string{"task.*"}})
	must(t, err)
	if hooks, err := e.c.Hooks(ctx); err != nil || len(hooks) != 0 {
		t.Fatalf("%+v %v", hooks, err)
	}
	if err := e.c.DeleteHook(ctx, app.ID); !errors.Is(err, workspace.ErrNotFound) {
		t.Fatalf("an app's: %v", err)
	}
	if _, err := e.hooks.Get(ctx, app.ID); err != nil {
		t.Fatal(err)
	}
}

func TestReport(t *testing.T) {
	e := start(t)
	ctx := as(a, "olle")
	acme := e.customer(ctx, "Acme")
	decide := func(when, status, reason string, value int64) {
		e.clock.set(when)
		must(t, e.c.Move(ctx, e.deal(ctx, crm.Deal{Customer: acme, Name: "x", Value: value}), status, "", reason))
	}
	decide("2025-12-31 23:30", crm.Won, "", 1000) // thirteen months back
	decide("2026-01-01 00:10", crm.Won, "", 5)    // December in UTC, January here
	decide("2026-11-30 23:50", crm.Lost, "price", 7)
	decide("2026-12-01 00:10", crm.Lost, "no_answer", 8)
	decide("2026-12-02 12:00", crm.Lost, "no_answer", 9)
	e.deal(ctx, crm.Deal{Customer: acme, Name: "late", Value: 1000, Closes: "2026-10-01"})
	e.deal(ctx, crm.Deal{Customer: acme, Name: "next year", Value: 2000, Closes: "2027-02-01"})
	e.deal(ctx, crm.Deal{Customer: acme, Name: "euro", Value: 3000, Currency: "eur"})
	e.clock.set("2026-12-10 09:00")
	r, err := e.c.Report(ctx, "", "")
	must(t, err)
	if r.Months[0].Month != "2026-01" || r.Months[0].Won.Value != 5 || r.Months[10].Lost.Value != 7 || r.Months[11].Lost != (crm.Sum{Value: 17, Count: 2}) {
		t.Fatalf("%+v", r.Months)
	}
	if len(r.Reasons) != 2 || r.Reasons[0].Reason != "no_answer" || r.Reasons[0].Count != 2 {
		t.Fatalf("%+v", r.Reasons)
	}
	if len(r.Forecast) != 2 || r.Forecast[0].Month != "2026-12" || r.Forecast[0].Expected != 100 || r.Forecast[1].Month != "2027-02" {
		t.Fatalf("%+v", r.Forecast)
	}
	if !slices.Equal(r.Currencies, []string{"EUR", "SEK"}) {
		t.Fatal(r.Currencies)
	}
	if r, err = e.c.Report(ctx, "", "EUR"); err != nil || r.Stages[0].Value != 3000 || r.Months[0].Won.Count != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	if r, err = e.c.Report(ctx, "anna", ""); err != nil || r.Stages[0].Count+r.Months[0].Won.Count != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	if b, err := e.c.Board(ctx, ""); err != nil || b.Won != 0 || b.Lost != 2 || len(b.Deals) != 3 {
		t.Fatalf("%+v %v", b, err)
	}
}

func TestConfig(t *testing.T) {
	good := crm.Config{Currency: "SEK", TimeZone: "Europe/Stockholm", RemindAt: 7}
	must(t, good.Validate())
	for _, change := range []func(*crm.Config){
		func(c *crm.Config) { c.Currency = "kr" }, func(c *crm.Config) { c.TimeZone = "Stockholm" }, func(c *crm.Config) { c.TimeZone = "" },
		func(c *crm.Config) { c.RemindAt = 24 }, func(c *crm.Config) { c.URL = "crm.example.com" },
	} {
		c := good
		if change(&c); c.Validate() == nil {
			t.Errorf("%+v is accepted", c)
		}
	}
}

// TestLookingOnly is somebody whose role may see everything and change
// nothing.
func TestLookingOnly(t *testing.T) {
	e := start(t)
	anna, vera := as(a, "anna"), as(a, "vera")
	must(t, e.az.PutRole(anna, authz.Role{ID: "viewer", Name: "Viewer", Permissions: []string{crm.PermView, customers.PermView}}))
	must(t, e.az.AddMember(anna, "vera"))
	must(t, e.az.Grant(anna, "user:vera", "viewer", authz.All))
	acme := e.customer(anna, "Acme")
	deal := e.deal(anna, crm.Deal{Customer: acme, Name: "Roof"})
	fol := e.followUp(anna, crm.FollowUp{Deal: deal, What: "Call", Due: "2026-12-01"})
	note, err := e.c.Write(anna, crm.Entry{Deal: deal, Kind: crm.Note, Text: "x"})
	must(t, err)
	// Not even what they wrote themselves, before they got this role.
	_, err = e.db.ExecContext(anna, "UPDATE crm_entries SET author_id = 'vera' WHERE id = '"+note+"'") //nolint:gosec // our own id
	must(t, err)
	_, err = e.c.Deal(vera, deal)
	must(t, err)
	for what, fn := range map[string]func() error{
		"create": func() error { _, err := e.c.CreateDeal(vera, crm.Deal{Customer: acme, Name: "x"}); return err },
		"update": func() error { return e.c.UpdateDeal(vera, crm.Deal{ID: deal, Customer: acme, Name: "x", Version: 1}) },
		"move":   func() error { return e.c.Move(vera, deal, crm.Won, "", "") },
		"delete": func() error { return e.c.DeleteDeal(vera, deal) },
		"follow-up": func() error {
			_, err := e.c.PutFollowUp(vera, crm.FollowUp{Deal: deal, What: "x", Due: "2026-12-01"})
			return err
		},
		"done":    func() error { return e.c.SetDone(vera, fol, true) },
		"remove":  func() error { return e.c.DeleteFollowUp(vera, fol) },
		"write":   func() error { _, err := e.c.Write(vera, crm.Entry{Deal: deal, Kind: crm.Note, Text: "x"}); return err },
		"rewrite": func() error { return e.c.Rewrite(vera, note, "y") },
		"erase":   func() error { return e.c.DeleteEntry(vera, note) },
		"files": func() error {
			_, err := e.c.AddFiles(vera, crm.Entry{Deal: deal}, []crm.FileIn{file("a", "a")})
			return err
		},
		"retry email": func() error { return e.c.RetryEmail(vera, note) },
		"email": func() error {
			_, err := e.c.SendEmail(vera, crm.Letter{Deal: deal, To: "a@x.example", Subject: "x", Text: "x"})
			return err
		},
	} {
		if err := fn(); !errors.Is(err, workspace.ErrForbidden) {
			t.Errorf("%s: %v", what, err)
		}
	}
}

// TestCompaniesWithTheSameIDs gives a second company a copy of the first
// one's records, ids and all, as a restored backup would. What the first one
// sees stays the same, and nothing it does touches the copy.
func TestCompaniesWithTheSameIDs(t *testing.T) {
	e := start(t)
	ctx := as(a, "olle")
	acme := e.customer(ctx, "Acme", customers.Contact{Name: "Ali", Email: "ali@acme.example"})
	x, err := e.cust.Get(ctx, acme)
	must(t, err)
	ali := x.Contacts[0].ID
	st := e.stages(ctx)
	_, err = e.c.Templates(ctx)
	must(t, err)
	roof, won := e.deal(ctx, crm.Deal{Customer: acme, Name: "Roof", Value: 100}), e.deal(ctx, crm.Deal{Customer: acme, Name: "Wall", Value: 7})
	must(t, e.c.Move(ctx, won, crm.Won, "", ""))
	call := e.followUp(ctx, crm.FollowUp{Deal: roof, What: "Call", Due: "2026-12-01"})
	e.followUp(ctx, crm.FollowUp{Deal: roof, What: "Visit", Due: "2026-12-01"})
	e.followUp(ctx, crm.FollowUp{Deal: won, What: "Thank them", Due: "2026-12-01"})
	must(t, e.c.SetDone(ctx, e.followUp(ctx, crm.FollowUp{Customer: acme, What: "Done", Due: "2026-12-01"}), true))
	note, err := e.c.Write(ctx, crm.Entry{Deal: roof, Kind: crm.Note, Text: "Hello"})
	must(t, err)
	upload, err := e.c.AddFiles(ctx, crm.Entry{Customer: acme}, []crm.FileIn{file("a.txt", "a")})
	must(t, err)
	_, err = e.c.AddFiles(ctx, crm.Entry{Customer: acme}, []crm.FileIn{file("b.txt", "b")})
	must(t, err)
	_, err = e.c.SendEmail(ctx, crm.Letter{Customer: acme, Contact: ali, To: "ali@acme.example", Subject: "Hi", Text: "Hi"})
	must(t, err)

	look := func() string {
		var out strings.Builder
		add := func(v any, err error) {
			must(t, err)
			b, err := json.Marshal(v)
			must(t, err)
			out.Write(append(b, '\n'))
		}
		add(e.c.Stages(ctx))
		add(e.c.Templates(ctx))
		add(e.c.Deal(ctx, roof))
		add(e.c.Board(ctx, ""))
		add(e.c.Report(ctx, "", ""))
		add(e.c.Customers(ctx, []string{acme}))
		add(e.c.DueCount(ctx))
		add(e.c.FollowUps(ctx, crm.FollowUpFilter{}))
		add(e.c.FollowUps(ctx, crm.FollowUpFilter{Done: true}))
		add(e.ws.Find(ctx, "roof"))
		add(e.cust.About(ctx, acme, ""))
		deals, n, err := e.c.Deals(ctx, crm.DealFilter{})
		add(deals, err)
		add(n, nil)
		entries, _, err := e.c.Entries(ctx, crm.Timeline{})
		for i := range entries {
			entries[i].Mail = "" // sent meanwhile
		}
		add(entries, err)
		return out.String()
	}
	// rows is everything the second company has.
	tables := []string{"crm_tenants", "crm_stages", "crm_templates", "crm_deals", "crm_entries", "crm_files", "crm_followups"}
	rows := func() string {
		var out strings.Builder
		for _, table := range tables {
			r, err := e.db.QueryContext(ctx, "SELECT * FROM "+table+" WHERE tenant_id = '"+b+"' ORDER BY 1, 2") //nolint:gosec // our own tables
			must(t, err)
			cols, err := r.Columns()
			must(t, err)
			vals, to := make([]any, len(cols)), make([]any, len(cols))
			for i := range vals {
				to[i] = &vals[i]
			}
			for r.Next() {
				must(t, r.Scan(to...))
				fmt.Fprintln(&out, table, vals)
			}
			must(t, r.Err())
			must(t, r.Close())
		}
		return out.String()
	}
	_, err = e.c.Stages(as(b, "olle"))
	must(t, err)
	before := look()
	for _, table := range tables {
		r, err := e.db.QueryContext(ctx, "SELECT * FROM "+table+" WHERE 1 = 0") //nolint:gosec // our own tables
		must(t, err)
		cols, err := r.Columns()
		must(t, err)
		must(t, r.Err())
		must(t, r.Close())
		if cols[0] != "tenant_id" {
			t.Fatalf("%s: %v", table, cols)
		}
		_, err = e.db.ExecContext(ctx, "DELETE FROM "+table+" WHERE tenant_id = '"+b+"'") //nolint:gosec // our own tables
		must(t, err)
		_, err = e.db.ExecContext(ctx, "INSERT INTO "+table+" SELECT '"+b+"', "+strings.Join(cols[1:], ", ")+" FROM "+table+" WHERE tenant_id = '"+a+"'") //nolint:gosec // our own tables
		must(t, err)
	}
	for _, set := range []string{"crm_deals SET name = 'Theirs' WHERE", "crm_deals SET currency = 'EUR' WHERE status = 'open' AND", "crm_followups SET what = 'Theirs' WHERE"} {
		_, err = e.db.ExecContext(ctx, "UPDATE "+set+" tenant_id = '"+b+"'") //nolint:gosec // our own id
		must(t, err)
	}
	if after := look(); after != before {
		t.Fatalf("the first company sees the second:\n%s\n%s", before, after)
	}

	copied := rows()
	for _, table := range tables {
		if !strings.Contains(copied, table+" [") {
			t.Fatalf("nothing copied in %s", table)
		}
	}
	untouched := func(what string) {
		t.Helper()
		if rows() != copied {
			t.Fatalf("%s reached the other company:\n%s\n%s", what, copied, rows())
		}
	}
	d := e.get(ctx, roof)
	d.Name = "New roof"
	must(t, e.c.UpdateDeal(ctx, d))
	must(t, e.c.Move(ctx, roof, crm.Open, st[1], ""))
	must(t, e.c.Move(ctx, roof, crm.Lost, "", "price"))
	must(t, e.c.SetDone(ctx, call, true))
	e.followUp(ctx, crm.FollowUp{ID: call, What: "Call again", Due: "2026-12-30"})
	must(t, e.c.DeleteFollowUp(ctx, call))
	must(t, e.c.Rewrite(ctx, note, "Changed"))
	untouched("a change")
	must(t, e.c.DeleteEntry(ctx, note))
	must(t, e.c.DeleteEntry(ctx, upload))
	untouched("removing an entry")

	// Each company's people are reminded of their own: one follow-up is
	// removed here, and there are three in the copy.
	must(t, e.c.Remind(context.Background()))
	mine, err := e.ib.Unread(ctx)
	must(t, err)
	theirs, err := e.ib.Unread(as(b, "olle"))
	must(t, err)
	if mine != 2 || theirs != 3 {
		t.Fatalf("reminders: %d and %d", mine, theirs)
	}
	page, err := e.ib.List(ctx, inbox.ListOptions{})
	must(t, err)
	for _, n := range page.Entries {
		if n.Item.Title == "Theirs" {
			t.Fatalf("%+v", n)
		}
	}
	copied = rows()

	stages, err := e.c.Stages(ctx)
	must(t, err)
	// Its deals here are closed; the copy's is still open.
	must(t, e.c.SetStages(ctx, stages[1:]))
	untouched("the stages")
	must(t, e.c.SetTemplates(ctx, nil))
	untouched("the templates")
	must(t, e.c.DeleteDeal(ctx, won))
	untouched("removing a deal")
	must(t, e.cust.Erase(ctx, acme, ali))
	untouched("erasing a person")
	must(t, e.cust.Erase(ctx, acme, ""))
	untouched("erasing a customer")
}

// The sample data is written as if the company had used the CRM for a year.
func TestSample(t *testing.T) {
	e := start(t)
	ctx := as(a, "olle")
	must(t, e.ws.SetCompany(as(b, "olle"), "Lindö", "sv"))
	n, err := e.c.Sample(tenant.With(context.Background(), a))
	if err != nil || n < 10 {
		t.Fatalf("%d %v", n, err)
	}
	board, err := e.c.Board(ctx, "")
	must(t, err)
	in, overdue, planned := map[string]int{}, 0, 0
	for _, d := range board.Deals {
		in[d.Stage]++
		if d.Closes != "" && d.Closes < "2026-12-10" {
			overdue++
		}
		if d.Next != nil {
			planned++
		}
	}
	if len(in) != 4 || overdue == 0 || planned < 3 || planned == len(board.Deals) {
		t.Fatalf("%v %d %d", in, overdue, planned)
	}
	r, err := e.c.Report(ctx, "", "")
	must(t, err)
	for _, m := range r.Months {
		if m.Won.Count+m.Lost.Count == 0 {
			t.Errorf("nothing decided in %s", m.Month)
		}
	}
	if len(r.Reasons) < 3 || len(r.Forecast) < 2 {
		t.Errorf("%+v", r)
	}
	if n, err := e.c.DueCount(ctx); err != nil || n < 2 {
		t.Errorf("due: %d %v", n, err)
	}
	// Nothing is from the future, and everybody who works here has a part.
	kinds, owners := map[string]bool{}, map[string]bool{}
	entries, _, err := e.c.Entries(ctx, crm.Timeline{Limit: 100})
	must(t, err)
	for _, x := range entries {
		kinds[x.Kind] = true
		if x.At.After(e.clock.now()) {
			t.Errorf("%+v", x)
		}
	}
	for _, k := range []string{crm.Note, crm.Call, crm.Meeting, crm.Email, crm.Event} {
		if !kinds[k] {
			t.Errorf("no %s", k)
		}
	}
	for _, d := range board.Deals {
		owners[d.Owner] = true
	}
	if !owners["olle"] || !owners["anna"] || owners["elin"] {
		t.Errorf("owners: %v", owners)
	}
	if m := e.mail.Messages(); len(m) != 0 {
		t.Errorf("sent %v", m)
	}
	// Only into an empty CRM.
	if _, err := e.c.Sample(tenant.With(context.Background(), a)); err == nil {
		t.Error("written twice")
	}
	// In the company's language.
	_, err = e.c.Sample(tenant.With(context.Background(), b))
	must(t, err)
	if hits, _, err := e.c.Deals(as(b, "olle"), crm.DealFilter{Q: "fönster"}); err != nil || len(hits) == 0 {
		t.Errorf("%v %v", hits, err)
	}
	if hits, _, err := e.c.Deals(ctx, crm.DealFilter{Q: "fönster"}); err != nil || len(hits) != 0 {
		t.Errorf("%v %v", hits, err)
	}
}

// BenchmarkCRM has 50,000 customers, each with a deal (2,000 of them open),
// four entries and a follow-up (5,000 of them not done).
func BenchmarkCRM(b *testing.B) { start(b).measure(b) }

func (e *env) measure(bench *testing.B) {
	ctx := as(a, "olle")
	first := e.customer(ctx, "Customer 0")
	stages := e.stages(ctx)
	ids := []string{first}
	must(bench, e.db.Tx(ctx, func(tx *sql.Tx) error {
		exec := func(query string, args ...any) {
			if e.db.Dialect() == db.Postgres {
				for i := range args {
					query = strings.Replace(query, "?", "$"+strconv.Itoa(i+1), 1)
				}
			}
			_, err := tx.ExecContext(ctx, query, args...)
			must(bench, err)
		}
		day := e.clock.now()
		for i := range 50_000 {
			id, at := fmt.Sprintf("cus_%d", i), day.Add(-time.Duration(i)*time.Minute)
			if i < 50 {
				ids = append(ids, id)
			}
			status, closed, done := "open", int64(0), int64(0)
			if i >= 2000 {
				status, closed = []string{"won", "lost"}[i%2], at.UnixMilli()
			}
			if i >= 5000 {
				done = at.UnixMilli()
			}
			exec(`INSERT INTO customers (tenant_id, id, kind, name, sort_key, search, version, created_ms, updated_ms) VALUES (?, ?, 'company', ?, ?, ?, 1, ?, ?)`, a, id, "Customer "+id, "customer "+id, "customer "+id, at.UnixMilli(), at.UnixMilli())
			exec(`INSERT INTO crm_deals (tenant_id, id, customer_id, name, search, value, currency, status, stage_id, reason, closes, owner_id, version, created_ms, updated_ms, closed_ms) VALUES (?, ?, ?, ?, ?, 1000, 'SEK', ?, ?, 'price', '2026-12-20', 'olle', 1, ?, ?, ?)`,
				a, "dea_"+id, id, "Deal "+id, "deal "+id, status, stages[i%4], at.UnixMilli(), at.UnixMilli(), closed)
			for n, kind := range []string{"change", "note", "call", "change"} {
				exec(`INSERT INTO crm_entries (tenant_id, id, customer_id, deal_id, kind, body, data, author_id, at_ms, created_ms) VALUES (?, ?, ?, ?, ?, 'text', '{}', 'olle', ?, ?)`, a, fmt.Sprintf("ent_%s_%d", id, n), id, "dea_"+id, kind, at.UnixMilli(), at.UnixMilli())
			}
			exec(`INSERT INTO crm_followups (tenant_id, id, customer_id, deal_id, what, due, person_id, created_by, created_ms, done_ms) VALUES (?, ?, ?, ?, 'Call', ?, 'olle', 'olle', ?, ?)`, a, "fol_"+id, id, "dea_"+id, at.AddDate(0, 0, 10).Format(time.DateOnly), at.UnixMilli(), done)
		}
		return nil
	}))
	if e.db.Dialect() == db.Postgres { // as autovacuum does after a while
		_, err := e.db.ExecContext(ctx, "ANALYZE")
		must(bench, err)
	}
	for name, fn := range map[string]func() error{
		"board":     func() error { _, err := e.c.Board(ctx, ""); return err },
		"deals":     func() error { _, _, err := e.c.Deals(ctx, crm.DealFilter{Status: crm.Won}); return err },
		"deals far": func() error { _, _, err := e.c.Deals(ctx, crm.DealFilter{Offset: 49_900}); return err },
		"search":    func() error { _, err := e.ws.Find(ctx, "deal cus_4999"); return err },
		"activity":  func() error { _, _, err := e.c.Entries(ctx, crm.Timeline{Limit: 10}); return err },
		"timeline":  func() error { _, _, err := e.c.Entries(ctx, crm.Timeline{Customer: "cus_77"}); return err },
		"followups": func() error { _, err := e.c.FollowUps(ctx, crm.FollowUpFilter{Person: "olle"}); return err },
		"due":       func() error { _, err := e.c.DueCount(ctx); return err },
		"customers": func() error { _, err := e.c.Customers(ctx, ids); return err },
		"report":    func() error { _, err := e.c.Report(ctx, "", ""); return err },
	} {
		bench.Run(name, func(b *testing.B) {
			for b.Loop() {
				must(b, fn())
			}
		})
	}
}
