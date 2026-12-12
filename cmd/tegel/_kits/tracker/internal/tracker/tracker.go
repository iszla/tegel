// Package tracker is the tracker kit: tasks nested to any depth with typed
// levels, projects, statuses mapped to four categories, boards, planning
// periods, reports and worklogs (ADR-0013).
//
// This code was copied into the service by `tegel add kit tracker` and is
// the service's own: change it freely. See README.md and CLAUDE.md.
package tracker

import (
	"context"
	"crypto/rand"
	"database/sql"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/kits/tracker/internal/workspace"
	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/i18n"
	"github.com/iszla/tegel/modules/inbox"
	"github.com/iszla/tegel/modules/jobs"
	"github.com/iszla/tegel/modules/live"
	"github.com/iszla/tegel/modules/markdown"
	"github.com/iszla/tegel/modules/storage"
	"github.com/iszla/tegel/modules/tenant"
	"github.com/iszla/tegel/modules/webhooks"
)

// Errors, the workspace's: its Handle turns them into HTTP answers. What
// somebody can run into on the screens is refused with a text in their
// language (refuse, conflict).
var (
	ErrNotFound  = workspace.ErrNotFound
	ErrForbidden = workspace.ErrForbidden
	ErrInvalid   = workspace.ErrInvalid
	ErrConflict  = workspace.ErrConflict
)

//go:embed locales/*.yaml
var locales embed.FS

func refuse(text string, pairs ...any) error {
	return workspace.Refuse(ErrInvalid, "tracker."+text, pairs...)
}

func conflict(text string, pairs ...any) error {
	return workspace.Refuse(ErrConflict, "tracker."+text, pairs...)
}

// Permissions the tracker checks, on a project's scope ("project:<id>") or
// on authz.All.
const (
	PermView          = "tracker.task.view"
	PermCreate        = "tracker.task.create"
	PermEdit          = "tracker.task.edit"
	PermManage        = "tracker.project.manage"
	PermCreateProject = "tracker.project.create"
	PermAdmin         = "tracker.admin" // statuses, sizes, members, field groups, periods, apps, tenant views
	// PermFieldView, on "fieldgroup:<id>", shows a restricted group's fields.
	PermFieldView = "tracker.field.view"
	// PermWebhooks, on a project, lets a webhook's owner receive events
	// about it: the permission the service's webhooks module checks
	// (webhooks.AuthzAccess(az, "webhooks.receive") in main.go).
	PermWebhooks = "webhooks.receive"
)

// defaultRoles are created the first time a tenant uses the tracker.
// Tenant admins can change them afterwards.
func defaultRoles() []authz.Role {
	return []authz.Role{
		{ID: "tracker-viewer", Name: "Viewer", Permissions: []string{PermView, PermWebhooks}},
		{ID: "tracker-member", Name: "Member", Permissions: []string{PermView, PermWebhooks, PermCreate, PermEdit}},
		{ID: "tracker-lead", Name: "Lead", Permissions: []string{PermView, PermWebhooks, PermCreate, PermEdit, PermManage}},
		{ID: "tracker-field-viewer", Name: "Field viewer", Permissions: []string{PermFieldView}},
	}
}

// Roles given on new projects: the creator leads it, and every member of
// the tenant is a member of a public project.
const (
	creatorRole = "tracker-lead"
	publicRole  = "tracker-member"
)

// Deps are the modules the tracker runs on, as main.go wires them. The
// workspace gives it the rest: the database, people, permissions, the API,
// live updates and notifications.
type Deps struct {
	Workspace *workspace.Workspace
	// Jobs runs the hourly reconcile (optional; without it, run Reconcile
	// yourself).
	Jobs *jobs.Jobs
	// Attachments holds files attached to tasks (optional; without it,
	// tasks take no attachments): storage.New(app).Dir("attachments").
	Attachments *storage.Dir
	// Tokens issues installed apps' API tokens (optional; without it,
	// apps can't be installed): the same auth.NewTokens the service
	// authenticates with.
	Tokens *auth.Tokens
	// Webhooks sends task.created, task.updated and comment.created to
	// apps' webhooks (optional), built with
	// webhooks.AuthzAccess(az, tracker.PermWebhooks).
	Webhooks *webhooks.Webhooks
}

