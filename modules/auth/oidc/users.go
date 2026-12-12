package oidc

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/db"
)

// Errors.
var (
	ErrUserNotFound = errors.New("user not found")
	errNoUserStore  = errors.New("auth/oidc: no user store: pass oidc.WithUserStore(db) to oidc.New")
)

// Migrations are the SQL of WithUserStore (table tegel_oidc_users). The
// service applies them through its migrations/ folder; see modules/migrate.
//
//go:embed migrations/*.sql
var Migrations embed.FS

// WithUserStore records everyone who signs in through the browser flow in
// database (table tegel_oidc_users, from Migrations), so the service can
// look users up and show their names. It makes *OIDC an auth.Directory and
// adds the `users list` command.
func WithUserStore(database *db.DB) Option { return func(o *OIDC) { o.db = database } }

// User is someone who has signed in, as the provider described them the
// last time.
type User struct {
	// ID is the provider's sub claim.
	ID       string
	Username string
	Name     string
	Email    string
	Roles    []string
	Status   Status
	// Created is the first sign-in, LastLogin the latest.
	Created, LastLogin time.Time
}

var placeholder = regexp.MustCompile(`\$\d+`)

// q adapts query to the dialect. On SQLite every $N becomes a positional
// ?, so placeholders must appear in the order of their numbers.
func (o *OIDC) q(query string) string {
	if o.db.Dialect() == db.Postgres {
		return query
	}
	return placeholder.ReplaceAllString(query, "?")
}

// initUsers registers the store's table check and command.
func (o *OIDC) initUsers(app *core.App) {
	if o.db == nil {
		return
	}
	app.Hook(core.Hook{Name: "oidc.users", Start: func(ctx context.Context) error {
		return o.db.CheckTables(ctx, "auth/oidc", map[string][]string{
			"tegel_oidc_users": {"id", "username", "name", "email", "roles", "search", "created_ms", "last_login_ms", "status", "status_ms"},
		})
	}})
	app.Command(core.Command{Name: "users", Usage: "users list   people who have signed in", WithHooks: true, Run: func(ctx context.Context, args []string) error {
		if len(args) != 1 || args[0] != "list" {
			return errors.New("usage: users list (users are managed at the OpenID provider)")
		}
		users, err := o.Users(ctx)
		if err != nil {
			return err
		}
		for _, u := range users {
			_, _ = fmt.Fprintf(app.Stdout(), "%-24s %-36s %-19s %-8s %s\n", u.Username, u.ID, u.LastLogin.Format(time.DateTime), u.Status, strings.Join(u.Roles, ","))
		}
		return nil
	}})
}

// record stores the signed-in user. Signing in shows that the user is
// active, unless the provider said otherwise after issuing the ID token.
func (o *OIDC) record(ctx context.Context, p *auth.Principal, issued time.Time) error {
	if o.db == nil {
		return nil
	}
	roles, err := json.Marshal(p.Roles)
	if err != nil {
		return err
	}
	username, now := p.Attrs[UsernameAttr], o.now().UnixMilli()
	_, err = o.db.ExecContext(ctx, o.q(`INSERT INTO tegel_oidc_users (id, username, name, email, roles, search, created_ms, last_login_ms, status, status_ms)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'active', $9)
ON CONFLICT (id) DO UPDATE SET username = excluded.username, name = excluded.name, email = excluded.email,
	roles = excluded.roles, search = excluded.search, last_login_ms = excluded.last_login_ms,
	status = CASE WHEN tegel_oidc_users.status_ms < excluded.status_ms THEN 'active' ELSE tegel_oidc_users.status END,
	status_ms = CASE WHEN tegel_oidc_users.status_ms < excluded.status_ms THEN excluded.status_ms ELSE tegel_oidc_users.status_ms END`),
		p.Subject, username, p.Name, p.Attrs["email"], string(roles), strings.ToLower(p.Name+" "+username), now, now, issued.UnixMilli())
	if err != nil {
		return fmt.Errorf("recording the user: %w", err)
	}
	return nil
}

const userColumns = `id, username, name, email, roles, status, created_ms, last_login_ms`

