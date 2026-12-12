package i18n_test

import (
	"bytes"
	"context"
	"html/template"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/i18n"
	"github.com/iszla/tegel/tegeltest"
)

var texts = fstest.MapFS{
	"en.yaml": {Data: []byte(`
invoice.title: Invoice {{.Number}}
invoice.lines:
  one: "{{.Count}} line"
  other: "{{.Count}} lines for {{.Name}}"
invoice.only_english: Only in English
`)},
	"sv.yaml": {Data: []byte(`
invoice.title: Faktura {{.Number}}
invoice.lines:
  one: "{{.Count}} rad"
  other: "{{.Count}} rader till {{.Name}}"
`)},
}

const nb = " "

func TestTexts(t *testing.T) {
	tr := i18n.New(tegeltest.New(t), texts)
	for _, tc := range []struct{ got, want string }{
		{tr.In("sv").T("invoice.title", "Number", 42), "Faktura 42"},
		{tr.In("en").T("invoice.title", "Number", 42), "Invoice 42"},
		{tr.In("sv").N("invoice.lines", 1), "1 rad"},
		{tr.In("sv").N("invoice.lines", 3, "Name", "Åsa"), "3 rader till Åsa"},
		{tr.In("sv").T("invoice.only_english"), "Only in English"},
		{tr.In("sv").T("no.such.text"), "no.such.text"},
		{tr.In("de").T("invoice.title", "Number", 1), "Invoice 1"},
		{tr.In("sv-FI").T("invoice.title", "Number", 1), "Faktura 1"},
		{tr.In("nonsense!").T("invoice.title", "Number", 1), "Invoice 1"},
	} {
		if tc.got != tc.want {
			t.Errorf("got %q, want %q", tc.got, tc.want)
		}
	}
}

func TestFormats(t *testing.T) {
	tr := i18n.New(tegeltest.New(t), texts)
	sv, en := tr.In("sv"), tr.In("en")
	at := time.Date(2026, 3, 5, 14, 7, 0, 0, time.UTC)
	for _, tc := range []struct{ got, want string }{
		{sv.Date(at), "5 mars 2026"},
		{en.Date(at), "5 March 2026"},
		{sv.ShortDate(at), "2026-03-05"},
		{en.ShortDate(at), "05/03/2026"},
		{sv.Time(at), "14:07"},
		{sv.Number(1234567.5, 1), "1" + nb + "234" + nb + "567,5"},
		{en.Number(1234567.5, 1), "1,234,567.5"},
		{sv.Number(-5, 0), "−5"},
		{sv.Money(123450, "SEK"), "1" + nb + "234,50" + nb + "kr"},
		{en.Money(123450, "SEK"), "SEK" + nb + "1,234.50"},
		{sv.Money(-123450, "EUR"), "−1" + nb + "234,50" + nb + "€"},
		{en.Money(-123450, "EUR"), "-€1,234.50"},
		{sv.Money(5, "SEK"), "0,05" + nb + "kr"},
		{sv.Money(1234, "JPY"), "1" + nb + "234" + nb + "JPY"},
		{en.Money(9007199254740993, "SEK"), "SEK" + nb + "90,071,992,547,409.93"}, // more than a float64 holds
	} {
		if tc.got != tc.want {
			t.Errorf("got %q, want %q", tc.got, tc.want)
		}
	}
}