// Tracker is the wired tracker.
type Tracker struct {
	ws     *workspace.Workspace
	db     *db.DB
	az     *authz.Authz
	live   *live.Live
	inbox  *inbox.Inbox
	files  *storage.Dir
	tokens *auth.Tokens
	hooks  *webhooks.Webhooks
	md     *markdown.Markdown
	log    *slog.Logger
	now    func() time.Time
	seeded sync.Map // tenant -> true
}

// New wires the tracker into the workspace. Who sees and changes a
// project's tasks is decided on each project; the workspace's roles only
// say who may start one, and owners may do everything.
func New(app *core.App, d Deps) *Tracker {
	t := &Tracker{
		files: d.Attachments, tokens: d.Tokens, hooks: d.Webhooks, log: app.Logger("tracker"), now: time.Now,
		md: markdown.New(markdown.WithReferences(markdown.Reference{Pattern: taskKeyPattern})),
	}
	if d.Workspace == nil {
		app.AddError(errors.New("tracker: Deps.Workspace is required"))
		return t
	}
	t.ws = d.Workspace
	t.db, t.az, t.live, t.inbox = t.ws.DB, t.ws.Authz, t.ws.Live, t.ws.Inbox
	t.ws.AddTexts(locales)
	t.ws.Allow(workspace.Owner, PermAdmin)
	t.ws.Allow(workspace.Staff, PermCreateProject)
	t.wireSearch()
	t.wireAutomations()
	t.wireTools()
	if t.ws.API != nil {
		t.registerAPI(t.ws.API)
		if d.Attachments != nil {
			app.Routes(t.uploadRoute)
		}
		app.Routes(t.csvRoute)
	}
	app.Routes(oldLinks)
	if t.live != nil {
		t.live.Topics(liveTopics()...)
	}
	if t.inbox != nil {
		t.inbox.Kinds(inboxKinds()...)
		t.inbox.Source("task:", t.resolveTasks)
		t.inbox.Source("app:", t.resolveApps)
	}
	if d.Webhooks != nil {
		d.Webhooks.OnDisabled(t.appDisabled)
	}
	if d.Jobs != nil {
		d.Jobs.Every("tracker-reconcile", time.Hour, t.reconcileAll)
		d.Jobs.Every("tracker-period-start", time.Hour, t.periodStartsAll)
		d.Jobs.Every("tracker-due", time.Hour, t.TellDue)
	}
	return t
}

// companyTexts are in the company's language, for what everybody sees.
func (t *Tracker) companyTexts(ctx context.Context) (*i18n.Printer, error) {
	company, err := t.ws.Company(ctx)
	if err != nil {
		return nil, err
	}
	if company.Language == "" {
		return t.ws.Texts.For(ctx), nil
	}
	return t.ws.Texts.In(company.Language), nil
}

var (
	placeholder    = regexp.MustCompile(`\$\d+`)
	taskKeyPattern = regexp.MustCompile(`[A-Z][A-Z0-9]{1,9}-[1-9][0-9]*`)
)

// q rewrites $n placeholders for SQLite. Placeholders must appear in
// argument order.
func (t *Tracker) q(query string) string {
	if t.db.Dialect() == db.Postgres {
		return query
	}
	return placeholder.ReplaceAllString(query, "?")
}

