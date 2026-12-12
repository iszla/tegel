// Package crm follows a business's deals: a board, a timeline per customer,
// follow-ups with reminders, email and reports. It is part of the workspace
// and uses the customers kit's records.
package crm

import (
	"context"
	"crypto/rand"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // for crm.time_zone in images without zone files

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/kits/crm/internal/customers"
	"github.com/iszla/tegel/kits/crm/internal/workspace"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/i18n"
	"github.com/iszla/tegel/modules/inbox"
	"github.com/iszla/tegel/modules/jobs"
	"github.com/iszla/tegel/modules/live"
	"github.com/iszla/tegel/modules/mail"
	"github.com/iszla/tegel/modules/storage"
	"github.com/iszla/tegel/modules/tenant"
	"github.com/iszla/tegel/modules/webhooks"
)

// Permissions. Stages, templates and webhooks need workspace.PermAdmin.
const (
	PermView = "crm.view"
	PermEdit = "crm.edit"
)

// Topic is the live topic every change is published on. Its events say what
// changed: deal.changed, followup.changed, entry.changed, stages.changed.
const Topic = "crm"

// Config is the crm section.
type Config struct {
	// Currency is what new deals are in, and what reports start with.
	Currency string `config:"currency"`
	// TimeZone decides when a day begins and ends.
	TimeZone string `config:"time_zone"`
	// RemindAt is the hour, in TimeZone, from which people are reminded of
	// the day's follow-ups.
	RemindAt int `config:"remind_at"`
	// URL is where the service is reached, https://crm.example.com, for
	// links in email. In tenant host mode the tenant's host is used.
	URL string `config:"url"`
}

var currencyForm = regexp.MustCompile(`^[A-Z]{3}$`)

// Validate checks the configuration.
func (c Config) Validate() error {
	var errs []error
	if !currencyForm.MatchString(c.Currency) {
		errs = append(errs, errors.New("currency must be three letters, such as SEK"))
	}
	if _, err := time.LoadLocation(c.TimeZone); err != nil || c.TimeZone == "" {
		errs = append(errs, fmt.Errorf("time_zone %q is unknown", c.TimeZone))
	}
	if c.RemindAt < 0 || c.RemindAt > 23 {
		errs = append(errs, errors.New("remind_at must be an hour, 0 to 23"))
	}
	if c.URL != "" && !strings.HasPrefix(c.URL, "https://") && !strings.HasPrefix(c.URL, "http://") {
		errs = append(errs, errors.New("url must start with https://"))
	}
	return errors.Join(errs...)
}

// Deps are what the CRM runs on, all required. The workspace needs its
// Inbox and Live.
type Deps struct {
	Workspace *workspace.Workspace
	Customers *customers.Customers
	Jobs      *jobs.Jobs
	Mail      *mail.Mail
	Files     *storage.Dir
	Webhooks  *webhooks.Webhooks
}

// CRM is the wired kit.
type CRM struct {
	ws    *workspace.Workspace
	cust  *customers.Customers
	db    *db.DB
	mail  *mail.Mail
	files *storage.Dir
	hooks *webhooks.Webhooks
	live  *live.Live
	inbox *inbox.Inbox
	log   *slog.Logger
	now   func() time.Time
	cfg   Config
	zone  *time.Location
	ready sync.Map // tenant → true once it has stages
}

// Option changes how New sets up the CRM.
type Option func(*CRM)

// WithClock replaces the clock, for tests and sample data.
func WithClock(now func() time.Time) Option { return func(c *CRM) { c.now = now } }

//go:embed locales/*.yaml
var locales embed.FS

// New wires the CRM into the workspace.
func New(app *core.App, d Deps, opts ...Option) *CRM {
	c := &CRM{cfg: Config{Currency: "SEK", TimeZone: "Europe/Stockholm", RemindAt: 7}, log: app.Logger("crm"), now: time.Now, zone: time.UTC}
	for _, o := range opts {
		o(c)
	}
	if err := app.Bind("crm", &c.cfg); err != nil {
		return c // app.Run reports it
	}
	if z, err := time.LoadLocation(c.cfg.TimeZone); err == nil {
		c.zone = z
	}
	if d.Workspace == nil || d.Customers == nil || d.Jobs == nil || d.Mail == nil || d.Files == nil || d.Webhooks == nil || d.Workspace.Inbox == nil || d.Workspace.Live == nil {
		app.AddError(errors.New("crm: every field of Deps is required, and the workspace's Inbox and Live"))
		return c
	}
	c.ws, c.cust, c.mail, c.files, c.hooks = d.Workspace, d.Customers, d.Mail, d.Files, d.Webhooks
	c.db, c.live, c.inbox = c.ws.DB, c.ws.Live, c.ws.Inbox

	c.ws.AddTexts(locales)
	c.ws.Allow(workspace.Staff, PermView, PermEdit)
	c.ws.Search(workspace.Source{Kind: "deal", Perm: PermView, Find: c.find})
	c.live.Topics(live.Family{Prefix: Topic, ViewPermission: PermView})
	c.inbox.Kinds(inbox.Kind{ID: kindAssigned, Name: "Follow-ups given to you"}, inbox.Kind{ID: kindDue, Name: "Follow-ups due today"})
	c.inbox.Source("followup:", c.resolveFollowUps)
	c.cust.OnChange(c.customerChanged)
	c.cust.Hold(customers.Records{Name: "crm", Export: c.about, Erase: c.erase})
	c.wireAutomations()
	c.wireTools()
	d.Jobs.Every("crm.remind", 10*time.Minute, c.Remind)
	d.Jobs.Every("crm.clean-files", 6*time.Hour, c.CleanFiles)
	app.Command(core.Command{Name: "crm", Usage: "crm sample [<tenant>]: fill an empty CRM with made-up customers and deals", WithHooks: true, Run: func(ctx context.Context, args []string) error {
		return c.command(ctx, app.Stdout(), args)
	}})
	if c.ws.API != nil {
		c.registerAPI(c.ws.API)
		app.Routes(c.uploadRoute)
	}
	return c
}

