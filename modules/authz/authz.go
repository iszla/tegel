// Package authz decides what an authenticated caller may do where: tenant
// membership, groups, roles (named sets of permissions) and grants of a role
// to a subject on a scope. auth says who the caller is; authz says what they
// may do. Permissions and scopes are strings the consumer chooses; authz
// never interprets them. See ADR-0014.
package authz

import (
	"context"
	"crypto/rand"
	"database/sql"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/core/problem"
	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/tenant"
)

const (
	// All is the scope of a grant that applies everywhere in the tenant.
	All = "*"
	// Owner is the built-in role with every permission.
	Owner = "owner"
	// Everyone is the subject for every member of the tenant (not apps).
	Everyone = "group:everyone"
	// SubjectAttr in auth.Principal.Attrs overrides the principal's
	// subject, for example "app:github" for an installed app's token.
	// Principals without it are "user:<Subject>".
	SubjectAttr = auth.SubjectAttr
)

var (
	// ErrNoTenant is returned by checks without a tenant in ctx.
	ErrNoTenant = errors.New("authz: no tenant")
	// ErrNotMember is returned when a user must be a member of the tenant.
	ErrNotMember = errors.New("authz: not a member of the tenant")
	// ErrLastOwner is returned by changes that would leave a tenant
	// without an owner.
	ErrLastOwner = errors.New("authz: the tenant's last owner can't be removed")
	// ErrUnknownRole is returned for grants of a role that doesn't exist.
	ErrUnknownRole = errors.New("authz: unknown role")
	// ErrUnknownGroup is returned for a group that doesn't exist.
	ErrUnknownGroup = errors.New("authz: unknown group")
	// ErrInvalid is returned for malformed ids, subjects and permissions.
	ErrInvalid = errors.New("authz: invalid")
)

// Config is the authz config section.
type Config struct {
	// BootstrapRole is an auth role. The first user with it in a tenant
	// that has no owner becomes a member and owner of that tenant.
	BootstrapRole string `config:"bootstrap_role"`
	// BootstrapTenants are the tenants where the bootstrap may happen
	// (default: the single-mode tenant "default"). Other tenants get their
	// first owner explicitly: Grant, or the `authz grant-owner` command.
	BootstrapTenants []string `config:"bootstrap_tenants"`
	// AutoJoinTenants are the tenants where every signed-in user becomes an
	// ordinary member the first time they use it (default: none). A member
	// who is removed doesn't join again.
	AutoJoinTenants []string `config:"auto_join_tenants"`
}

// Role is a named set of permissions.
type Role struct {
	ID          string
	Name        string
	Permissions []string
}

// Group is a named set of members.
type Group struct {
	ID   string
	Name string
}

// GrantEntry is one grant of a role to a subject on a scope.
type GrantEntry struct {
	Subject string
	Role    string
	Scope   string
}

// GrantFilter selects grants. Zero fields don't filter.
type GrantFilter struct {
	Subject string
	Role    string
	Scope   string
}

// ChangeFunc is told, after commit, which users of tenant may have had
// their permissions changed. users is nil when it may be every user.
type ChangeFunc func(ctx context.Context, tenant string, users []string)

// Option configures New.
type Option func(*Authz)

// Recorder keeps a record of changes; *audit.Log is one.
type Recorder interface {
	// RecordChange records what actor did to target, both subjects such as
	// "user:<id>", in the tenant of ctx. action is a dotted name.
	RecordChange(ctx context.Context, action, actor, target string, data map[string]any) error
}

// WithAudit records every change in log.
func WithAudit(log Recorder) Option { return func(a *Authz) { a.audit = log } }

// WithBootstrapRole sets the default of bootstrap_role: the first user
// with this auth role to use a tenant without an owner becomes its owner.
// Config and env still override it.
func WithBootstrapRole(role string) Option { return func(a *Authz) { a.cfg.BootstrapRole = role } }

// WithTenants makes `authz grant-owner` refuse tenants the resolver
// doesn't know, so a typo fails instead of granting on a tenant no request
// resolves to.
func WithTenants(r *tenant.Resolver) Option { return func(a *Authz) { a.tenants = r } }

// Authz stores membership, groups, roles and grants, and checks them.
type Authz struct {
	db       *db.DB
	tenants  *tenant.Resolver
	cfg      Config
	log      *slog.Logger
	audit    Recorder
	now      func() time.Time
	mu       sync.Mutex
	onChange []ChangeFunc
	owned    sync.Map // tenant -> true once it has an owner
	joined   sync.Map // tenant + "\x00" + user -> true once auto-join is settled
}

var (
	placeholder = regexp.MustCompile(`\$\d+`)
	roleID      = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)
)

// Migrations are the module's SQL (tables tegel_authz_*). The service
// applies them through its migrations/ folder; see modules/migrate.
//
//go:embed migrations/*.sql
var Migrations embed.FS

// New stores authz data in database, in tables from Migrations (checked at
// start).
func New(app *core.App, database *db.DB, opts ...Option) *Authz {
	a := &Authz{db: database, log: app.Logger("authz"), now: time.Now, cfg: Config{BootstrapTenants: []string{"default"}}}
	for _, o := range opts {
		o(a)
	}
	if app.Bind("authz", &a.cfg) != nil {
		return a
	}
	app.Use(a.cache)
	app.Hook(core.Hook{Name: "authz", Start: a.start})
	app.Command(core.Command{Name: "authz", Usage: "authz grant-owner <tenant> <user-id>", WithHooks: true, Run: a.command})
	return a
}