func scanUser(s interface{ Scan(dest ...any) error }) (User, error) {
	var u User
	var roles string
	var created, last int64
	if err := s.Scan(&u.ID, &u.Username, &u.Name, &u.Email, &roles, &u.Status, &created, &last); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return User{}, ErrUserNotFound
		}
		return User{}, err
	}
	if err := json.Unmarshal([]byte(roles), &u.Roles); err != nil {
		return User{}, fmt.Errorf("user %s roles: %w", u.ID, err)
	}
	u.Created, u.LastLogin = time.UnixMilli(created).UTC(), time.UnixMilli(last).UTC()
	return u, nil
}

func (o *OIDC) users(ctx context.Context, rest string, args ...any) ([]User, error) {
	if o.db == nil {
		return nil, errNoUserStore
	}
	rows, err := o.db.QueryContext(ctx, o.q(`SELECT `+userColumns+` FROM tegel_oidc_users `+rest), args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// Users lists everyone who has signed in, by name.
func (o *OIDC) Users(ctx context.Context) ([]User, error) {
	return o.users(ctx, `ORDER BY search, id`)
}

// Get returns the user with id (the sub claim), or ErrUserNotFound.
func (o *OIDC) Get(ctx context.Context, id string) (User, error) {
	if o.db == nil {
		return User{}, errNoUserStore
	}
	return scanUser(o.db.QueryRowContext(ctx, o.q(`SELECT `+userColumns+` FROM tegel_oidc_users WHERE id = $1`), id))
}

// People returns the users with ids, for auth.Directory.
func (o *OIDC) People(ctx context.Context, ids []string) (map[string]auth.Person, error) {
	out := map[string]auth.Person{}
	for chunk := range slices.Chunk(ids, 500) {
		marks, args := make([]string, len(chunk)), make([]any, len(chunk))
		for i, id := range chunk {
			marks[i], args[i] = fmt.Sprintf("$%d", i+1), id
		}
		users, err := o.users(ctx, `WHERE id IN (`+strings.Join(marks, ", ")+`)`, args...)
		if err != nil {
			return nil, err
		}
		for _, u := range users {
			out[u.ID] = auth.Person{ID: u.ID, Name: u.Name}
		}
	}
	return out, nil
}

// escapeLike makes q match literally in LIKE … ESCAPE '\'.
func escapeLike(q string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q)
}

// SearchPeople finds users whose name or username contains q, for
// auth.Directory. Deleted users aren't found.
func (o *OIDC) SearchPeople(ctx context.Context, q string, limit int) ([]auth.Person, error) {
	users, err := o.users(ctx, `WHERE search LIKE $1 ESCAPE '\' AND status <> 'deleted' ORDER BY search, id LIMIT $2`,
		"%"+escapeLike(strings.ToLower(q))+"%", limit)
	if err != nil {
		return nil, err
	}
	out := make([]auth.Person, len(users))
	for i, u := range users {
		out[i] = auth.Person{ID: u.ID, Name: u.Name}
	}
	return out, nil
}

// SignInURL is login_path, for auth.Directory.
func (o *OIDC) SignInURL() string { return o.cfg.LoginPath }

// Active refuses users the provider has reported as disabled or deleted,
// and drops the roles a user no longer had at their latest sign-in or in
// the provider's latest report, so sessions and API tokens lose them too.
// The provider's own access tokens stand until they expire, and so do
// principals it has no record of. Wire it with
// authn.CheckSubjects(users.Active).
func (o *OIDC) Active(ctx context.Context, p *auth.Principal) error {
	if o.db == nil || p.Scheme == bearerScheme {
		return nil
	}
	u, err := o.Get(ctx, p.Subject)
	switch {
	case errors.Is(err, ErrUserNotFound):
		return nil
	case err != nil:
		return fmt.Errorf("%w: %w", auth.ErrUnavailable, err)
	}
	if u.Status != StatusActive {
		return auth.ErrInvalidCredentials
	}
	kept := make([]string, 0, len(p.Roles))
	for _, r := range p.Roles {
		if slices.Contains(u.Roles, r) {
			kept = append(kept, r)
		}
	}
	p.Roles = kept
	return nil
}
