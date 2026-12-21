package customers_test

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/kits/customers/internal/customers"
	"github.com/iszla/tegel/kits/customers/internal/workspace"
	"github.com/iszla/tegel/kits/customers/locales"
	"github.com/iszla/tegel/kits/customers/migrations"
	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/automations"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/i18n"
	"github.com/iszla/tegel/modules/jobs"
	"github.com/iszla/tegel/modules/mcp"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/tenant"
	"github.com/iszla/tegel/modules/tenant/tenanttest"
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

func (p people) SearchPeople(_ context.Context, q string, limit int) ([]auth.Person, error) {
	var out []auth.Person
	for _, id := range slices.Sorted(maps.Keys(p)) {
		if len(out) < limit && strings.Contains(strings.ToLower(p[id]), strings.ToLower(q)) {
			out = append(out, auth.Person{ID: id, Name: p[id]})
		}
	}
	return out, nil
}

func (people) SignInURL() string { return "" }

const a, b = tenanttest.TenantA, tenanttest.TenantB

type env struct {
	mcp *mcp.Server
	srv *tegeltest.Server
	t   testing.TB
	db  *db.DB
	au  *automations.Automations
	ws  *workspace.Workspace
	c   *customers.Customers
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

// startOn starts a service with the companies a and b, owned by olle. In a,
// anna is staff and elin the accountant.
func startOn(t testing.TB, app *core.App, d *db.DB) *env {
	t.Helper()
	migrate.New(app, d, migrations.FS)
	e := &env{t: t, db: d}
	az := authz.New(app, d)
	e.au = automations.New(app, d, jobs.New(app, jobs.WithTenant(tenant.Lookup, tenant.With)), az, automations.WithQueueOptions(jobs.PollInterval(5*time.Millisecond)))
	tenants := tenant.New(app)
	tokens := auth.NewTokens(app, d)
	auth.New(app, tokens)
	e.mcp = mcp.New(app, tokens)
	e.ws = workspace.New(app, workspace.Deps{
		MCP: e.mcp, DB: d, Authz: az, Tenants: tenants, Texts: i18n.New(app, locales.FS), Rules: e.au,
		People: people{"olle": "Olle", "anna": "Anna", "elin": "Elin"},
	})
	e.c = customers.New(app, e.ws)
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
	app := tegeltest.New(t, tegeltest.WithEnv(
		"TEGEL_DB_PATH="+filepath.Join(t.TempDir(), "test.db"),
		"TEGEL_TENANT_MODE=path", "TEGEL_TENANT_TENANTS="+a+","+b))
	return startOn(t, app, sqlite.New(app))
}

func (e *env) add(ctx context.Context, x customers.Customer) string {
	e.t.Helper()
	if x.Kind == "" {
		x.Kind = customers.KindCompany
	}
	id, err := e.c.Create(ctx, x)
	must(e.t, err)
	return id
}

func (e *env) get(ctx context.Context, id string) customers.Customer {
	e.t.Helper()
	x, err := e.c.Get(ctx, id)
	must(e.t, err)
	return x
}

// names lists the names f finds.
func (e *env) names(ctx context.Context, f customers.Filter) string {
	e.t.Helper()
	list, total, err := e.c.List(ctx, f)
	must(e.t, err)
	var out []string
	for _, x := range list {
		out = append(out, x.Name)
	}
	if f.Limit == 0 && total != len(list) {
		e.t.Fatalf("total %d of %d", total, len(list))
	}
	return strings.Join(out, ", ")
}

// every goes through all a customer can do; also run on Postgres.
func (e *env) every() {
	t, ctx := e.t, as(a, "anna")
	e.automate()
	must(t, e.c.SetFields(as(a, "olle"), []customers.Field{{Name: "Windows", Kind: customers.FieldNumber}, {Name: "Area", Kind: customers.FieldChoice, Choices: []string{"North", "South", "north"}}}))
	fields, err := e.c.Fields(ctx)
	must(t, err)
	if len(fields) != 2 || !slices.Equal(fields[1].Choices, []string{"North", "South"}) {
		t.Fatalf("%+v", fields)
	}
	id := e.add(ctx, customers.Customer{
		Name: " Brf  Åsen ", Number: "5599990008", VATNumber: "se 559999-0008 01", Email: "Info@Asen.example", Phone: "018-12 34 56", Website: "asen.example",
		City: "Uppsala", Owner: "anna", Tags: []string{"VIP", "vip", " new  "}, Values: map[string]string{fields[0].ID: "1 200,5", fields[1].ID: "south"},
		Contacts: []customers.Contact{{Name: "Örjan Öst", Email: "orjan@asen.example", Phone: "070-111 22 33"}},
	})
	x := e.get(ctx, id)
	if x.Name != "Brf Åsen" || x.Number != "559999-0008" || x.VATNumber != "SE559999000801" || x.Email != "info@asen.example" || x.Website != "https://asen.example" || x.Country != "SE" ||
		!slices.Equal(x.Tags, []string{"new", "vip"}) || x.Values[fields[0].ID] != "1200.5" || x.Values[fields[1].ID] != "South" || len(x.Contacts) != 1 || x.Version != 1 {
		t.Fatalf("%+v", x)
	}
	e.add(ctx, customers.Customer{Name: "Ädla Verken"})
	e.add(ctx, customers.Customer{Name: "Zeta", Country: "NO", Number: "999 888"})
	e.add(ctx, customers.Customer{Name: "eva Berg", Kind: customers.KindPerson, Tags: []string{"vip"}})
	for _, c := range []struct {
		f    customers.Filter
		want string
	}{
		{customers.Filter{}, "Brf Åsen, eva Berg, Zeta, Ädla Verken"},
		{customers.Filter{Kind: "person"}, "eva Berg"},
		{customers.Filter{Tag: "VIP"}, "Brf Åsen, eva Berg"},
		{customers.Filter{Owner: "anna"}, "Brf Åsen"},
		{customers.Filter{Q: "ÅSEN"}, "Brf Åsen"},
		{customers.Filter{Q: "uppsala brf"}, "Brf Åsen"},
		{customers.Filter{Q: "örjan"}, "Brf Åsen"},
		{customers.Filter{Q: "0701112"}, "Brf Åsen"},
		{customers.Filter{Q: "559999000"}, "Brf Åsen"},
		{customers.Filter{Q: "%"}, ""},
		{customers.Filter{Tag: "vip", Q: "eva", Kind: "person"}, "eva Berg"},
		{customers.Filter{Limit: 1, Offset: 1}, "eva Berg"},
	} {
		if got := e.names(ctx, c.f); got != c.want {
			t.Errorf("%+v: %q, want %q", c.f, got, c.want)
		}
	}

	x.Name, x.Tags, x.Values = "Brf Åsen 2", []string{"old"}, nil
	must(t, e.c.Update(ctx, x))
	refused(t, e.c.Update(ctx, x), "customers.changed") // from the old version
	if y := e.get(ctx, id); y.Name != "Brf Åsen 2" || y.Version != 2 || !slices.Equal(y.Tags, []string{"old"}) || len(y.Values) != 0 || len(y.Contacts) != 1 {
		t.Fatalf("%+v", y)
	}
	if got := e.names(ctx, customers.Filter{Q: "örjan"}); got != "Brf Åsen 2" {
		t.Fatalf("contacts left the search: %q", got)
	}

	for _, like := range []customers.Customer{{Name: "brf  åsen 2"}, {Email: "INFO@asen.example"}, {Number: "559999-0008"}} {
		if l, err := e.c.Like(ctx, like); err != nil || len(l) != 1 || l[0].ID != id {
			t.Errorf("like %+v: %+v %v", like, l, err)
		}
	}
	if l, err := e.c.Like(ctx, customers.Customer{Name: "Brf"}); err != nil || len(l) != 0 {
		t.Errorf("%+v %v", l, err)
	}

	con, err := e.c.SetContact(ctx, id, customers.Contact{Name: "Ali Ek", Title: "Caretaker"})
	must(t, err)
	_, err = e.c.SetContact(ctx, id, customers.Contact{ID: con, Name: "Ali Eklund"})
	must(t, err)
	if groups, err := e.ws.Find(ctx, "eklund"); err != nil || len(groups) != 2 || groups[1].Kind != "contact" || groups[1].Hits[0] != (workspace.Hit{Title: "Ali Eklund", Detail: "Brf Åsen 2", Path: "customers/" + id}) {
		t.Fatalf("%+v %v", groups, err)
	}
	must(t, e.c.Erase(ctx, id, con))
	if got := e.names(ctx, customers.Filter{Q: "eklund"}); got != "" {
		t.Fatalf("a removed contact is still found: %q", got)
	}

	must(t, e.c.Archive(ctx, id, true))
	if got := e.names(ctx, customers.Filter{Archived: true}); got != "Brf Åsen 2" {
		t.Fatal(got)
	}
	must(t, e.c.Archive(ctx, id, false))

	var file strings.Builder
	must(t, e.c.Export(ctx, &file, customers.Filter{}))
	if n := strings.Count(file.String(), "\n"); n != 5 {
		t.Fatalf("%d lines:\n%s", n, file.String())
	}
	if tags, err := e.c.Tags(ctx); err != nil || !slices.Equal(tags, []string{"old", "vip"}) {
		t.Fatalf("%v %v", tags, err)
	}
	must(t, e.c.SetFields(as(a, "olle"), fields[1:]))
	must(t, e.c.Erase(as(a, "olle"), id, ""))
	for _, table := range []string{"customers", "customers_contacts", "customers_tags", "customers_values"} {
		var n int
		col := "customer_id"
		if table == "customers" {
			col = "id"
		}
		must(t, e.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table+` WHERE `+col+` = '`+id+`'`).Scan(&n)) //nolint:gosec // test ids
		if n != 0 {
			t.Errorf("%s still has %d rows", table, n)
		}
	}
	if _, err := e.c.Get(ctx, id); !errors.Is(err, workspace.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestEverything(t *testing.T) { start(t).every() }

func TestRefusesWhatCantBeRight(t *testing.T) {
	e := start(t)
	for text, x := range map[string]customers.Customer{
		"customers.name_length":   {Name: " "},
		"customers.number":        {Name: "x", Number: "559999-0009"},
		"customers.vat_number":    {Name: "x", VATNumber: "SE1"},
		"customers.email":         {Name: "x", Email: "x"},
		"customers.phone":         {Name: "x", Phone: "ring!"},
		"customers.website":       {Name: "x", Website: "javascript://x.example/%0aalert(1)"},
		"customers.country":       {Name: "x", Country: "Sweden"},
		"customers.owner":         {Name: "x", Owner: "nobody"},
		"customers.tag":           {Name: "x", Tags: []string{"a,b"}},
		"customers.no_such_field": {Name: "x", Values: map[string]string{"nope": "1"}},
		"customers.number_person": {Name: "x", Kind: customers.KindPerson, Number: "559999-0008"},
		"customers.language":      {Name: "x", Language: "xx"},
	} {
		if x.Kind == "" {
			x.Kind = customers.KindCompany
		}
		_, err := e.c.Create(as(a, "anna"), x)
		refused(t, err, text)
	}
}

func TestRoles(t *testing.T) {
	e := start(t)
	owner, staff, accountant, stranger := as(a, "olle"), as(a, "anna"), as(a, "elin"), as(b, "anna")
	id := e.add(staff, customers.Customer{Name: "Acme"})
	e.get(accountant, id)
	for name, err := range map[string]error{
		"accountant edits":    e.c.Archive(accountant, id, true),
		"accountant imports":  second(e.c.Import(accountant, customers.Import{})),
		"staff erases":        e.c.Erase(staff, id, ""),
		"staff takes out":     second(e.c.About(staff, id, "")),
		"staff sets fields":   e.c.SetFields(staff, nil),
		"another company's":   second(e.c.Get(stranger, id)),
		"another's list":      func() error { _, _, err := e.c.List(stranger, customers.Filter{}); return err }(),
		"another's CSV":       e.c.Export(stranger, &strings.Builder{}, customers.Filter{}),
		"another's duplicate": second(e.c.Like(stranger, customers.Customer{Name: "Acme"})),
	} {
		if !errors.Is(err, workspace.ErrForbidden) {
			t.Errorf("%s: %v", name, err)
		}
	}
	must(t, e.c.Erase(owner, id, ""))
}

func second[T any](_ T, err error) error { return err }

func TestTenantIsolation(t *testing.T) {
	e := start(t)
	in := func(ctx context.Context) context.Context { return as(tenant.From(ctx), "olle") }
	tenanttest.Schema(t, e.db, "customers", "customers_contacts", "customers_tags", "customers_fields", "customers_values")
	var id, contact string
	list := func(f customers.Filter) tenanttest.Probe {
		return func(ctx context.Context) (bool, error) {
			_, n, err := e.c.List(in(ctx), f)
			return n > 0, err
		}
	}
	found := func(err error) (bool, error) {
		if errors.Is(err, workspace.ErrNotFound) {
			return false, nil
		}
		return err == nil, err
	}
	tenanttest.Isolation(t, func(ctx context.Context) error {
		must(t, e.c.SetFields(in(ctx), []customers.Field{{Name: "F", Kind: customers.FieldText}}))
		id = e.add(in(ctx), customers.Customer{Name: "Acme", Email: "a@acme.example", Tags: []string{"vip"}, Contacts: []customers.Contact{{Name: "Ali"}}})
		contact = e.get(in(ctx), id).Contacts[0].ID
		return nil
	}, map[string]tenanttest.Probe{
		"list":    list(customers.Filter{}),
		"search":  list(customers.Filter{Q: "acme"}),
		"tag":     list(customers.Filter{Tag: "vip"}),
		"get":     func(ctx context.Context) (bool, error) { return found(second(e.c.Get(in(ctx), id))) },
		"about":   func(ctx context.Context) (bool, error) { return found(second(e.c.About(in(ctx), id, contact))) },
		"archive": func(ctx context.Context) (bool, error) { return found(e.c.Archive(in(ctx), id, false)) },
		"contact": func(ctx context.Context) (bool, error) {
			return found(second(e.c.SetContact(in(ctx), id, customers.Contact{ID: contact, Name: "Ali"})))
		},
		"fields": func(ctx context.Context) (bool, error) { f, err := e.c.Fields(in(ctx)); return len(f) > 0, err },
		"tags":   func(ctx context.Context) (bool, error) { f, err := e.c.Tags(in(ctx)); return len(f) > 0, err },
		"like": func(ctx context.Context) (bool, error) {
			l, err := e.c.Like(in(ctx), customers.Customer{Name: "Acme"})
			return len(l) > 0, err
		},
		"find": func(ctx context.Context) (bool, error) { g, err := e.ws.Find(in(ctx), "ali"); return len(g) > 0, err },
		"import": func(ctx context.Context) (bool, error) {
			r, err := e.c.Import(in(ctx), customers.Import{File: "Name\nAcme", To: []string{"name"}, Try: true})
			return r.Doubles > 0, err
		},
		"export": func(ctx context.Context) (bool, error) {
			var s strings.Builder
			err := e.c.Export(in(ctx), &s, customers.Filter{})
			return strings.Contains(s.String(), "Acme"), err
		},
	})
}

// A name can say that it is a company, when the file has no number for it.
func TestImportTellsCompaniesByTheirNames(t *testing.T) {
	e := start(t)
	ctx := as(a, "anna")
	_, err := e.c.Import(ctx, customers.Import{
		File: "Name;Number\nSala Glas AB;\nBrf Kvarnen;\nNorth Ltd.;\nEva Berg;\nAbbe Incander;\nPer Ek;\n",
		To:   []string{"name", "number"},
	})
	must(t, err)
	if got := e.names(ctx, customers.Filter{Kind: "person"}); got != "Abbe Incander, Eva Berg, Per Ek" {
		t.Fatal(got)
	}
}

func TestImport(t *testing.T) {
	e := start(t)
	ctx := i18n.With(as(a, "anna"), "sv")
	must(t, e.c.SetFields(as(a, "olle"), []customers.Field{{Name: "Fönster", Kind: customers.FieldNumber}}))
	e.add(ctx, customers.Customer{Name: "Finns Redan AB"})
	file := "\ufeffKundnamn;Orgnr;E-post;Fönster;Fax;Kontaktperson\r\n" +
		"Nya AB;5599990008;ny@nya.example;12;1;\"Holm; Karin\"\r\n" +
		"Fel AB;123;;;;\r\n" +
		"finns redan ab;;;;;\r\n" +
		"Eva Berg;;eva@berg.example;;;\r\n" +
		"Eva igen;;EVA@berg.example;;;\r\n"
	cols, rows, err := e.c.ReadColumns(ctx, file)
	must(t, err)
	var to []string
	for _, c := range cols {
		to = append(to, c.To)
	}
	if rows != 5 || len(to) != 6 || to[0] != "name" || to[1] != "number" || to[2] != "email" || !strings.HasPrefix(to[3], "field:") || to[4] != "" || to[5] != "contact_name" || cols[2].Example != "ny@nya.example" {
		t.Fatalf("%d %+v", rows, cols)
	}
	want := func(r customers.ImportResult, err error) {
		t.Helper()
		must(t, err)
		if r.Added != 2 || r.Problems != 1 || r.Doubles != 2 || len(r.Rows) != 3 || r.Rows[0].Row != 3 || !strings.HasPrefix(r.Rows[0].Problem, "Organisationsnumret") || r.Rows[1].Same != "Finns Redan AB" || r.Rows[2].Same != "Eva Berg" {
			t.Fatalf("%+v", r)
		}
	}
	want(e.c.Import(ctx, customers.Import{File: file, To: to, Try: true}))
	if got := e.names(ctx, customers.Filter{}); got != "Finns Redan AB" {
		t.Fatalf("a trial added %q", got)
	}
	want(e.c.Import(ctx, customers.Import{File: file, To: to}))
	if got := e.names(ctx, customers.Filter{Kind: "person"}); got != "Eva Berg" {
		t.Fatal(got)
	}
	if got := e.names(ctx, customers.Filter{Q: "karin"}); got != "Nya AB" {
		t.Fatal(got)
	}
	_, err = e.c.Import(ctx, customers.Import{File: file, To: []string{"email"}})
	refused(t, err, "customers.import_name")
	_, err = e.c.Import(ctx, customers.Import{File: file, To: []string{"name", "name"}})
	refused(t, err, "customers.import_columns")
	_, _, err = e.c.ReadColumns(ctx, "Name\n"+strings.Repeat("x\n", 10_001))
	refused(t, err, "customers.import_rows")
	_, _, err = e.c.ReadColumns(ctx, "")
	refused(t, err, "customers.import_empty")
}

// What is exported can be imported again, in both languages, and no cell
// is a formula to a spreadsheet.
func TestExportComesBack(t *testing.T) {
	for _, lang := range []string{"en", "sv"} {
		e := start(t)
		ctx := i18n.With(as(a, "olle"), lang)
		must(t, e.c.SetFields(ctx, []customers.Field{{Name: "Note", Kind: customers.FieldText}}))
		f, err := e.c.Fields(ctx)
		must(t, err)
		e.add(ctx, customers.Customer{Name: "=HYPERLINK(\"http://x\")", Kind: customers.KindPerson, Phone: "+46 70 111", City: "Å, Ä; Ö", Tags: []string{"x", "y"}, Values: map[string]string{f[0].ID: "@cmd"}, Contacts: []customers.Contact{{Name: "Ali", Title: "Boss"}}})
		var file strings.Builder
		must(t, e.c.Export(ctx, &file, customers.Filter{}))
		if s := file.String(); strings.Contains(s, "\n\"=") || !strings.Contains(s, "'@cmd") || !strings.Contains(s, "+46 70 111") || strings.Contains(s, "'+46") {
			t.Fatalf("%s", s)
		}
		x, _, err := e.c.List(ctx, customers.Filter{})
		must(t, err)
		old := e.get(ctx, x[0].ID)
		must(t, e.c.Erase(ctx, old.ID, ""))
		cols, _, err := e.c.ReadColumns(ctx, file.String())
		must(t, err)
		var to []string
		for _, c := range cols {
			if c.To == "" {
				t.Errorf("%s: %q isn't recognised", lang, c.Name)
			}
			to = append(to, c.To)
		}
		r, err := e.c.Import(ctx, customers.Import{File: file.String(), To: to})
		if err != nil || r.Added != 1 {
			t.Fatalf("%+v %v", r, err)
		}
		x, _, err = e.c.List(ctx, customers.Filter{})
		must(t, err)
		got := e.get(ctx, x[0].ID)
		if got.Name != old.Name || got.Kind != old.Kind || got.Phone != old.Phone || got.City != old.City || !slices.Equal(got.Tags, old.Tags) || !maps.Equal(got.Values, old.Values) || got.Contacts[0].Title != "Boss" {
			t.Errorf("%+v\n%+v", got, old)
		}
	}
}

// Other kits add their part to what is taken out, erase theirs with the
// customer, and can refuse when records must be kept.
func TestOtherKitsRecords(t *testing.T) {
	e := start(t)
	ctx := as(a, "olle")
	keep, erased := true, ""
	e.c.Hold(customers.Records{
		Name:   "invoices",
		Export: func(_ context.Context, _, contact string) (any, error) { return []string{"F1" + contact}, nil },
		Keep: func(context.Context, *sql.Tx, string, string) error {
			if keep {
				return workspace.Refuse(workspace.ErrConflict, "invoices.kept")
			}
			return nil
		},
		Erase: func(_ context.Context, _ *sql.Tx, customer, _ string) error { erased = customer; return nil },
	})
	id := e.add(ctx, customers.Customer{Name: "Acme"})
	if all, err := e.c.About(ctx, id, ""); err != nil || all["customer"] == nil || all["invoices"].([]string)[0] != "F1" { //nolint:errcheck // a panic fails the test
		t.Fatalf("%+v %v", all, err)
	}
	refused(t, e.c.Erase(ctx, id, ""), "invoices.kept")
	if e.get(ctx, id); erased != "" {
		t.Fatal("erased although records must be kept")
	}
	keep = false
	must(t, e.c.Erase(ctx, id, ""))
	if erased != id {
		t.Fatalf("erased %q", erased)
	}
}

// Another kit hears of every change inside its transaction, and can stop it.
func TestChangesAreAnnounced(t *testing.T) {
	e := start(t)
	ctx := as(a, "olle")
	var heard []string
	var at time.Time
	var stop error
	e.c.OnChange(func(_ context.Context, _ *sql.Tx, ch customers.Change) error {
		heard, at = append(heard, ch.Action+" "+ch.Name), ch.At
		return stop
	})
	id := e.add(ctx, customers.Customer{Name: "Acme", Created: time.UnixMilli(1_700_000_000_000)})
	if x := e.get(ctx, id); x.Created.UnixMilli() != 1_700_000_000_000 || !at.Equal(x.Created) {
		t.Fatalf("added earlier: %v %v", x.Created, at)
	}
	con, err := e.c.SetContact(ctx, id, customers.Contact{Name: "Ali"})
	must(t, err)
	must(t, e.c.Erase(ctx, id, con))
	x := e.get(ctx, id)
	x.Name = "Acme 2"
	must(t, e.c.Update(ctx, x))
	must(t, e.c.Archive(ctx, id, true))
	must(t, e.c.Archive(ctx, id, false))
	if names, err := e.c.Names(ctx, []string{id, "nope"}); err != nil || !maps.Equal(names, map[string]string{id: "Acme 2"}) {
		t.Fatalf("%v %v", names, err)
	}
	stop = errors.New("no")
	if err := e.c.Erase(ctx, id, ""); !errors.Is(err, stop) {
		t.Fatal(err)
	}
	e.get(ctx, id)
	stop = nil
	must(t, e.c.Erase(ctx, id, ""))
	if want := []string{"created Acme", "updated Acme", "updated Acme", "updated Acme 2", "archived Acme 2", "restored Acme 2", "erased Acme 2", "erased Acme 2"}; !slices.Equal(heard, want) {
		t.Fatalf("%q", heard)
	}
}

func BenchmarkCustomers(b *testing.B) { start(b).measure(b) }

func (e *env) measure(bench *testing.B) {
	ctx := as(a, "olle")
	for part := range 5 {
		var file strings.Builder
		file.WriteString("Name,Email,City,Contact\n")
		for i := range 10_000 {
			n := strconv.Itoa(part*10_000 + i)
			file.WriteString("Customer " + n + ",c" + n + "@x.example,Uppsala,Person " + n + "\n")
		}
		_, err := e.c.Import(ctx, customers.Import{File: file.String(), To: []string{"name", "email", "city", "contact_name"}})
		must(bench, err)
	}
	for name, fn := range map[string]func() error{
		"list":   func() error { _, _, err := e.c.List(ctx, customers.Filter{}); return err },
		"far":    func() error { _, _, err := e.c.List(ctx, customers.Filter{Offset: 49_900}); return err },
		"filter": func() error { _, _, err := e.c.List(ctx, customers.Filter{Q: "person 4999"}); return err },
		"search": func() error { _, err := e.ws.Find(ctx, "person 4999"); return err },
		"broad":  func() error { _, err := e.ws.Find(ctx, "person"); return err },
		"like": func() error {
			_, err := e.c.Like(ctx, customers.Customer{Name: "Customer 7", Email: "c8@x.example"})
			return err
		},
	} {
		bench.Run(name, func(b *testing.B) {
			for b.Loop() {
				must(b, fn())
			}
		})
	}
}