func (a *Authz) command(ctx context.Context, args []string) error {
	if len(args) != 3 || args[0] != "grant-owner" {
		return errors.New("usage: authz grant-owner <tenant> <user-id>")
	}
	id, user := args[1], args[2]
	if err := tenant.CheckID(id); err != nil {
		return err
	}
	if a.tenants != nil && !slices.Contains(a.tenants.All(), id) {
		return fmt.Errorf("unknown tenant %q; configured tenants: %s", id, strings.Join(a.tenants.All(), ", "))
	}
	ctx = tenant.With(ctx, id)
	if err := a.AddMember(ctx, user); err != nil {
		return err
	}
	if err := a.Grant(ctx, "user:"+user, Owner, All); err != nil {
		return err
	}
	a.log.InfoContext(ctx, "granted owner", "tenant", id, "user", user)
	return nil
}

// OnChange registers fn to be called after every committed change. Wire it
// to whatever caches permissions, such as live streams.
func (a *Authz) OnChange(fn ChangeFunc) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.onChange = append(a.onChange, fn)
}

// q adapts query to the dialect. On SQLite every $N becomes a positional
// ?, so placeholders must appear in the order of their numbers
// (TestPlaceholdersAreInOrder).
func (a *Authz) q(query string) string {
	if a.db.Dialect() == db.Postgres {
		return query
	}
	return placeholder.ReplaceAllString(query, "?")
}

func (a *Authz) start(ctx context.Context) error {
	return a.db.CheckTables(ctx, "authz", map[string][]string{
		"tegel_authz_members":       {"tenant_id", "user_id", "created_ms"},
		"tegel_authz_groups":        {"tenant_id", "id", "name"},
		"tegel_authz_group_members": {"tenant_id", "group_id", "user_id"},
		"tegel_authz_roles":         {"tenant_id", "id", "name"},
		"tegel_authz_role_perms":    {"tenant_id", "role_id", "perm"},
		"tegel_authz_grants":        {"tenant_id", "subject", "role_id", "scope"},
		"tegel_authz_bootstrap":     {"tenant_id", "user_id", "created_ms"},
		"tegel_authz_joined":        {"tenant_id", "user_id", "created_ms"},
	})
}

// change runs fn in a transaction. After commit it notifies OnChange with
// the users fn reported (unless it reported none) and records the audit
// event.
func (a *Authz) change(ctx context.Context, action, target string, data map[string]any, fn func(tx *sql.Tx, tenant string) (users []string, all bool, err error)) error {
	tenantID := tenant.From(ctx)
	var users []string
	var everyone bool
	err := a.db.Tx(ctx, func(tx *sql.Tx) error {
		var err error
		users, everyone, err = fn(tx, tenantID)
		return err
	})
	if err != nil {
		return err
	}
	if a.audit != nil {
		if err := a.audit.RecordChange(ctx, action, actor(ctx), target, data); err != nil {
			a.log.ErrorContext(ctx, "auditing authz change", "action", action, "err", err)
		}
	}
	if everyone {
		users = nil
	} else if len(users) == 0 {
		return nil
	}
	a.mu.Lock()
	hooks := slices.Clone(a.onChange)
	a.mu.Unlock()
	for _, h := range hooks {
		h(ctx, tenantID, users)
	}
	return nil
}

// actor is who made a change, for audit: the subject of the principal in
// ctx, or "system" without one (commands, jobs).
func actor(ctx context.Context) string {
	if p, ok := auth.From(ctx); ok {
		return SubjectOf(p)
	}
	return "system"
}

func randomID(prefix string) string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

