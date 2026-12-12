// Package workspace is the workspace kit: what every signed-in screen of
// the business kits shares. It knows the companies (tenants) and their
// members, roles, languages and settings, and searches across kits
// (ADR-0024).
//
// This code was copied into the service by `tegel add kit workspace` and is
// the service's own: change it freely. See README.md and CLAUDE.md.
package workspace

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/audit"
	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/automations"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/i18n"
	"github.com/iszla/tegel/modules/inbox"
	"github.com/iszla/tegel/modules/live"
	"github.com/iszla/tegel/modules/mcp"
	"github.com/iszla/tegel/modules/openapi"
	"github.com/iszla/tegel/modules/tenant"
)

// Errors. Handle turns them into HTTP answers, also for other kits.
var (
	ErrNotFound  = errors.New("not found")
	ErrForbidden = errors.New("not allowed")
	ErrInvalid   = errors.New("invalid")
	ErrConflict  = errors.New("conflict")
)

// RefusalError is why somebody can't do something, written for them: Handle
// answers with Text, one of the service's texts, in their language.
type RefusalError struct {
	Kind  error // ErrInvalid or ErrConflict
	Text  string
	Pairs []any // names and values for what the text contains
}

func (r *RefusalError) Error() string { return r.Kind.Error() + ": " + r.Text }
func (r *RefusalError) Unwrap() error { return r.Kind }

// Refuse is a RefusalError: Refuse(ErrConflict, "workspace.last_owner").
func Refuse(kind error, text string, pairs ...any) error {
	return &RefusalError{Kind: kind, Text: text, Pairs: pairs}
}

//go:embed locales/*.yaml
var locales embed.FS

// Roles a member of a company can have. An owner may do everything; what
// the others may do, each kit says with Allow.
const (
	Owner      = authz.Owner
	Staff      = "staff"
	Accountant = "accountant"
)

// PermAdmin lets somebody change the company's settings, members and their
// roles. Whoever has it can make themselves owner.
const PermAdmin = "workspace.admin"

// Deps are the modules the workspace runs on, as main.go wires them. All
// but API and Audit are required.
type Deps struct {
	DB    *db.DB
	Authz *authz.Authz
	// People are the service's users: auth/local's or auth/oidc's.
	People  auth.Directory
	Tenants *tenant.Resolver
	// Texts are the server's. The workspace tells them which language a
	// person and a company have chosen.
	Texts *i18n.I18n
	// API gets the endpoints under /api/workspace.
	API *openapi.API
	// Inbox and Live are for the bell with notifications, and for screens
	// that follow each other's changes. Optional.
	Inbox *inbox.Inbox
	Live  *live.Live
	// Rules are for automations: what the kits add with Automate. Optional.
	Rules *automations.Automations
	// MCP is for AI assistants: what the kits add with AddTool. Optional.
	MCP *mcp.Server
	// Audit records changes to the company.
	Audit *audit.Log
}

// Workspace is the wired workspace.
type Workspace struct {
	Deps
	log     *slog.Logger
	now     func() time.Time
	allowed map[string][]string // role → permissions
	sources []Source
	records map[string]func(context.Context, []string) (map[string]Hit, error) // by subject of automations
	ideas   []Idea
	roles   []PostingRole
	books   []func(context.Context, *sql.Tx, Posting) error
	ready   sync.Map // tenant → true once its roles are up to date
}

// New wires the workspace.
func New(app *core.App, d Deps) *Workspace {
	w := &Workspace{Deps: d, log: app.Logger("workspace"), now: time.Now, allowed: map[string][]string{Staff: nil, Accountant: nil}}
	for name, missing := range map[string]bool{
		"DB": d.DB == nil, "Authz": d.Authz == nil, "People": d.People == nil, "Tenants": d.Tenants == nil, "Texts": d.Texts == nil,
	} {
		if missing {
			app.AddError(fmt.Errorf("workspace: Deps.%s is required", name))
		}
	}
	if d.Texts != nil {
		w.AddTexts(locales)
		d.Texts.Ask(w.userLanguage, w.companyLanguage)
	}
	w.wireAutomations()
	w.wireAssistants()
	if d.API != nil {
		w.registerAPI(d.API)
	}
	return w
}

// Allow gives a role (Staff, Accountant) a kit's permissions, for the whole
// company. Call it from the kit's New. Each company gets a permission once,
// so one its owner took away from the role stays away.
//
// Owners may do everything. Allow(Owner, …) names what nobody else may from
// the start, so that their screens show it.
func (w *Workspace) Allow(role string, perms ...string) {
	w.allowed[role] = append(w.allowed[role], perms...)
}

