// Package i18n translates text made on the server (mail, documents and
// public pages), settles which language a reader gets, and formats dates,
// numbers and amounts. See ADR-0023.
package i18n

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"net/http"
	"path"
	"slices"
	"strings"
	"sync"
	"text/template"

	goi18n "github.com/nicksnyder/go-i18n/v2/i18n"
	"go.yaml.in/yaml/v3"
	"golang.org/x/text/language"

	"github.com/iszla/tegel/core"
)

// Config is the section i18n.
type Config struct {
	// Default is the language when nothing else decides.
	Default string `config:"default"`
}

// Option configures New.
type Option func(*I18n)

// WithTexts adds more text files, such as another kit's. IDs must differ.
func WithTexts(fsys fs.FS) Option {
	return func(t *I18n) { t.sources = append(t.sources, fsys) }
}

// WithUser asks fn for the language the user of ctx has chosen ("": none).
func WithUser(fn func(ctx context.Context) string) Option {
	return func(t *I18n) { t.user = fn }
}

// WithTenant asks fn for the default language of the tenant of ctx ("":
// none).
func WithTenant(fn func(ctx context.Context) string) Option {
	return func(t *I18n) { t.tenant = fn }
}

// I18n holds the texts of all languages.
type I18n struct {
	cfg          Config
	log          *slog.Logger
	sources      []fs.FS
	user, tenant func(context.Context) string

	bundle  *goi18n.Bundle
	ids     map[string]map[string]bool // language → its text IDs
	langs   []language.Tag             // the default first
	matcher language.Matcher
	in      map[string]*Printer

	warned sync.Map // language and ID of texts reported missing
}

const english = "en"

// New reads texts: a YAML file per language (en.yaml, sv.yaml) with text
// IDs as keys. English is required and used where a translation is
// missing.
func New(app *core.App, texts fs.FS, opts ...Option) *I18n {
	t := &I18n{
		cfg: Config{Default: english}, log: app.Logger("i18n"), sources: []fs.FS{texts},
		bundle: goi18n.NewBundle(language.English), ids: map[string]map[string]bool{}, in: map[string]*Printer{},
	}
	for _, o := range opts {
		o(t)
	}
	t.bundle.RegisterUnmarshalFunc("yaml", yaml.Unmarshal)
	err := app.Bind("i18n", &t.cfg)
	for _, src := range t.sources {
		if err := t.load(src); err != nil {
			app.AddError(fmt.Errorf("i18n: %w", err))
		}
	}
	if t.ids[english] == nil {
		app.AddError(errors.New("i18n: no texts in en.yaml"))
		t.ids[english] = map[string]bool{}
	}
	if err == nil && t.ids[t.cfg.Default] == nil {
		app.AddError(fmt.Errorf("i18n: default language %q has no texts (there are: %s)", t.cfg.Default, strings.Join(t.Languages(), ", ")))
	}
	// The matcher falls back to its first language.
	names := slices.DeleteFunc(t.Languages(), func(l string) bool { return l == t.cfg.Default })
	for _, l := range append([]string{t.cfg.Default}, names...) {
		tag := language.Make(l)
		t.langs = append(t.langs, tag)
		t.in[l] = &Printer{t: t, lang: l, loc: goi18n.NewLocalizer(t.bundle, l, english), format: formatFor(tag)}
	}
	t.matcher = language.NewMatcher(t.langs)
	app.Use(t.remember)
	app.Command(core.Command{Name: "i18n", Usage: "i18n missing: list texts without a translation", Run: func(_ context.Context, args []string) error {
		if len(args) != 1 || args[0] != "missing" {
			return errors.New("usage: i18n missing")
		}
		_, err := app.Stdout().Write([]byte(t.missing()))
		return err
	}})
	return t
}

func (t *I18n) load(src fs.FS) error {
	files, err := fs.Glob(src, "*.yaml")
	if err != nil {
		return err
	}
	var errs []error
	for _, name := range files {
		tag, err := language.Parse(strings.TrimSuffix(path.Base(name), ".yaml"))
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: the name must be a language, like sv.yaml", name))
			continue
		}
		raw, err := fs.ReadFile(src, name)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		msgs, err := t.bundle.ParseMessageBytes(tag, raw, yaml.Unmarshal)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
			continue
		}
		lang := tag.String()
		if t.ids[lang] == nil {
			t.ids[lang] = map[string]bool{}
		}
		for _, m := range msgs {
			if t.ids[lang][m.ID] {
				errs = append(errs, fmt.Errorf("%s: text %s is defined twice", name, m.ID))
			}
			t.ids[lang][m.ID] = true
			// The library parses a text when it is first used.
			for _, form := range []string{m.Zero, m.One, m.Two, m.Few, m.Many, m.Other} {
				if _, err := template.New("").Parse(form); err != nil {
					errs = append(errs, fmt.Errorf("%s: text %s: %w", name, m.ID, err))
				}
			}
		}
	}
	return errors.Join(errs...)
}

