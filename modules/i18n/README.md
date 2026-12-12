# i18n

Texts in several languages for what the server writes: mail, documents and public pages (ADR-0023). React screens have their own catalogs and don't use this module.

```go
//go:embed *.yaml
var FS embed.FS // locales/en.yaml, locales/sv.yaml

tr := i18n.New(app, locales.FS,
    i18n.WithUser(func(ctx context.Context) string { return prefs.Language(ctx) }),
    i18n.WithTenant(func(ctx context.Context) string { return settings.Language(ctx) }))

l := tr.For(ctx)          // the reader of this request
l := tr.In(customer.Lang) // somebody else: the receiver of an invoice

l.T("invoice.title", "Number", 42)            // "Faktura 42"
l.N("invoice.lines", 3)                       // "3 rader"
l.Date(due), l.ShortDate(due), l.Time(at)     // "5 mars 2026", "2026-03-05", "14:07"
l.Number(1234.5, 1), l.Money(123450, "SEK")   // "1 234,5", "1 234,50 kr" (amounts in öre)
```

In templates, pass the printer along: `{{.L.T "invoice.title" "Number" .Number}}`. `ssr` and `mail.Templates` need nothing more.

```yaml
# sv.yaml
invoice.title: Faktura {{.Number}}
invoice.lines:
  one: "{{.Count}} rad"
  other: "{{.Count}} rader"
```

## How it works

- **A file per language**, named after it. `en.yaml` is required. Add files from another package with `i18n.WithTexts(fs)`; start IDs with the package's name, since the same ID twice stops the start.
- **The language of a request:** the one set with `i18n.With(ctx, lang)`, the user's choice, the tenant's default, the browser's (`Accept-Language`), then `default`. The user and tenant are asked when the text is made, so `New` can come before authentication. A variant such as `sv-FI` gets `sv`.
- **A missing translation shows the English text** and is logged once at debug level. It never fails a request, a start or a build. An ID that doesn't exist in English either shows the ID, with a warning. `<service> i18n missing` lists what is missing and what is no longer used.
- **A text that can't be read** (a typo in `{{…}}`) stops the start.
- **Formats** exist for English and Swedish. English is British, with the day before the month; use `en-GB` with `Intl` on screens to get the same. Other languages get ISO dates and Swedish-style numbers.
- **Times** are written in the time zone they carry. Convert first: `at.In(loc)`.
- **Amounts** are whole numbers in the currency's smallest unit and never pass through a float.

## Configuration (`i18n` section)

| Key | Default | |
|---|---|---|
| `default` | `en` | the language when nothing else decides; it needs a file |