var placeholder = regexp.MustCompile(`\$\d+`)

// q rewrites $n placeholders for SQLite. They must appear in argument
// order, each once.
func (c *CRM) q(query string) string {
	if c.db.Dialect() == db.Postgres {
		return query
	}
	return placeholder.ReplaceAllString(query, "?")
}

func newID(prefix string) string { return prefix + strings.ToLower(rand.Text()) }

func tenantOf(ctx context.Context) string { return tenant.From(ctx) }

func refuse(text string, pairs ...any) error {
	return workspace.Refuse(workspace.ErrInvalid, text, pairs...)
}

// like is a LIKE pattern for text containing s. Use with ESCAPE '\'.
func like(s string) string {
	return "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.ToLower(s)) + "%"
}

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type scanner interface{ Scan(dest ...any) error }

// scan runs query and calls each for every row.
func (c *CRM) scan(ctx context.Context, q querier, query string, args []any, each func(rows *sql.Rows) error) error {
	rows, err := q.QueryContext(ctx, c.q(query), args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := each(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (c *CRM) exec(ctx context.Context, tx *sql.Tx, query string, args ...any) error {
	_, err := tx.ExecContext(ctx, c.q(query), args...)
	return err
}

// in is "$2, $3, …" for values, which are added to args.
func (c *CRM) in(args []any, values []string) (string, []any) {
	marks := make([]string, len(values))
	for i, v := range values {
		args = append(args, v)
		marks[i] = fmt.Sprintf("$%d", len(args))
	}
	return strings.Join(marks, ", "), args
}

// may checks the caller's permission, and gives a new tenant its stages.
func (c *CRM) may(ctx context.Context, perm string) error {
	if err := c.ws.Can(ctx, perm); err != nil {
		return err
	}
	return c.ensure(ctx)
}

// today is the date where the business is.
func (c *CRM) today() string { return c.now().In(c.zone).Format(time.DateOnly) }

func checkDate(s string) error {
	if _, err := time.Parse(time.DateOnly, s); err != nil {
		return refuse("crm.date")
	}
	return nil
}

// checkPerson refuses somebody who isn't a member of the company.
func (c *CRM) checkPerson(ctx context.Context, id string) error {
	ok, err := c.ws.Authz.IsMember(ctx, id)
	if err == nil && !ok {
		err = refuse("crm.person")
	}
	return err
}

// tell announces a change inside its transaction: to open screens, and to
// webhooks as event with data. An empty event is for the screens only.
func (c *CRM) tell(ctx context.Context, tx *sql.Tx, live string, id, event string, data any) error {
	seq, err := c.publish(ctx, tx, live, id)
	if err != nil || event == "" {
		return err
	}
	return c.hooks.Emit(ctx, tx, webhooks.Event{Name: event, Scope: authz.All, Sequence: seq}, func(context.Context, string) (any, error) { return data, nil })
}

func (c *CRM) publish(ctx context.Context, tx *sql.Tx, kind, id string) (int64, error) {
	return c.live.Publish(ctx, tx, Topic, "company", live.Event{Type: kind, ID: id})
}

// companyTexts are in the company's language, for what everybody sees.
func (c *CRM) companyTexts(ctx context.Context) (*i18n.Printer, error) {
	company, err := c.ws.Company(ctx)
	if err != nil {
		return nil, err
	}
	if company.Language == "" {
		return c.ws.Texts.For(ctx), nil
	}
	return c.ws.Texts.In(company.Language), nil
}

// url is the address of a page in the workspace, or "" when the service
// doesn't know its own.
func (c *CRM) url(ctx context.Context, path string) string {
	base := c.ws.Tenants.Base(tenantOf(ctx))
	if strings.HasPrefix(base, "//") {
		return "https:" + base + "/app/" + path
	}
	if c.cfg.URL == "" {
		return ""
	}
	return strings.TrimRight(c.cfg.URL, "/") + base + "/app/" + path
}

func jsonText(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err) // strings only
	}
	return string(b)
}