func (a *Authz) exists(ctx context.Context, tx *sql.Tx, query string, args ...any) (bool, error) {
	var one int
	err := tx.QueryRowContext(ctx, a.q(query), args...).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// --- Membership

// AddMember makes user a member of the tenant in ctx.
func (a *Authz) AddMember(ctx context.Context, user string) error {
	if user == "" {
		return fmt.Errorf("%w: empty user", ErrInvalid)
	}
	return a.change(ctx, "authz.member.added", "user:"+user, nil, func(tx *sql.Tx, t string) ([]string, bool, error) {
		_, err := tx.ExecContext(ctx, a.q(`INSERT INTO tegel_authz_members (tenant_id, user_id, created_ms) VALUES ($1, $2, $3)
ON CONFLICT (tenant_id, user_id) DO NOTHING`), t, user, a.now().UnixMilli())
		return []string{user}, false, err
	})
}

// RemoveMember removes user from the tenant in ctx, with their group
// memberships and grants.
func (a *Authz) RemoveMember(ctx context.Context, user string) error {
	return a.change(ctx, "authz.member.removed", "user:"+user, nil, func(tx *sql.Tx, t string) ([]string, bool, error) {
		return []string{user}, false, a.keepOwner(ctx, tx, t, func() error {
			for _, stmt := range []string{
				`DELETE FROM tegel_authz_members WHERE tenant_id = $1 AND user_id = $2`,
				`DELETE FROM tegel_authz_group_members WHERE tenant_id = $1 AND user_id = $2`,
			} {
				if _, err := tx.ExecContext(ctx, a.q(stmt), t, user); err != nil {
					return err
				}
			}
			_, err := tx.ExecContext(ctx, a.q(`DELETE FROM tegel_authz_grants WHERE tenant_id = $1 AND subject = $2`), t, "user:"+user)
			return err
		})
	})
}

// IsMember reports whether user is a member of the tenant in ctx.
func (a *Authz) IsMember(ctx context.Context, user string) (bool, error) {
	var one int
	err := a.db.QueryRowContext(ctx, a.q(`SELECT 1 FROM tegel_authz_members WHERE tenant_id = $1 AND user_id = $2`), tenant.From(ctx), user).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// Members lists the members of the tenant in ctx, sorted.
func (a *Authz) Members(ctx context.Context) ([]string, error) {
	return a.strings(ctx, `SELECT user_id FROM tegel_authz_members WHERE tenant_id = $1 ORDER BY user_id`, tenant.From(ctx))
}

func (a *Authz) strings(ctx context.Context, query string, args ...any) ([]string, error) {
	rows, err := a.db.QueryContext(ctx, a.q(query), args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []string{}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// --- Groups

// CreateGroup creates a group in the tenant in ctx.
func (a *Authz) CreateGroup(ctx context.Context, name string) (Group, error) {
	g := Group{ID: randomID("grp_"), Name: name}
	if strings.TrimSpace(name) == "" {
		return Group{}, fmt.Errorf("%w: empty group name", ErrInvalid)
	}
	err := a.change(ctx, "authz.group.created", "group:"+g.ID, map[string]any{"name": name}, func(tx *sql.Tx, t string) ([]string, bool, error) {
		_, err := tx.ExecContext(ctx, a.q(`INSERT INTO tegel_authz_groups (tenant_id, id, name) VALUES ($1, $2, $3)`), t, g.ID, g.Name)
		return nil, false, err
	})
	return g, err
}

// RenameGroup changes a group's name.
func (a *Authz) RenameGroup(ctx context.Context, id, name string) error {
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("%w: empty group name", ErrInvalid)
	}
	return a.change(ctx, "authz.group.renamed", "group:"+id, map[string]any{"name": name}, func(tx *sql.Tx, t string) ([]string, bool, error) {
		res, err := tx.ExecContext(ctx, a.q(`UPDATE tegel_authz_groups SET name = $1 WHERE tenant_id = $2 AND id = $3`), name, t, id)
		if err != nil {
			return nil, false, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil, false, ErrUnknownGroup
		}
		return nil, false, nil
	})
}

// DeleteGroup deletes a group with its memberships and grants.
func (a *Authz) DeleteGroup(ctx context.Context, id string) error {
	return a.change(ctx, "authz.group.deleted", "group:"+id, nil, func(tx *sql.Tx, t string) ([]string, bool, error) {
		members, err := a.groupMembers(ctx, tx, t, id)
		if err != nil {
			return nil, false, err
		}
		return members, false, a.keepOwner(ctx, tx, t, func() error {
			for _, stmt := range []string{
				`DELETE FROM tegel_authz_group_members WHERE tenant_id = $1 AND group_id = $2`,
				`DELETE FROM tegel_authz_groups WHERE tenant_id = $1 AND id = $2`,
			} {
				if _, err := tx.ExecContext(ctx, a.q(stmt), t, id); err != nil {
					return err
				}
			}
			_, err := tx.ExecContext(ctx, a.q(`DELETE FROM tegel_authz_grants WHERE tenant_id = $1 AND subject = $2`), t, "group:"+id)
			return err
		})
	})
}

// Groups lists the tenant's groups by name.
func (a *Authz) Groups(ctx context.Context) ([]Group, error) {
	rows, err := a.db.QueryContext(ctx, a.q(`SELECT id, name FROM tegel_authz_groups WHERE tenant_id = $1 ORDER BY name, id`), tenant.From(ctx))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Group{}
	for rows.Next() {
		var g Group
		if err := rows.Scan(&g.ID, &g.Name); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// AddToGroup adds a member of the tenant to a group.
func (a *Authz) AddToGroup(ctx context.Context, group, user string) error {
	return a.change(ctx, "authz.group.joined", "user:"+user, map[string]any{"group": group}, func(tx *sql.Tx, t string) ([]string, bool, error) {
		if ok, err := a.exists(ctx, tx, `SELECT 1 FROM tegel_authz_groups WHERE tenant_id = $1 AND id = $2`, t, group); err != nil || !ok {
			return nil, false, errors.Join(err, ErrUnknownGroup)
		}
		if ok, err := a.exists(ctx, tx, `SELECT 1 FROM tegel_authz_members WHERE tenant_id = $1 AND user_id = $2`, t, user); err != nil || !ok {
			return nil, false, errors.Join(err, ErrNotMember)
		}
		_, err := tx.ExecContext(ctx, a.q(`INSERT INTO tegel_authz_group_members (tenant_id, group_id, user_id) VALUES ($1, $2, $3)
ON CONFLICT (tenant_id, group_id, user_id) DO NOTHING`), t, group, user)
		return []string{user}, false, err
	})
}

// RemoveFromGroup removes user from a group.
func (a *Authz) RemoveFromGroup(ctx context.Context, group, user string) error {
	return a.change(ctx, "authz.group.left", "user:"+user, map[string]any{"group": group}, func(tx *sql.Tx, t string) ([]string, bool, error) {
		return []string{user}, false, a.keepOwner(ctx, tx, t, func() error {
			_, err := tx.ExecContext(ctx, a.q(`DELETE FROM tegel_authz_group_members WHERE tenant_id = $1 AND group_id = $2 AND user_id = $3`), t, group, user)
			return err
		})
	})
}

// GroupMembers lists a group's members, sorted.
func (a *Authz) GroupMembers(ctx context.Context, group string) ([]string, error) {
	return a.strings(ctx, `SELECT user_id FROM tegel_authz_group_members WHERE tenant_id = $1 AND group_id = $2 ORDER BY user_id`, tenant.From(ctx), group)
}

func (a *Authz) groupMembers(ctx context.Context, tx *sql.Tx, t, group string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, a.q(`SELECT user_id FROM tegel_authz_group_members WHERE tenant_id = $1 AND group_id = $2 ORDER BY user_id`), t, group)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// --- Roles

// PutRole creates or replaces a role in the tenant in ctx.
func (a *Authz) PutRole(ctx context.Context, r Role) error {
	if r.ID == Owner {
		return fmt.Errorf("%w: %q is built in", ErrInvalid, Owner)
	}
	if !roleID.MatchString(r.ID) {
		return fmt.Errorf("%w: role id %q", ErrInvalid, r.ID)
	}
	for _, p := range r.Permissions {
		if p == "" || strings.ContainsAny(p, " \t\n") {
			return fmt.Errorf("%w: permission %q", ErrInvalid, p)
		}
	}
	return a.change(ctx, "authz.role.put", "role:"+r.ID, map[string]any{"permissions": r.Permissions}, func(tx *sql.Tx, t string) ([]string, bool, error) {
		if _, err := tx.ExecContext(ctx, a.q(`INSERT INTO tegel_authz_roles (tenant_id, id, name) VALUES ($1, $2, $3)
ON CONFLICT (tenant_id, id) DO UPDATE SET name = excluded.name`), t, r.ID, r.Name); err != nil {
			return nil, false, err
		}
		if _, err := tx.ExecContext(ctx, a.q(`DELETE FROM tegel_authz_role_perms WHERE tenant_id = $1 AND role_id = $2`), t, r.ID); err != nil {
			return nil, false, err
		}
		for _, p := range r.Permissions {
			if _, err := tx.ExecContext(ctx, a.q(`INSERT INTO tegel_authz_role_perms (tenant_id, role_id, perm) VALUES ($1, $2, $3)
ON CONFLICT (tenant_id, role_id, perm) DO NOTHING`), t, r.ID, p); err != nil {
				return nil, false, err
			}
		}
		return nil, true, nil
	})
}

// DeleteRole deletes a role and every grant of it.
func (a *Authz) DeleteRole(ctx context.Context, id string) error {
	if id == Owner {
		return fmt.Errorf("%w: %q is built in", ErrInvalid, Owner)
	}
	return a.change(ctx, "authz.role.deleted", "role:"+id, nil, func(tx *sql.Tx, t string) ([]string, bool, error) {
		for _, stmt := range []string{
			`DELETE FROM tegel_authz_grants WHERE tenant_id = $1 AND role_id = $2`,
			`DELETE FROM tegel_authz_role_perms WHERE tenant_id = $1 AND role_id = $2`,
			`DELETE FROM tegel_authz_roles WHERE tenant_id = $1 AND id = $2`,
		} {
			if _, err := tx.ExecContext(ctx, a.q(stmt), t, id); err != nil {
				return nil, false, err
			}
		}
		return nil, true, nil
	})
}

// Roles lists the tenant's roles (without the built-in owner), by id.
func (a *Authz) Roles(ctx context.Context) ([]Role, error) {
	rows, err := a.db.QueryContext(ctx, a.q(`SELECT r.id, r.name, COALESCE(p.perm, '') FROM tegel_authz_roles r
LEFT JOIN tegel_authz_role_perms p ON p.tenant_id = r.tenant_id AND p.role_id = r.id
WHERE r.tenant_id = $1 ORDER BY r.id, p.perm`), tenant.From(ctx))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Role{}
	for rows.Next() {
		var id, name, perm string
		if err := rows.Scan(&id, &name, &perm); err != nil {
			return nil, err
		}
		if len(out) == 0 || out[len(out)-1].ID != id {
			out = append(out, Role{ID: id, Name: name, Permissions: []string{}})
		}
		if perm != "" {
			out[len(out)-1].Permissions = append(out[len(out)-1].Permissions, perm)
		}
	}
	return out, rows.Err()
}

// --- Grants

func validSubject(s string) bool {
	kind, id, ok := strings.Cut(s, ":")
	return ok && id != "" && (kind == "user" || kind == "group" || kind == "app")
}

// Grant gives subject ("user:<id>", "group:<id>", "app:<id>" or Everyone)
// role on scope (a resource such as "project:<id>", or All).
func (a *Authz) Grant(ctx context.Context, subject, role, scope string) error {
	if !validSubject(subject) {
		return fmt.Errorf("%w: subject %q", ErrInvalid, subject)
	}
	if scope == "" {
		return fmt.Errorf("%w: empty scope", ErrInvalid)
	}
	return a.change(ctx, "authz.granted", subject, map[string]any{"role": role, "scope": scope}, func(tx *sql.Tx, t string) ([]string, bool, error) {
		if role != Owner {
			if ok, err := a.exists(ctx, tx, `SELECT 1 FROM tegel_authz_roles WHERE tenant_id = $1 AND id = $2`, t, role); err != nil || !ok {
				return nil, false, errors.Join(err, ErrUnknownRole)
			}
		}
		if _, err := tx.ExecContext(ctx, a.q(`INSERT INTO tegel_authz_grants (tenant_id, subject, role_id, scope) VALUES ($1, $2, $3, $4)
ON CONFLICT (tenant_id, subject, role_id, scope) DO NOTHING`), t, subject, role, scope); err != nil {
			return nil, false, err
		}
		return a.affected(ctx, tx, t, subject)
	})
}

// Revoke removes one grant.
func (a *Authz) Revoke(ctx context.Context, subject, role, scope string) error {
	return a.change(ctx, "authz.revoked", subject, map[string]any{"role": role, "scope": scope}, func(tx *sql.Tx, t string) ([]string, bool, error) {
		revoke := func() error {
			_, err := tx.ExecContext(ctx, a.q(`DELETE FROM tegel_authz_grants WHERE tenant_id = $1 AND subject = $2 AND role_id = $3 AND scope = $4`),
				t, subject, role, scope)
			return err
		}
		if role == Owner && scope == All {
			if err := a.keepOwner(ctx, tx, t, revoke); err != nil {
				return nil, false, err
			}
		} else if err := revoke(); err != nil {
			return nil, false, err
		}
		return a.affected(ctx, tx, t, subject)
	})
}

// affected lists the users whose permissions a grant to subject changes.
func (a *Authz) affected(ctx context.Context, tx *sql.Tx, t, subject string) ([]string, bool, error) {
	kind, id, _ := strings.Cut(subject, ":")
	switch {
	case subject == Everyone:
		return nil, true, nil
	case kind == "user":
		return []string{id}, false, nil
	case kind == "group":
		users, err := a.groupMembers(ctx, tx, t, id)
		return users, false, err
	}
	return nil, false, nil // apps have no users to tell
}

// keepOwner runs remove, which may take owner rights away, and fails with
// ErrLastOwner if the tenant had an owner before and has none after. An
// owner is a member with the owner role on All: directly, through a group,
// or through Everyone; grants to non-members and apps don't count. On
// Postgres the tenant's owner grants are locked first, so concurrent
// removals run one after the other and the last one sees the others.
func (a *Authz) keepOwner(ctx context.Context, tx *sql.Tx, t string, remove func() error) error {
	if a.db.Dialect() == db.Postgres {
		rows, err := tx.QueryContext(ctx, `SELECT subject FROM tegel_authz_grants
WHERE tenant_id = $1 AND role_id = 'owner' AND scope = '*' ORDER BY subject FOR UPDATE`, t)
		if err != nil {
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
	}
	before, err := a.hasOwner(ctx, tx, t)
	if err != nil {
		return err
	}
	if err := remove(); err != nil {
		return err
	}
	after, err := a.hasOwner(ctx, tx, t)
	if err != nil {
		return err
	}
	if before && !after {
		return ErrLastOwner
	}
	return nil
}

// hasOwner reports whether a member of tenant t is an owner.
func (a *Authz) hasOwner(ctx context.Context, tx *sql.Tx, t string) (bool, error) {
	return a.exists(ctx, tx, `SELECT 1 FROM tegel_authz_grants g
JOIN tegel_authz_members m ON m.tenant_id = g.tenant_id
WHERE g.tenant_id = $1 AND g.role_id = 'owner' AND g.scope = '*' AND (
	g.subject = 'user:' || m.user_id OR g.subject = 'group:everyone'
	OR g.subject IN (SELECT 'group:' || gm.group_id FROM tegel_authz_group_members gm WHERE gm.tenant_id = $2 AND gm.user_id = m.user_id))
LIMIT 1`, t, t)
}

// Grants lists the tenant's grants matching f.
func (a *Authz) Grants(ctx context.Context, f GrantFilter) ([]GrantEntry, error) {
	var query strings.Builder
	query.WriteString(`SELECT subject, role_id, scope FROM tegel_authz_grants WHERE tenant_id = $1`)
	args := []any{tenant.From(ctx)}
	for _, c := range []struct{ col, v string }{{"subject", f.Subject}, {"role_id", f.Role}, {"scope", f.Scope}} {
		if c.v != "" {
			args = append(args, c.v)
			fmt.Fprintf(&query, " AND %s = $%d", c.col, len(args))
		}
	}
	query.WriteString(` ORDER BY subject, role_id, scope`)
	rows, err := a.db.QueryContext(ctx, a.q(query.String()), args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []GrantEntry{}
	for rows.Next() {
		var g GrantEntry
		if err := rows.Scan(&g.Subject, &g.Role, &g.Scope); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// --- Checks

// Checker answers permission questions for one subject in one tenant. It
// loads the subject's grants once and keeps them; get a new one to see
// later changes.
type Checker struct {
	a       *Authz
	q       Querier // nil: the pool
	tenant  string
	subject string
	roles   []string // for bootstrap; only from a request's principal

	once  sync.Once
	perms map[string]map[string]bool // scope -> perm -> true; perm everyPerm is every permission
	err   error
}

// For returns a Checker for subject in tenant, for work outside a request:
// webhook owners, live streams, background jobs.
func (a *Authz) For(tenantID, subject string) *Checker {
	return &Checker{a: a, tenant: tenantID, subject: subject}
}

// Querier is what checks read through: a transaction (*sql.Tx), the pool
// (*db.DB, *sql.DB) or sqlc's DBTX.
type Querier = db.Querier

// Checks are permission checks that read through a Querier, from In.
type Checks struct {
	a *Authz
	q Querier
}

// In returns checks that read through q, usually the caller's
// transaction, instead of the pool. Use it for every check made while a
// transaction is open: a check through the pool needs a second connection
// while the transaction holds one, so as many concurrent callers as the
// pool has connections wait on each other until their deadline (and on
// SQLite, a reader waits for the transaction's write lock). Checks through
// q also see q's uncommitted writes. They don't use the request's cache
// and never bootstrap an owner (the request middleware does that before
// the handler).
//
//	err := database.Tx(ctx, func(tx *sql.Tx) error {
//	    ok, err := az.In(tx).Can(ctx, "task.edit", scope)               // the caller in ctx
//	    ok, err = az.In(tx).For(tenantID, "user:anna").Can(ctx, perm, scope) // anyone
//	    ...
//	})
func (a *Authz) In(q Querier) Checks { return Checks{a: a, q: q} }

// For returns a Checker for subject in tenant that reads through the
// Checks' Querier.
func (c Checks) For(tenantID, subject string) *Checker {
	return &Checker{a: c.a, q: c.q, tenant: tenantID, subject: subject}
}

// Can reports whether the caller in ctx has perm on scope, like Authz.Can.
func (c Checks) Can(ctx context.Context, perm, scope string) (bool, error) {
	ch, err := c.caller(ctx)
	if ch == nil || err != nil {
		return false, err
	}
	return ch.Can(ctx, perm, scope)
}

// Scopes lists the scopes on which the caller in ctx has perm, like
// Authz.Scopes.
func (c Checks) Scopes(ctx context.Context, perm string) (scopes []string, all bool, err error) {
	ch, err := c.caller(ctx)
	if ch == nil || err != nil {
		return nil, false, err
	}
	return ch.Scopes(ctx, perm)
}

// caller returns a Checker for ctx's tenant and principal; nil without a
// principal.
func (c Checks) caller(ctx context.Context) (*Checker, error) {
	t, ok := tenant.Lookup(ctx)
	if !ok {
		return nil, ErrNoTenant
	}
	p, ok := auth.From(ctx)
	if !ok {
		return nil, nil
	}
	return c.For(t, SubjectOf(p)), nil
}

// SubjectCan returns a check of whether subject has perm on scope, in the
// tenant of ctx and read through q. It is the access check that modules such
// as webhooks ask for.
func (a *Authz) SubjectCan(perm string) func(ctx context.Context, q Querier, subject, scope string) (bool, error) {
	return func(ctx context.Context, q Querier, subject, scope string) (bool, error) {
		return a.In(q).For(tenant.From(ctx), subject).Can(ctx, perm, scope)
	}
}

// SubjectOf returns the authz subject of an authenticated principal. A
// guest (ADR-0029) is its own subject, "guest:<id>": never a user, so it is
// never a member, never the owner and never joins a tenant.
func SubjectOf(p *auth.Principal) string {
	if p.IsGuest() {
		return p.Subject
	}
	if s := p.Attrs[SubjectAttr]; s != "" {
		return s
	}
	return "user:" + p.Subject
}

type cacheKey struct{}

type requestCache struct {
	mu       sync.Mutex
	checkers map[string]*Checker
}

// cache keeps the request's checkers, so checks load grants once per
// request. It also runs the owner bootstrap and auto-join before the
// handler: they write, and a first check inside the handler's own
// transaction would wait for that transaction on SQLite.
func (a *Authz) cache(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		if t, ok := tenant.Lookup(ctx); ok {
			if p, ok := auth.From(ctx); ok {
				if id, user := strings.CutPrefix(SubjectOf(p), "user:"); user {
					if err := a.bootstrap(ctx, t, id, p.Roles); err != nil {
						a.log.ErrorContext(ctx, "bootstrapping the tenant's owner", "err", err)
						problem.Write(w, r, problem.New(http.StatusInternalServerError, ""))
						return
					}
					if err := a.autoJoin(ctx, t, id); err != nil {
						a.log.ErrorContext(ctx, "joining the tenant", "err", err)
						problem.Write(w, r, problem.New(http.StatusInternalServerError, ""))
						return
					}
				}
			}
		}
		c := &requestCache{checkers: map[string]*Checker{}}
		next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, cacheKey{}, c)))
	})
}

// checker returns the Checker for ctx's tenant and principal; nil without
// a principal (anonymous callers have no permissions).
func (a *Authz) checker(ctx context.Context) (*Checker, error) {
	t, ok := tenant.Lookup(ctx)
	if !ok {
		return nil, ErrNoTenant
	}
	p, ok := auth.From(ctx)
	if !ok {
		return nil, nil
	}
	subject := SubjectOf(p)
	c, _ := ctx.Value(cacheKey{}).(*requestCache)
	if c != nil {
		c.mu.Lock()
		defer c.mu.Unlock()
		if ch, ok := c.checkers[t+"\x00"+subject]; ok {
			return ch, nil
		}
	}
	ch := &Checker{a: a, tenant: t, subject: subject, roles: p.Roles}
	if c != nil {
		c.checkers[t+"\x00"+subject] = ch
	}
	return ch, nil
}

// Can reports whether the caller in ctx has perm on scope. Without a tenant
// in ctx it fails with ErrNoTenant; without a principal it is false.
func (a *Authz) Can(ctx context.Context, perm, scope string) (bool, error) {
	ch, err := a.checker(ctx)
	if ch == nil || err != nil {
		return false, err
	}
	return ch.Can(ctx, perm, scope)
}

// Scopes lists the scopes on which the caller in ctx has perm, for
// filtering lists in SQL. all is true when perm is granted on All.
func (a *Authz) Scopes(ctx context.Context, perm string) (scopes []string, all bool, err error) {
	ch, err := a.checker(ctx)
	if ch == nil || err != nil {
		return nil, false, err
	}
	return ch.Scopes(ctx, perm)
}

// ScopesOf lists the scopes on which p has perm in the tenant in ctx, or
// reports that p has it on all: Scopes for a principal other than the one
// in ctx, read anew each time.
func (a *Authz) ScopesOf(ctx context.Context, p *auth.Principal, perm string) (scopes []string, all bool, err error) {
	return a.For(tenant.From(ctx), SubjectOf(p)).Scopes(ctx, perm)
}

// Require is chi middleware that allows the request only if the caller has
// perm on the scope returned by scope(r). It fails closed: an error is a
// 500, never a pass. Put it after auth's Require so anonymous callers get
// 401 rather than 403.
func (a *Authz) Require(perm string, scope func(*http.Request) string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ok, err := a.Can(r.Context(), perm, scope(r))
			switch {
			case err != nil:
				a.log.ErrorContext(r.Context(), "checking permission", "perm", perm, "err", err)
				problem.Write(w, r, problem.New(http.StatusInternalServerError, ""))
			case !ok:
				problem.Write(w, r, problem.New(http.StatusForbidden, ""))
			default:
				next.ServeHTTP(w, r)
			}
		})
	}
}

// Can reports whether the subject has perm on scope.
func (c *Checker) Can(ctx context.Context, perm, scope string) (bool, error) {
	if err := c.load(ctx); err != nil {
		return false, err
	}
	for _, s := range []string{scope, All} {
		if p := c.perms[s]; p[perm] || p[everyPerm] {
			return true, nil
		}
	}
	return false, nil
}

// Scopes lists the scopes on which the subject has perm. all is true when
// perm is granted on All, and then scopes is nil.
func (c *Checker) Scopes(ctx context.Context, perm string) (scopes []string, all bool, err error) {
	if err := c.load(ctx); err != nil {
		return nil, false, err
	}
	for s, p := range c.perms {
		if p[perm] || p[everyPerm] {
			if s == All {
				return nil, true, nil
			}
			scopes = append(scopes, s)
		}
	}
	slices.Sort(scopes)
	return scopes, false, nil
}

func (c *Checker) load(ctx context.Context) error {
	c.once.Do(func() {
		q := c.q
		if q == nil {
			q = c.a.db
		}
		c.perms, c.err = c.a.load(ctx, q, c.tenant, c.subject, c.roles)
	})
	return c.err
}

// everyPerm marks an owner grant in a Checker's permissions. It contains a
// space, so no stored permission can equal it (PutRole rejects whitespace).
const everyPerm = " owner"

func (a *Authz) load(ctx context.Context, q Querier, t, subject string, roles []string) (map[string]map[string]bool, error) {
	perms := map[string]map[string]bool{}
	kind, id, _ := strings.Cut(subject, ":")
	var query string
	args := []any{t, subject}
	switch kind {
	case "user":
		if err := a.bootstrap(ctx, t, id, roles); err != nil {
			return nil, err
		}
		var one int
		err := q.QueryRowContext(ctx, a.q(`SELECT 1 FROM tegel_authz_members WHERE tenant_id = $1 AND user_id = $2`), t, id).Scan(&one)
		if errors.Is(err, sql.ErrNoRows) {
			return perms, nil
		}
		if err != nil {
			return nil, err
		}
		query = `g.subject IN ($2, $3) OR g.subject IN (SELECT 'group:' || group_id FROM tegel_authz_group_members WHERE tenant_id = $4 AND user_id = $5)`
		args = append(args, Everyone, t, id)
	case "app":
		query = `g.subject = $2`
	case "guest":
		// Guests have no permissions here; what they may do inside their
		// resource is the owning kit's (ADR-0029). Grant refuses them.
		return perms, nil
	default:
		return nil, fmt.Errorf("%w: subject %q", ErrInvalid, subject)
	}
	rows, err := q.QueryContext(ctx, a.q(`SELECT g.scope, CASE WHEN g.role_id = 'owner' THEN '`+everyPerm+`' ELSE COALESCE(p.perm, '') END
FROM tegel_authz_grants g
LEFT JOIN tegel_authz_role_perms p ON p.tenant_id = g.tenant_id AND p.role_id = g.role_id
WHERE g.tenant_id = $1 AND (`+query+`)`), args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var scope, perm string
		if err := rows.Scan(&scope, &perm); err != nil {
			return nil, err
		}
		if perm == "" {
			continue
		}
		if perms[scope] == nil {
			perms[scope] = map[string]bool{}
		}
		perms[scope][perm] = true
	}
	return perms, rows.Err()
}

// bootstrap makes user a member and owner of tenant t if they have the
// configured bootstrap role, t has no owner, and no one was bootstrapped
// in t before. The bootstrap row makes concurrent first requests agree on
// one winner.
func (a *Authz) bootstrap(ctx context.Context, t, user string, roles []string) error {
	if a.cfg.BootstrapRole == "" || !slices.Contains(roles, a.cfg.BootstrapRole) || !slices.Contains(a.cfg.BootstrapTenants, t) {
		return nil
	}
	if _, done := a.owned.Load(t); done {
		return nil
	}
	won := false
	err := a.db.Tx(ctx, func(tx *sql.Tx) error {
		owned, err := a.exists(ctx, tx, `SELECT 1 FROM tegel_authz_grants WHERE tenant_id = $1 AND role_id = 'owner' AND scope = '*'`, t)
		if err != nil || owned {
			return err
		}
		res, err := tx.ExecContext(ctx, a.q(`INSERT INTO tegel_authz_bootstrap (tenant_id, user_id, created_ms) VALUES ($1, $2, $3)
ON CONFLICT (tenant_id) DO NOTHING`), t, user, a.now().UnixMilli())
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil
		}
		if _, err := tx.ExecContext(ctx, a.q(`INSERT INTO tegel_authz_members (tenant_id, user_id, created_ms) VALUES ($1, $2, $3)
ON CONFLICT (tenant_id, user_id) DO NOTHING`), t, user, a.now().UnixMilli()); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, a.q(`INSERT INTO tegel_authz_grants (tenant_id, subject, role_id, scope) VALUES ($1, $2, 'owner', '*')
ON CONFLICT (tenant_id, subject, role_id, scope) DO NOTHING`), t, "user:"+user); err != nil {
			return err
		}
		won = true
		return nil
	})
	if err != nil {
		return fmt.Errorf("authz: bootstrap: %w", err)
	}
	a.owned.Store(t, true)
	if won {
		a.log.InfoContext(ctx, "bootstrapped tenant owner", "tenant", t, "user", user)
		a.announce(ctx, t, user, "authz.bootstrapped")
	}
	return nil
}