func newID(prefix string) string {
	b := make([]byte, 10)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

func (t *Tracker) millis() int64 { return t.now().UnixMilli() }

// actor is the signed-in user's id, or "" for none.
func actor(ctx context.Context) string { return workspace.UserID(ctx) }

// checker answers the caller's permission questions.
type checker interface {
	Can(ctx context.Context, perm, scope string) (bool, error)
	Scopes(ctx context.Context, perm string) (scopes []string, all bool, err error)
}

// checks returns the caller's permission checks reading through q. On the
// pool they use the request's cache. Inside a transaction (q is the tx)
// they read through it: a check through the pool would need a second
// connection while the transaction holds one, and with as many
// concurrent writers as the pool has connections every one would wait.
func (t *Tracker) checks(q querier) checker {
	if d, ok := q.(*db.DB); ok && d == t.db {
		return t.az
	}
	return t.az.In(q)
}

// can checks perm on scope for the caller, as an error, reading through q
// (t.db, or the open transaction).
func (t *Tracker) can(ctx context.Context, q querier, perm, scope string) error {
	ok, err := t.checks(q).Can(ctx, perm, scope)
	if err != nil {
		return err
	}
	if !ok {
		return ErrForbidden
	}
	return nil
}

func projectScope(id string) string { return "project:" + id }

// tx runs fn in a transaction holding the tenant's tracker lock, after
// making sure the tenant has its default data.
func (t *Tracker) tx(ctx context.Context, fn func(tx *sql.Tx, tenantID string) error) error {
	if err := t.ensure(ctx); err != nil {
		return err
	}
	tenantID := tenant.From(ctx)
	return t.db.Tx(ctx, func(tx *sql.Tx) error {
		if err := t.lock(ctx, tx, tenantID); err != nil {
			return err
		}
		return fn(tx, tenantID)
	})
}

// lock takes the tenant's tracker lock: a row lock on Postgres; on SQLite
// the transaction already holds the write lock (_txlock=immediate).
func (t *Tracker) lock(ctx context.Context, tx *sql.Tx, tenantID string) error {
	res, err := tx.ExecContext(ctx, t.q(`UPDATE tracker_tenants SET history_seq = history_seq WHERE tenant_id = $1`), tenantID)
	if err != nil {
		return fmt.Errorf("tracker: lock: %w", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return fmt.Errorf("tracker: lock: tenant %q not set up", tenantID)
	}
	return nil
}

// ensure creates the tenant's default roles, types and statuses the first
// time the tenant uses the tracker. Roles go first and only when missing,
// so a crash half-way is repaired by the next call.
func (t *Tracker) ensure(ctx context.Context) error {
	tenantID := tenant.From(ctx)
	if _, ok := t.seeded.Load(tenantID); ok {
		return nil
	}
	var one int
	err := t.db.QueryRowContext(ctx, t.q(`SELECT 1 FROM tracker_tenants WHERE tenant_id = $1`), tenantID).Scan(&one)
	if err == nil {
		t.seeded.Store(tenantID, true)
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	roles, err := t.az.Roles(ctx)
	if err != nil {
		return err
	}
	for _, r := range defaultRoles() {
		if !slices.ContainsFunc(roles, func(have authz.Role) bool { return have.ID == r.ID }) {
			if err := t.az.PutRole(ctx, r); err != nil {
				return err
			}
		}
	}
	texts, err := t.companyTexts(ctx)
	if err != nil {
		return err
	}
	err = t.db.Tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, t.q(`INSERT INTO tracker_tenants (tenant_id, created_ms) VALUES ($1, $2)
ON CONFLICT (tenant_id) DO NOTHING`), tenantID, t.millis())
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil // set up concurrently
		}
		for i, ty := range defaultTypes() {
			if _, err := tx.ExecContext(ctx, t.q(`INSERT INTO tracker_types (tenant_id, id, name, icon, color, level, planning, position)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`), tenantID, ty.ID, texts.T("tracker.type_"+ty.ID), ty.Icon, ty.Color, ty.Level, flag(ty.Planning), i); err != nil {
				return err
			}
		}
		for i, s := range defaultSizes() {
			if _, err := tx.ExecContext(ctx, t.q(`INSERT INTO tracker_sizes (tenant_id, id, value, position) VALUES ($1, $2, $3, $4)`),
				tenantID, s.ID, s.Value, i); err != nil {
				return err
			}
		}
		for i, s := range defaultStatuses() {
			if _, err := tx.ExecContext(ctx, t.q(`INSERT INTO tracker_statuses (tenant_id, id, name, category, position)
VALUES ($1, $2, $3, $4, $5)`), tenantID, s.ID, texts.T("tracker.status_"+s.ID), s.Category, i); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("tracker: setting up tenant: %w", err)
	}
	t.seeded.Store(tenantID, true)
	return nil
}

// flag stores a bool as 0 or 1: INTEGER columns are portable, booleans
// are not.
func flag(b bool) int {
	if b {
		return 1
	}
	return 0
}