// Languages are the ones with texts, sorted.
func (t *I18n) Languages() []string { return slices.Sorted(maps.Keys(t.ids)) }

func (t *I18n) missing() string {
	var b strings.Builder
	list := func(title string, ids []string) {
		if len(ids) > 0 {
			slices.Sort(ids)
			fmt.Fprintf(&b, "%s\n  %s\n", title, strings.Join(ids, "\n  "))
		}
	}
	en := t.ids[english]
	for _, lang := range t.Languages() {
		var gone, unused []string
		for id := range en {
			if !t.ids[lang][id] {
				gone = append(gone, id)
			}
		}
		for id := range t.ids[lang] {
			if !en[id] {
				unused = append(unused, id)
			}
		}
		list(fmt.Sprintf("%s: %d of %d missing", lang, len(gone), len(en)), gone)
		list(lang+": not used any more", unused)
	}
	if b.Len() == 0 {
		return "nothing is missing\n"
	}
	return b.String()
}

type (
	langKey   struct{}
	acceptKey struct{}
)

// remember keeps what the browser asks for; For decides later, when the
// user and the tenant are known.
func (t *I18n) remember(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a := r.Header.Get("Accept-Language"); a != "" {
			r = r.WithContext(context.WithValue(r.Context(), acceptKey{}, a))
		}
		next.ServeHTTP(w, r)
	})
}

// With sets the language of ctx, for text that goes to somebody other than
// the one making the request.
func With(ctx context.Context, lang string) context.Context {
	return context.WithValue(ctx, langKey{}, lang)
}

// For is the printer for ctx: the language set by With, the user's choice,
// the tenant's default, what the browser asks for, or the default.
func (t *I18n) For(ctx context.Context) *Printer {
	if lang, _ := ctx.Value(langKey{}).(string); lang != "" {
		return t.In(lang)
	}
	for _, ask := range []func(context.Context) string{t.user, t.tenant} {
		if ask == nil {
			continue
		}
		if p, ok := t.match(ask(ctx)); ok {
			return p
		}
	}
	accept, _ := ctx.Value(acceptKey{}).(string)
	p, _ := t.match(accept)
	return p
}

// In is the printer for a language ("sv", "sv-FI"), or for the default when
// there are no texts in it.
func (t *I18n) In(lang string) *Printer {
	p, _ := t.match(lang)
	return p
}

// match finds the best language for an Accept-Language list.
func (t *I18n) match(accept string) (*Printer, bool) {
	fallback := t.in[t.cfg.Default]
	if accept == "" {
		return fallback, false
	}
	tags, _, err := language.ParseAcceptLanguage(accept)
	if err != nil || len(tags) == 0 {
		return fallback, false
	}
	_, i, confidence := t.matcher.Match(tags...)
	if confidence == language.No {
		return fallback, false
	}
	return t.in[t.langs[i].String()], true
}

// Printer writes one language. Its methods work in templates:
// {{.L.T "invoice.title" "Number" .Number}}.
type Printer struct {
	t      *I18n
	lang   string
	loc    *goi18n.Localizer
	format format
}

// Lang is the language's tag, "sv".
func (p *Printer) Lang() string { return p.lang }

// T is the text id, with pairs of names and values for what it contains. A
// text missing in this language comes in English; one that doesn't exist
// comes as its id.
func (p *Printer) T(id string, pairs ...any) string {
	return p.localize(&goi18n.LocalizeConfig{MessageID: id, TemplateData: data(pairs)})
}

// N is T for a text that depends on a count, which it can show as
// {{.Count}}.
func (p *Printer) N(id string, count int, pairs ...any) string {
	return p.localize(&goi18n.LocalizeConfig{MessageID: id, PluralCount: count, TemplateData: data(append(pairs, "Count", count))})
}

func (p *Printer) localize(c *goi18n.LocalizeConfig) string {
	if !p.t.ids[p.lang][c.MessageID] {
		if _, seen := p.t.warned.LoadOrStore(p.lang+" "+c.MessageID, true); !seen {
			level, msg := slog.LevelDebug, "no translation"
			if !p.t.ids[english][c.MessageID] {
				level, msg = slog.LevelWarn, "no such text"
			}
			p.t.log.Log(context.Background(), level, msg, "language", p.lang, "id", c.MessageID)
		}
	}
	// A missing translation is an error and the English text.
	s, err := p.loc.Localize(c)
	if s == "" {
		if err != nil && p.t.ids[english][c.MessageID] {
			p.t.log.Warn("text not filled in", "language", p.lang, "id", c.MessageID, "err", err)
		}
		return c.MessageID
	}
	return s
}

func data(pairs []any) map[string]any {
	m := make(map[string]any, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		m[fmt.Sprint(pairs[i])] = pairs[i+1]
	}
	return m
}