func TestLanguageOfARequest(t *testing.T) {
	type key struct{}
	app := tegeltest.New(t)
	tr := i18n.New(app, texts)
	tr.Ask(
		func(ctx context.Context) string { s, _ := ctx.Value(key{}).(string); return s },
		func(ctx context.Context) string {
			if v, _ := ctx.Value(key{}).(string); v == "none" {
				return ""
			}
			return "sv"
		})
	app.Routes(func(r chi.Router) {
		r.Get("/lang/{user}", func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), key{}, chi.URLParam(r, "user"))
			_, _ = w.Write([]byte(tr.For(ctx).Lang()))
		})
	})
	srv := tegeltest.Start(t, app)
	for _, tc := range []struct{ user, accept, want string }{
		{"en", "sv", "en"},                       // the user's choice
		{"unset", "en", "sv"},                    // then the tenant's
		{"none", "de, sv;q=0.8, en;q=0.5", "sv"}, // then the browser's
		{"none", "de", "en"},
		{"none", "", "en"},
	} {
		req := srv.NewRequest(http.MethodGet, "/lang/"+tc.user, nil)
		req.Header.Set("Accept-Language", tc.accept)
		if res := srv.Do(req); res.Body != tc.want {
			t.Errorf("%+v: %s", tc, res.Body)
		}
	}
	// An explicit language wins, for text that goes to someone else.
	if got := tr.For(i18n.With(context.WithValue(context.Background(), key{}, "en"), "sv")).Lang(); got != "sv" {
		t.Errorf("explicit: %s", got)
	}
}

func TestInTemplates(t *testing.T) {
	tr := i18n.New(tegeltest.New(t), texts)
	var b bytes.Buffer
	tpl := template.Must(template.New("").Parse(`{{.L.T "invoice.title" "Number" .N}} {{.L.Money 100 "SEK"}}`))
	if err := tpl.Execute(&b, map[string]any{"L": tr.In("sv"), "N": "<b>"}); err != nil || b.String() != "Faktura &lt;b&gt; 1,00"+nb+"kr" {
		t.Fatalf("%q, %v", b.String(), err)
	}
}

func TestStartupErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		env  string
		fs   []fstest.MapFS
		want string
	}{
		"broken file":     {"", []fstest.MapFS{{"en.yaml": {Data: []byte("a: [")}}}, "en.yaml"},
		"no English":      {"", []fstest.MapFS{{"sv.yaml": {Data: []byte("a: b")}}}, "en.yaml"},
		"same text twice": {"", []fstest.MapFS{texts, {"en.yaml": {Data: []byte("invoice.title: x")}}}, "invoice.title"},
		"not a language":  {"", []fstest.MapFS{texts, {"en.yaml": {Data: []byte("z: x")}, "x_y_z.yaml": {Data: []byte("z: x")}}}, "x_y_z.yaml"},
		"default unknown": {"TEGEL_I18N_DEFAULT=de", []fstest.MapFS{texts}, "de"},
		"broken template": {"", []fstest.MapFS{{"en.yaml": {Data: []byte("a: '{{.X'")}}}, "a"},
	} {
		app := tegeltest.New(t, tegeltest.WithEnv(strings.Fields(tc.env)...))
		tr := i18n.New(app, tc.fs[0])
		for _, f := range tc.fs[1:] {
			tr.Add(f)
		}
		if err := app.Err(); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Missing translations are listed, and never an error.
func TestMissingCommand(t *testing.T) {
	var out strings.Builder
	app := tegeltest.New(t, tegeltest.WithCoreOptions(core.WithArgs([]string{"i18n", "missing"}), core.WithStdout(&out)))
	i18n.New(app, texts).Add(fstest.MapFS{"en.yaml": {Data: []byte("a: b")}, "sv.yaml": {Data: []byte("old.text: x")}})
	if err := app.RunContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "sv: 2 of 4 missing\n  a\n  invoice.only_english\nsv: not used any more\n  old.text\n" {
		t.Fatalf("%q", got)
	}
}

// Texts added later work like the first ones, also in a new language.
func TestAdd(t *testing.T) {
	app := tegeltest.New(t)
	tr := i18n.New(app, texts)
	tr.Add(fstest.MapFS{"en.yaml": {Data: []byte("crm.deal: Deal")}, "sv.yaml": {Data: []byte("crm.deal: Affär")}, "de.yaml": {Data: []byte("crm.deal: Geschäft")}})
	for lang, want := range map[string]string{"en": "Deal", "sv": "Affär", "de": "Geschäft"} {
		if got := tr.In(lang).T("crm.deal"); got != want {
			t.Errorf("%s: %q", lang, got)
		}
	}
	if err := app.Err(); err != nil {
		t.Fatal(err)
	}
}
