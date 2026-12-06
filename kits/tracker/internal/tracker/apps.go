package tracker

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/inbox"
	"github.com/iszla/tegel/modules/tenant"
	"github.com/iszla/tegel/modules/webhooks"
)

// Apps (ADR-0013) are integrations installed per tenant: a manifest, a
// role granted to the subject "app:<id>" on the whole tenant or on some
// projects, a tenant-bound API token, and optionally a webhook. They use
// the public API like anyone else and are not members of the tenant.

// KindAppDisabled tells an app's installer its webhook was switched off.
const KindAppDisabled = "tracker.app.disabled"

// AppEvents lists the webhook event names apps may subscribe to.
func AppEvents() []string { return []string{"task.created", "task.updated", "comment.created"} }

var appIDPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,31}$`)

// AppManifest describes an app to install.
type AppManifest struct {
	// ID is the app's name in subjects and URLs: lowercase letters,
	// digits and "-", 2 to 32 characters ("github").
	ID, Name, Description, Homepage string
	// Role is granted to "app:<id>": a role with only tracker permissions,
	// all of which the installer holds on every scope it is granted on.
	Role string
	// Projects (ids or keys) limit the role to those projects; empty
	// grants it on the whole tenant.
	Projects []string
	// WebhookURL receives Events (names, or prefixes ending in "*").
	WebhookURL string
	Events     []string
}

// App is an installed app.
type App struct {
	AppManifest
	InstalledBy string
	Installed   time.Time
	// Webhook is the state of the app's subscription; nil without one.
	Webhook *AppWebhook
}

// AppWebhook is the delivery state of an app's webhook.
type AppWebhook struct {
	ID             string
	Enabled        bool
	DisabledReason string
	FailingSince   time.Time
	LastSuccess    time.Time
}

// InstalledApp is an app as installed, with its token and webhook secret:
// both are shown only here.
type InstalledApp struct {
	App           App
	Token, Secret string
}

func appSubject(id string) string { return "app:" + id }

// appPrincipal is the principal an app's token authenticates as.
func appPrincipal(id string) auth.Principal {
	return auth.Principal{Subject: appSubject(id), Attrs: map[string]string{authz.SubjectAttr: appSubject(id)}}
}

func (t *Tracker) checkManifest(ctx context.Context, m *AppManifest) error {
	m.ID, m.Name = strings.TrimSpace(m.ID), strings.TrimSpace(m.Name)
	switch {
	case !appIDPattern.MatchString(m.ID):
		return fmt.Errorf("%w: app id %q: lowercase letters, digits and -, 2 to 32 characters", ErrInvalid, m.ID)
	case m.Name == "" || len(m.Name) > 100:
		return fmt.Errorf("%w: an app needs a name of at most 100 characters", ErrInvalid)
	case m.Role == authz.Owner:
		return fmt.Errorf("%w: apps can't be owners", ErrInvalid)
	case (m.WebhookURL == "") != (len(m.Events) == 0):
		return fmt.Errorf("%w: a webhook needs both a URL and events", ErrInvalid)
	}
	if m.Homepage != "" && !webURL(m.Homepage) {
		return fmt.Errorf("%w: homepage must be an http(s) URL", ErrInvalid)
	}
	if m.WebhookURL != "" && !webURL(m.WebhookURL) {
		return fmt.Errorf("%w: webhook URL must be an http(s) URL", ErrInvalid)
	}
	if m.WebhookURL != "" && t.hooks == nil {
		return fmt.Errorf("%w: this service has no webhooks", ErrInvalid)
	}
	perms, err := t.trackerRole(ctx, m.Role)
	if err != nil {
		return err
	}
	ids := make([]string, 0, len(m.Projects))
	for _, ref := range m.Projects {
		p, err := t.Project(ctx, ref)
		if errors.Is(err, ErrNotFound) {
			return fmt.Errorf("%w: no project %q", ErrInvalid, ref)
		}
		if err != nil {
			return err
		}
		if !slices.Contains(ids, p.ID) {
			ids = append(ids, p.ID)
		}
	}
	m.Projects = ids
	// The installer hands out no more than they hold: every permission of
	// the role, on every scope the app gets it.
	for _, scope := range m.scopes() {
		for _, p := range perms {
			if err := t.can(ctx, t.db, p, scope); err != nil {
				return err
			}
		}
	}
	return nil
}

func webURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

func (m AppManifest) scopes() []string {
	if len(m.Projects) == 0 {
		return []string{authz.All}
	}
	out := make([]string, len(m.Projects))
	for i, p := range m.Projects {
		out[i] = projectScope(p)
	}
	return out
}

// InstallApp installs an app in the caller's tenant (admins): grants its
// role, subscribes its webhook and issues its token.
func (t *Tracker) InstallApp(ctx context.Context, m AppManifest) (InstalledApp, error) {
	if t.tokens == nil {
		return InstalledApp{}, fmt.Errorf("%w: this service issues no app tokens", ErrInvalid)
	}
	if err := t.ensure(ctx); err != nil {
		return InstalledApp{}, err
	}
	if err := t.can(ctx, t.db, PermAdmin, authz.All); err != nil {
		return InstalledApp{}, err
	}
	if err := t.checkManifest(ctx, &m); err != nil {
		return InstalledApp{}, err
	}
	tenantID := tenant.From(ctx)
	_, err := t.db.ExecContext(ctx, t.q(`INSERT INTO tracker_apps (tenant_id, id, name, description, homepage, role_id, projects, webhook_url, events, installed_by, installed_ms)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`), tenantID, m.ID, m.Name, m.Description, m.Homepage, m.Role,
		strings.Join(m.Projects, " "), m.WebhookURL, strings.Join(m.Events, " "), actor(ctx), t.millis())
	if err != nil {
		if exists, _ := t.appExists(ctx, tenantID, m.ID); exists {
			return InstalledApp{}, fmt.Errorf("%w: app %q is installed", ErrConflict, m.ID)
		}
		return InstalledApp{}, err
	}
	out, err := t.setUpApp(ctx, tenantID, m)
	if err != nil {
		// Leave nothing half installed.
		if cerr := t.removeApp(ctx, tenantID, m.ID); cerr != nil {
			t.log.ErrorContext(ctx, "removing a half-installed app", "app", m.ID, "err", cerr)
		}
		return InstalledApp{}, err
	}
	return out, nil
}

func (t *Tracker) appExists(ctx context.Context, tenantID, id string) (bool, error) {
	var n int
	err := t.db.QueryRowContext(ctx, t.q(`SELECT COUNT(*) FROM tracker_apps WHERE tenant_id = $1 AND id = $2`), tenantID, id).Scan(&n)
	return n > 0, err
}

func (t *Tracker) setUpApp(ctx context.Context, tenantID string, m AppManifest) (InstalledApp, error) {
	var out InstalledApp
	for _, scope := range m.scopes() {
		if err := t.az.Grant(ctx, appSubject(m.ID), m.Role, scope); err != nil {
			return out, err
		}
	}
	if m.WebhookURL != "" {
		s, secret, err := t.hooks.Subscribe(ctx, webhooks.NewSubscription{URL: m.WebhookURL, Owner: appSubject(m.ID), Events: m.Events})
		if errors.Is(err, webhooks.ErrInvalid) {
			return out, fmt.Errorf("%w: %w", ErrInvalid, err)
		}
		if err != nil {
			return out, err
		}
		out.Secret = secret
		if _, err := t.db.ExecContext(ctx, t.q(`UPDATE tracker_apps SET subscription_id = $1 WHERE tenant_id = $2 AND id = $3`), s.ID, tenantID, m.ID); err != nil {
			return out, err
		}
	}
	tok, err := t.issueAppToken(ctx, m)
	if err != nil {
		return out, err
	}
	out.Token = tok
	out.App, err = t.app(ctx, tenantID, m.ID)
	return out, err
}

func (t *Tracker) issueAppToken(ctx context.Context, m AppManifest) (string, error) {
	tok, _, err := t.tokens.Issue(ctx, auth.TokenSpec{Principal: appPrincipal(m.ID), Label: "App: " + m.Name, Tenant: tenant.From(ctx)})
	return tok, err
}

// RotateAppToken replaces an app's token (admins); the old one stops
// working at once.
func (t *Tracker) RotateAppToken(ctx context.Context, id string) (string, error) {
	if err := t.can(ctx, t.db, PermAdmin, authz.All); err != nil {
		return "", err
	}
	a, err := t.app(ctx, tenant.From(ctx), id)
	if err != nil {
		return "", err
	}
	if err := t.revokeAppTokens(ctx, id); err != nil {
		return "", err
	}
	return t.issueAppToken(ctx, a.AppManifest)
}

// RotateAppSecret replaces an app's webhook secret (admins).
func (t *Tracker) RotateAppSecret(ctx context.Context, id string) (string, error) {
	if err := t.can(ctx, t.db, PermAdmin, authz.All); err != nil {
		return "", err
	}
	a, err := t.app(ctx, tenant.From(ctx), id)
	if err != nil {
		return "", err
	}
	if a.Webhook == nil {
		return "", fmt.Errorf("%w: the app has no webhook", ErrInvalid)
	}
	return t.hooks.RotateSecret(ctx, a.Webhook.ID)
}

// EnableAppWebhook switches an app's webhook back on after it was turned
// off for failing (admins).
func (t *Tracker) EnableAppWebhook(ctx context.Context, id string) error {
	if err := t.can(ctx, t.db, PermAdmin, authz.All); err != nil {
		return err
	}
	a, err := t.app(ctx, tenant.From(ctx), id)
	if err != nil {
		return err
	}
	if a.Webhook == nil {
		return fmt.Errorf("%w: the app has no webhook", ErrInvalid)
	}
	return t.hooks.Enable(ctx, a.Webhook.ID)
}

// revokeAppTokens revokes the app's tokens in this tenant only (another
// tenant may have installed an app with the same id).
func (t *Tracker) revokeAppTokens(ctx context.Context, id string) error {
	tokens, err := t.tokens.List(ctx, appSubject(id))
	if err != nil {
		return err
	}
	for _, tok := range tokens {
		if err := t.tokens.Revoke(ctx, tok.ID); err != nil {
			return err
		}
	}
	return nil
}

// UninstallApp removes an app (admins): its token, grants, webhook and
// remote links. Tasks it wrote stay.
func (t *Tracker) UninstallApp(ctx context.Context, id string) error {
	if err := t.can(ctx, t.db, PermAdmin, authz.All); err != nil {
		return err
	}
	tenantID := tenant.From(ctx)
	if _, err := t.app(ctx, tenantID, id); err != nil {
		return err
	}
	return t.removeApp(ctx, tenantID, id)
}

// removeApp undoes whatever of an install exists, row last, so a failure
// half-way can be retried.
func (t *Tracker) removeApp(ctx context.Context, tenantID, id string) error {
	if t.tokens != nil {
		if err := t.revokeAppTokens(ctx, id); err != nil {
			return err
		}
	}
	grants, err := t.az.Grants(ctx, authz.GrantFilter{Subject: appSubject(id)})
	if err != nil {
		return err
	}
	for _, g := range grants {
		if err := t.az.Revoke(ctx, g.Subject, g.Role, g.Scope); err != nil {
			return err
		}
	}
	var sub string
	err = t.db.QueryRowContext(ctx, t.q(`SELECT subscription_id FROM tracker_apps WHERE tenant_id = $1 AND id = $2`), tenantID, id).Scan(&sub)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if sub != "" && t.hooks != nil {
		if err := t.hooks.Delete(ctx, sub); err != nil && !errors.Is(err, webhooks.ErrNotFound) {
			return err
		}
	}
	return t.db.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, t.q(`DELETE FROM tracker_remote_links WHERE tenant_id = $1 AND owner = $2`), tenantID, appSubject(id)); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, t.q(`DELETE FROM tracker_apps WHERE tenant_id = $1 AND id = $2`), tenantID, id)
		return err
	})
}

const appColumns = `id, name, description, homepage, role_id, projects, webhook_url, events, subscription_id, installed_by, installed_ms`

// scanApp reads a row of appColumns; Webhook holds only the id until
// webhook fills it.
func scanApp(s scanner) (App, error) {
	var a App
	var projects, events, sub string
	var installed int64
	if err := s.Scan(&a.ID, &a.Name, &a.Description, &a.Homepage, &a.Role, &projects, &a.WebhookURL, &events, &sub, &a.InstalledBy, &installed); err != nil {
		return a, err
	}
	a.Projects, a.Events, a.Installed = strings.Fields(projects), strings.Fields(events), time.UnixMilli(installed)
	if sub != "" {
		a.Webhook = &AppWebhook{ID: sub}
	}
	return a, nil
}

// webhook reads the delivery state of a's subscription from the webhooks
// module (nil when it's gone or the service has no webhooks).
func (t *Tracker) webhook(ctx context.Context, a *App) error {
	if a.Webhook == nil || t.hooks == nil {
		a.Webhook = nil
		return nil
	}
	s, err := t.hooks.Get(ctx, a.Webhook.ID)
	if errors.Is(err, webhooks.ErrNotFound) {
		a.Webhook = nil
		return nil
	}
	if err != nil {
		return err
	}
	a.Webhook = &AppWebhook{ID: s.ID, Enabled: s.Enabled, DisabledReason: s.DisabledReason, FailingSince: s.FailingSince, LastSuccess: s.LastSuccess}
	return nil
}

func (t *Tracker) app(ctx context.Context, tenantID, id string) (App, error) {
	a, err := scanApp(t.db.QueryRowContext(ctx, t.q(`SELECT `+appColumns+` FROM tracker_apps WHERE tenant_id = $1 AND id = $2`), tenantID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return a, fmt.Errorf("%w: no app %q", ErrNotFound, id)
	}
	if err != nil {
		return a, err
	}
	return a, t.webhook(ctx, &a)
}

// Apps lists the tenant's apps (admins).
func (t *Tracker) Apps(ctx context.Context) ([]App, error) {
	if err := t.ensure(ctx); err != nil {
		return nil, err
	}
	if err := t.can(ctx, t.db, PermAdmin, authz.All); err != nil {
		return nil, err
	}
	rows, err := t.db.QueryContext(ctx, t.q(`SELECT `+appColumns+` FROM tracker_apps WHERE tenant_id = $1 ORDER BY name, id`), tenant.From(ctx))
	if err != nil {
		return nil, err
	}
	list := []App{}
	for rows.Next() {
		a, err := scanApp(rows)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		list = append(list, a)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range list {
		if err := t.webhook(ctx, &list[i]); err != nil {
			return nil, err
		}
	}
	return list, nil
}

// appNames maps "app:<id>" subjects to the apps' names.
func (t *Tracker) appNames(ctx context.Context, q querier, tenantID string) (map[string]string, error) {
	rows, err := q.QueryContext(ctx, t.q(`SELECT id, name FROM tracker_apps WHERE tenant_id = $1`), tenantID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]string{}
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		out[appSubject(id)] = name
	}
	return out, rows.Err()
}

// appDisabled tells whoever installed the app that its webhook was
// switched off for failing.
func (t *Tracker) appDisabled(ctx context.Context, s webhooks.Subscription) {
	id, ok := strings.CutPrefix(s.Owner, "app:")
	if !ok || t.inbox == nil {
		return
	}
	tenantID := tenant.From(ctx)
	a, err := t.app(ctx, tenantID, id)
	if err != nil {
		t.log.WarnContext(ctx, "an app's webhook was disabled", "app", id, "err", err)
		return
	}
	t.log.WarnContext(ctx, "an app's webhook was disabled after failing", "app", id)
	err = t.db.Tx(ctx, func(tx *sql.Tx) error {
		return t.inbox.Notify(ctx, tx, inbox.Notification{
			Recipients: []string{a.InstalledBy}, Kind: KindAppDisabled, Ref: "app:" + id, Perm: PermAdmin, Scope: authz.All,
		})
	})
	if err != nil {
		t.log.ErrorContext(ctx, "telling an app's installer about its webhook", "app", id, "err", err)
	}
}

// resolveApps turns "app:<id>" inbox references into items (admins).
func (t *Tracker) resolveApps(ctx context.Context, refs []string) (map[string]inbox.Item, error) {
	out := map[string]inbox.Item{}
	if ok, err := t.az.Can(ctx, PermAdmin, authz.All); err != nil || !ok {
		return out, err
	}
	names, err := t.appNames(ctx, t.db, tenant.From(ctx))
	if err != nil {
		return nil, err
	}
	for _, r := range refs {
		if name, ok := names[r]; ok {
			out[r] = inbox.Item{Title: name + ": webhook turned off", Text: "It failed for too long. Fix the receiver, then turn it back on.", Link: tenant.Prefix(ctx) + "/tracker/admin/apps"}
		}
	}
	return out, nil
}

// AppAttempts lists the latest delivery attempts of an app's webhook,
// newest first (admins).
func (t *Tracker) AppAttempts(ctx context.Context, id string) ([]webhooks.Attempt, error) {
	if err := t.can(ctx, t.db, PermAdmin, authz.All); err != nil {
		return nil, err
	}
	a, err := t.app(ctx, tenant.From(ctx), id)
	if err != nil {
		return nil, err
	}
	if a.Webhook == nil {
		return []webhooks.Attempt{}, nil
	}
	return t.hooks.Attempts(ctx, webhooks.AttemptFilter{Subscription: a.Webhook.ID, Limit: 50})
}

// RedeliverApp sends one of an app's deliveries again (admins).
func (t *Tracker) RedeliverApp(ctx context.Context, id, delivery string) error {
	if err := t.can(ctx, t.db, PermAdmin, authz.All); err != nil {
		return err
	}
	a, err := t.app(ctx, tenant.From(ctx), id)
	if err != nil {
		return err
	}
	d, err := t.hooks.Delivery(ctx, delivery)
	if errors.Is(err, webhooks.ErrNotFound) || (err == nil && (a.Webhook == nil || d.SubscriptionID != a.Webhook.ID)) {
		return fmt.Errorf("%w: no delivery %q for this app", ErrNotFound, delivery)
	}
	if err != nil {
		return err
	}
	return t.hooks.Redeliver(ctx, delivery)
}

// appPeople names the "app:<id>" ids among ids as people, so the app
// shows apps that report tasks or comment under their names.
func (t *Tracker) appPeople(ctx context.Context, ids []string) (map[string]Person, error) {
	out := map[string]Person{}
	if !slices.ContainsFunc(ids, func(id string) bool { return strings.HasPrefix(id, "app:") }) {
		return out, nil
	}
	names, err := t.appNames(ctx, t.db, tenant.From(ctx))
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if name, ok := names[id]; ok {
			out[id] = Person{ID: id, Name: name}
		}
	}
	return out, nil
}