// autoJoin makes user a member of tenant t the first time they use it, when
// t is listed in auto_join_tenants. The joined row outlives the membership,
// so removing a member sticks.
func (a *Authz) autoJoin(ctx context.Context, t, user string) error {
	if !slices.Contains(a.cfg.AutoJoinTenants, t) {
		return nil
	}
	key := t + "\x00" + user
	if _, done := a.joined.Load(key); done {
		return nil
	}
	added := false
	err := a.db.Tx(ctx, func(tx *sql.Tx) error {
		now := a.now().UnixMilli()
		res, err := tx.ExecContext(ctx, a.q(`INSERT INTO tegel_authz_joined (tenant_id, user_id, created_ms) VALUES ($1, $2, $3)
ON CONFLICT (tenant_id, user_id) DO NOTHING`), t, user, now)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil
		}
		res, err = tx.ExecContext(ctx, a.q(`INSERT INTO tegel_authz_members (tenant_id, user_id, created_ms) VALUES ($1, $2, $3)
ON CONFLICT (tenant_id, user_id) DO NOTHING`), t, user, now)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		added = n > 0
		return nil
	})
	if err != nil {
		return fmt.Errorf("authz: auto-join: %w", err)
	}
	a.joined.Store(key, true)
	if added {
		a.log.InfoContext(ctx, "user joined the tenant", "tenant", t, "user", user)
		a.announce(ctx, t, user, "authz.member_joined")
	}
	return nil
}

// announce records an action the middleware took for user and tells the
// OnChange hooks.
func (a *Authz) announce(ctx context.Context, t, user, action string) {
	ctx = tenant.With(ctx, t)
	if a.audit != nil {
		_ = a.audit.RecordChange(ctx, action, actor(ctx), "user:"+user, nil)
	}
	a.mu.Lock()
	hooks := slices.Clone(a.onChange)
	a.mu.Unlock()
	for _, h := range hooks {
		h(ctx, t, []string{user})
	}
}