// AddTexts adds a kit's texts: an embedded locales/ folder with a YAML file
// per language. Start their ids with the kit's name.
func (w *Workspace) AddTexts(fsys fs.FS) {
	sub, err := fs.Sub(fsys, "locales")
	if err != nil {
		panic(err) // a constant, valid path
	}
	w.Texts.Add(sub)
}

// Can reports whether the caller has perm in the whole company, as an
// error: ErrForbidden when not.
func (w *Workspace) Can(ctx context.Context, perm string) error {
	ok, err := w.Authz.Can(ctx, perm, authz.All)
	if err == nil && !ok {
		err = ErrForbidden
	}
	return err
}

// UserID is the signed-in user's id, or "" for none.
func UserID(ctx context.Context) string {
	if p, ok := auth.From(ctx); ok {
		return p.Subject
	}
	return ""
}

// Person is a member, for what is made while they aren't there.
type Person struct {
	ID, Name string
	// Email is "" when they haven't given one.
	Email string
	// Texts are in their language.
	Texts *i18n.Printer
}

// Person looks up a user in the company of ctx.
func (w *Workspace) Person(ctx context.Context, id string) (Person, error) {
	ctx = auth.WithPrincipal(ctx, &auth.Principal{Subject: id})
	people, err := w.People.People(ctx, []string{id})
	if err != nil {
		return Person{}, err
	}
	c, err := w.Choices(ctx)
	if err != nil {
		return Person{}, err
	}
	return Person{ID: id, Name: people[id].Name, Email: c.Email, Texts: w.Texts.For(ctx)}, nil
}

var placeholder = regexp.MustCompile(`\$\d+`)

// q rewrites $n placeholders for SQLite. They must appear in argument
// order, each once.
func (w *Workspace) q(query string) string {
	if w.DB.Dialect() == db.Postgres {
		return query
	}
	return placeholder.ReplaceAllString(query, "?")
}

// ensure gives the company its roles, and permissions its roles haven't had
// before: the first time it is used, and after a kit was added.
func (w *Workspace) ensure(ctx context.Context) error {
	id := tenant.From(ctx)
	if _, ok := w.ready.Load(id); ok {
		return nil
	}
	had, err := w.hadPermissions(ctx, id)
	if err != nil {
		return err
	}
	roles, err := w.Authz.Roles(ctx)
	if err != nil {
		return err
	}
	names := map[string]string{Staff: "Staff", Accountant: "Accountant"}
	for roleID, perms := range w.allowed {
		if roleID == Owner {
			continue // may do everything already
		}
		role := authz.Role{ID: roleID, Name: names[roleID]}
		if role.Name == "" {
			role.Name = roleID
		}
		i := slices.IndexFunc(roles, func(r authz.Role) bool { return r.ID == roleID })
		if i >= 0 {
			role = roles[i]
		}
		var fresh []string
		for _, p := range perms {
			if !had[roleID+" "+p] {
				fresh = append(fresh, p)
				if !slices.Contains(role.Permissions, p) {
					role.Permissions = append(role.Permissions, p)
				}
			}
		}
		if i >= 0 && len(fresh) == 0 {
			continue
		}
		// The role first: after a crash here the next call repeats it.
		if err := w.Authz.PutRole(ctx, role); err != nil {
			return err
		}
		for _, p := range fresh {
			if _, err := w.DB.ExecContext(ctx, w.q(`INSERT INTO workspace_role_permissions (tenant_id, role_id, permission) VALUES ($1, $2, $3)
ON CONFLICT (tenant_id, role_id, permission) DO NOTHING`), id, roleID, p); err != nil {
				return err
			}
		}
	}
	w.ready.Store(id, true)
	return nil
}

func (w *Workspace) hadPermissions(ctx context.Context, id string) (map[string]bool, error) {
	rows, err := w.DB.QueryContext(ctx, w.q(`SELECT role_id, permission FROM workspace_role_permissions WHERE tenant_id = $1`), id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	had := map[string]bool{}
	for rows.Next() {
		var role, perm string
		if err := rows.Scan(&role, &perm); err != nil {
			return nil, err
		}
		had[role+" "+perm] = true
	}
	return had, rows.Err()
}

func (w *Workspace) record(ctx context.Context, action, target string, data map[string]any) {
	if w.Audit == nil {
		return
	}
	if err := w.Audit.Record(ctx, audit.Event{Action: action, Actor: UserID(ctx), Target: target, Data: data}); err != nil {
		w.log.ErrorContext(ctx, "audit record failed", "action", action, "err", err)
	}
}

// none is the zero value for a row that doesn't exist.
func none(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	return err
}
