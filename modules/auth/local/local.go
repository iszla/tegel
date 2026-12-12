// Package local stores users with passwords in the app's database and
// authenticates them: HTTP Basic, session login routes, first-run setup
// and a `users` command.
package local

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/core/problem"
	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/ratelimit"
	"github.com/iszla/tegel/modules/session"
)

// Errors.
var (
	ErrNotFound        = errors.New("user not found")
	ErrUsernameTaken   = errors.New("username is taken")
	ErrInvalidUsername = errors.New("username must be 1-64 characters: letters, digits, . _ @ -")
	ErrWeakPassword    = errors.New("password is too short")
	ErrSetupDone       = errors.New("setup is already done")
)

// Config is the auth_local config section.
type Config struct {
	MinPasswordLength int `config:"min_password_length"`
	// Bootstrap creates a user at start when there are no users yet, with
	// exactly Bootstrap.Roles (SetupRoles aren't added).
	Bootstrap struct {
		Username string   `config:"username"`
		Password string   `config:"password"`
		Roles    []string `config:"roles"`
	} `config:"bootstrap"`
	// SetupRoles are given to the user created by Setup.
	SetupRoles []string `config:"setup_roles"`
	LoginPath  string   `config:"login_path"`
	LogoutPath string   `config:"logout_path"`
	// CacheTTL keeps successful password checks in memory, so HTTP Basic
	// clients don't pay for argon2 on every request.
	CacheTTL time.Duration `config:"cache_ttl"`
	// HashConcurrency bounds the password hashes (19 MiB each) running at
	// once; 0 means GOMAXPROCS. Requests wait for a slot until their
	// context ends.
	HashConcurrency int `config:"hash_concurrency"`
}

// DefaultConfig returns the defaults.
func DefaultConfig() Config {
	c := Config{MinPasswordLength: 8, SetupRoles: []string{"admin"}, LoginPath: "/auth/login", LogoutPath: "/auth/logout", CacheTTL: 5 * time.Minute}
	c.Bootstrap.Roles = []string{"admin"}
	return c
}

// Validate checks the config.
func (c Config) Validate() error {
	var errs []error
	if c.MinPasswordLength < 1 {
		errs = append(errs, errors.New("min_password_length must be at least 1"))
	}
	if (c.Bootstrap.Username == "") != (c.Bootstrap.Password == "") {
		errs = append(errs, errors.New("bootstrap.username and bootstrap.password must be set together"))
	}
	if c.CacheTTL < 0 {
		errs = append(errs, errors.New("cache_ttl must not be negative"))
	}
	if c.HashConcurrency < 0 {
		errs = append(errs, errors.New("hash_concurrency must not be negative"))
	}
	return errors.Join(errs...)
}

// User is a stored user. It never carries the password hash.
type User struct {
	ID       string    `json:"id"`
	Username string    `json:"username"`
	Name     string    `json:"name,omitempty"`
	Roles    []string  `json:"roles"`
	Disabled bool      `json:"disabled"`
	Created  time.Time `json:"created"`
}

// NewUser is the input for Create and Setup.
type NewUser struct {
	Username string
	Name     string
	Password string
	Roles    []string
}

// Option configures Users.
type Option func(*Users)

// WithSessionRoutes mounts POST login_path and logout_path, which sign in
// and out through modules/session. The app needs session.New.
func WithSessionRoutes() Option { return func(u *Users) { u.routes = true } }

// WithSessions lets the users command end a user's sessions: `users
// passwd` logs them out everywhere. The command runs in its own process,
// so this needs a session store the server shares, such as
// session.NewSQLStore.
func WithSessions(sm *session.Manager) Option { return func(u *Users) { u.sessions = sm } }

// WithClock replaces time.Now (tests).
func WithClock(now func() time.Time) Option { return func(u *Users) { u.now = now } }

type cached struct {
	userID  string
	hash    string
	expires time.Time
}

// Users is the user store and authenticator.
type Users struct {
	app         *core.App
	db          *db.DB
	cfg         Config
	log         *slog.Logger
	routes      bool
	sessions    *session.Manager
	now         func() time.Time
	limiter     *ratelimit.Limiter
	userLimiter *ratelimit.Limiter
	dummy       func() string
	// checkPassword is CheckPassword; tests replace it.
	checkPassword func(hash, password string) (ok, rehash bool, err error)
	// hashing holds a slot per password hash in progress.
	hashing chan struct{}

	mu    sync.Mutex
	cache map[[32]byte]cached
}

// idPrefix starts every local user's ID.
const idPrefix = "usr_"

var (
	placeholder = regexp.MustCompile(`\$\d+`)
	validName   = regexp.MustCompile(`^[a-z0-9][a-z0-9._@-]{0,63}$`)
)

// Migrations are the module's SQL (tables tegel_users, tegel_users_setup).
// The service applies them through its migrations/ folder; see
// modules/migrate.
//
//go:embed migrations/*.sql
var Migrations embed.FS

// New stores users in database, in tables from Migrations (checked at
// start). Failed logins are rate limited per username and client
// (section ratelimit_login, default 10 per minute) and per username across
// clients (section ratelimit_login_user, default 100 per minute).
func New(app *core.App, database *db.DB, opts ...Option) *Users {
	u := &Users{
		app: app, db: database, cfg: DefaultConfig(), log: app.Logger("auth.local"), now: time.Now,
		cache: map[[32]byte]cached{}, checkPassword: CheckPassword,
		dummy: sync.OnceValue(func() string { h, _ := HashPassword("tegel dummy password"); return h }),
	}
	for _, o := range opts {
		o(u)
	}
	u.limiter = ratelimit.New(app, "login", ratelimit.Rate{Limit: 10, Period: time.Minute}, ratelimit.WithClock(u.now))
	u.userLimiter = ratelimit.New(app, "login_user", ratelimit.Rate{Limit: 100, Period: time.Minute}, ratelimit.WithClock(u.now))
	err := app.Bind("auth_local", &u.cfg)
	slots := u.cfg.HashConcurrency
	if slots <= 0 {
		slots = runtime.GOMAXPROCS(0)
	}
	u.hashing = make(chan struct{}, slots)
	if err != nil {
		return u
	}
	app.Hook(core.Hook{Name: "auth.local", Start: u.start})
	if u.routes {
		app.Routes(func(r chi.Router) {
			r.Post(u.cfg.LoginPath, u.login)
			r.Post(u.cfg.LogoutPath, u.logout)
		})
	}
	app.Command(core.Command{Name: "users", Usage: "users list | create <name> [--role r]... | passwd <name>", WithHooks: true, Run: u.command})
	return u
}

func (u *Users) q(query string) string {
	if u.db.Dialect() == db.Postgres {
		return query
	}
	return placeholder.ReplaceAllString(query, "?")
}

func (u *Users) start(ctx context.Context) error {
	if err := u.db.CheckTables(ctx, "auth/local", map[string][]string{
		"tegel_users":       {"id", "username", "name", "password_hash", "roles", "disabled", "created_ms"},
		"tegel_users_setup": {"id"},
	}); err != nil {
		return err
	}
	b := u.cfg.Bootstrap
	if b.Username == "" {
		return nil
	}
	_, err := u.setup(ctx, NewUser{Username: b.Username, Password: b.Password, Roles: b.Roles}, nil)
	switch {
	case errors.Is(err, ErrSetupDone):
		u.log.InfoContext(ctx, "users exist, bootstrap user not created", "username", b.Username)
		return nil
	case err != nil:
		return fmt.Errorf("auth/local: bootstrap user: %w", err)
	}
	u.log.InfoContext(ctx, "created bootstrap user", "username", b.Username)
	return nil
}

func normalize(username string) string { return strings.ToLower(strings.TrimSpace(username)) }

func (u *Users) prepare(nu NewUser) (NewUser, string, error) {
	nu.Username = normalize(nu.Username)
	if !validName.MatchString(nu.Username) {
		return nu, "", ErrInvalidUsername
	}
	if len([]rune(nu.Password)) < u.cfg.MinPasswordLength {
		return nu, "", fmt.Errorf("%w: at least %d characters", ErrWeakPassword, u.cfg.MinPasswordLength)
	}
	if nu.Roles == nil {
		nu.Roles = []string{}
	}
	hash, err := HashPassword(nu.Password)
	return nu, hash, err
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func (u *Users) insert(ctx context.Context, ex execer, nu NewUser, hash string) (User, error) {
	user := User{ID: idPrefix + strings.ToLower(rand.Text()[:16]), Username: nu.Username, Name: nu.Name, Roles: nu.Roles, Created: u.now().UTC().Truncate(time.Millisecond)}
	roles, _ := json.Marshal(user.Roles)
	res, err := ex.ExecContext(ctx, u.q(`INSERT INTO tegel_users (id, username, name, password_hash, roles, disabled, created_ms)
VALUES ($1, $2, $3, $4, $5, FALSE, $6) ON CONFLICT (username) DO NOTHING`),
		user.ID, user.Username, user.Name, hash, string(roles), user.Created.UnixMilli())
	if err != nil {
		return User{}, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return User{}, errors.Join(ErrUsernameTaken, err)
	}
	return user, nil
}

// Create adds a user.
func (u *Users) Create(ctx context.Context, nu NewUser) (User, error) {
	nu, hash, err := u.prepare(nu)
	if err != nil {
		return User{}, err
	}
	return u.insert(ctx, u.db, nu, hash)
}

// SetupDone reports whether any user exists.
func (u *Users) SetupDone(ctx context.Context) (bool, error) {
	n, err := u.Count(ctx)
	return n > 0, err
}

// Setup creates the first user, with setup_roles added, and fails with
// ErrSetupDone once any user exists. Concurrent calls create one user.
func (u *Users) Setup(ctx context.Context, nu NewUser) (User, error) {
	return u.setup(ctx, nu, u.cfg.SetupRoles)
}

// setup is Setup with the roles to add; bootstrap adds none, so
// bootstrap.roles stands as configured.
func (u *Users) setup(ctx context.Context, nu NewUser, extraRoles []string) (User, error) {
	nu, hash, err := u.prepare(nu)
	if err != nil {
		return User{}, err
	}
	for _, r := range extraRoles {
		if !slices.Contains(nu.Roles, r) {
			nu.Roles = append(nu.Roles, r)
		}
	}
	var user User
	var lockErr error
	err = u.db.Tx(ctx, func(tx *sql.Tx) error {
		// The lock row serializes setups; it never outlives the transaction.
		if _, err := tx.ExecContext(ctx, u.q(`INSERT INTO tegel_users_setup (id) VALUES (1)`)); err != nil {
			lockErr = err
			return err
		}
		var n int
		if err := tx.QueryRowContext(ctx, u.q(`SELECT COUNT(*) FROM tegel_users`)).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return ErrSetupDone
		}
		var err error
		if user, err = u.insert(ctx, tx, nu, hash); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, u.q(`DELETE FROM tegel_users_setup`))
		return err
	})
	if lockErr != nil {
		// Losing the race to a concurrent setup means setup is done; any
		// other failure (no privilege, lost connection) is reported as is.
		if done, cerr := u.SetupDone(ctx); cerr == nil && done {
			return User{}, ErrSetupDone
		}
		return User{}, fmt.Errorf("setup lock: %w", lockErr)
	}
	return user, err
}

const columns = `id, username, name, roles, disabled, created_ms`

type scanner interface{ Scan(dest ...any) error }

func scanUser(s scanner, extra ...any) (User, error) {
	var user User
	var roles string
	var created int64
	if err := s.Scan(append([]any{&user.ID, &user.Username, &user.Name, &roles, &user.Disabled, &created}, extra...)...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return User{}, ErrNotFound
		}
		return User{}, err
	}
	if err := json.Unmarshal([]byte(roles), &user.Roles); err != nil {
		return User{}, fmt.Errorf("user %s roles: %w", user.ID, err)
	}
	user.Created = time.UnixMilli(created).UTC()
	return user, nil
}

// Get returns a user by ID.
func (u *Users) Get(ctx context.Context, id string) (User, error) {
	return scanUser(u.db.QueryRowContext(ctx, u.q(`SELECT `+columns+` FROM tegel_users WHERE id = $1`), id))
}

// GetByUsername returns a user by username (case-insensitive).
func (u *Users) GetByUsername(ctx context.Context, username string) (User, error) {
	return scanUser(u.db.QueryRowContext(ctx, u.q(`SELECT `+columns+` FROM tegel_users WHERE username = $1`), normalize(username)))
}

// List returns all users by username.
func (u *Users) List(ctx context.Context) ([]User, error) {
	rows, err := u.db.QueryContext(ctx, u.q(`SELECT `+columns+` FROM tegel_users ORDER BY username`))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []User
	for rows.Next() {
		user, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, user)
	}
	return out, rows.Err()
}

// People returns the users with ids, for auth.Directory. A person's name is
// their username.
func (u *Users) People(ctx context.Context, ids []string) (map[string]auth.Person, error) {
	out := map[string]auth.Person{}
	for chunk := range slices.Chunk(ids, 500) {
		marks, args := make([]string, len(chunk)), make([]any, len(chunk))
		for i, id := range chunk {
			marks[i], args[i] = fmt.Sprintf("$%d", i+1), id
		}
		found, err := u.people(ctx, `WHERE id IN (`+strings.Join(marks, ", ")+`)`, args...)
		if err != nil {
			return nil, err
		}
		for _, p := range found {
			out[p.ID] = p
		}
	}
	return out, nil
}

// escapeLike makes q match literally in LIKE … ESCAPE '\'.
func escapeLike(q string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q)
}

// SearchPeople finds users whose username contains q, for auth.Directory.
func (u *Users) SearchPeople(ctx context.Context, q string, limit int) ([]auth.Person, error) {
	return u.people(ctx, `WHERE username LIKE $1 ESCAPE '\' ORDER BY username LIMIT $2`,
		"%"+escapeLike(strings.ToLower(q))+"%", limit)
}

func (u *Users) people(ctx context.Context, rest string, args ...any) ([]auth.Person, error) {
	rows, err := u.db.QueryContext(ctx, u.q(`SELECT id, username FROM tegel_users `+rest), args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []auth.Person{}
	for rows.Next() {
		var p auth.Person
		if err := rows.Scan(&p.ID, &p.Name); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// SignInURL is empty, for auth.Directory: local users sign in by posting
// their username and password to login_path.
func (u *Users) SignInURL() string { return "" }

// Count returns the number of users.
func (u *Users) Count(ctx context.Context) (int, error) {
	var n int
	err := u.db.QueryRowContext(ctx, u.q(`SELECT COUNT(*) FROM tegel_users`)).Scan(&n)
	return n, err
}

func (u *Users) update(ctx context.Context, id, set string, arg any) error {
	res, err := u.db.ExecContext(ctx, u.q(`UPDATE tegel_users SET `+set+` = $1 WHERE id = $2`), arg, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(ErrNotFound, err)
	}
	u.forget(id)
	return nil
}

// SetPassword replaces a user's password.
func (u *Users) SetPassword(ctx context.Context, id, password string) error {
	if len([]rune(password)) < u.cfg.MinPasswordLength {
		return fmt.Errorf("%w: at least %d characters", ErrWeakPassword, u.cfg.MinPasswordLength)
	}
	hash, err := HashPassword(password)
	if err != nil {
		return err
	}
	return u.update(ctx, id, "password_hash", hash)
}

// SetPasswordHash stores an existing hash (argon2id PHC or bcrypt), for
// importing users from another system. bcrypt hashes are upgraded to
// argon2id at the user's next successful login.
func (u *Users) SetPasswordHash(ctx context.Context, id, hash string) error {
	if _, _, err := CheckPassword(hash, ""); errors.Is(err, errUnknownHash) {
		return err
	}
	return u.update(ctx, id, "password_hash", hash)
}

// SetRoles replaces a user's roles.
func (u *Users) SetRoles(ctx context.Context, id string, roles []string) error {
	if roles == nil {
		roles = []string{}
	}
	b, _ := json.Marshal(roles)
	return u.update(ctx, id, "roles", string(b))
}

// SetDisabled blocks or unblocks a user's logins.
func (u *Users) SetDisabled(ctx context.Context, id string, disabled bool) error {
	return u.update(ctx, id, "disabled", disabled)
}

// Delete removes a user.
func (u *Users) Delete(ctx context.Context, id string) error {
	res, err := u.db.ExecContext(ctx, u.q(`DELETE FROM tegel_users WHERE id = $1`), id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(ErrNotFound, err)
	}
	u.forget(id)
	return nil
}

func (u *Users) forget(id string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	for k, c := range u.cache {
		if c.userID == id {
			delete(u.cache, k)
		}
	}
}

// Active refuses principals of users that are disabled or no longer
// exist, so their sessions and API tokens stop working at once, and drops
// the roles a user has lost since the principal was issued (roles added
// since need a new login or token). Subjects that aren't local users pass.
// Wire it with authn.CheckSubjects(users.Active).
func (u *Users) Active(ctx context.Context, p *auth.Principal) error {
	if !strings.HasPrefix(p.Subject, idPrefix) {
		return nil
	}
	var disabled bool
	var roles string
	err := u.db.QueryRowContext(ctx, u.q(`SELECT disabled, roles FROM tegel_users WHERE id = $1`), p.Subject).Scan(&disabled, &roles)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return auth.ErrInvalidCredentials
	case err != nil:
		return fmt.Errorf("%w: %w", auth.ErrUnavailable, err)
	case disabled:
		return auth.ErrInvalidCredentials
	}
	var current []string
	if err := json.Unmarshal([]byte(roles), &current); err != nil {
		return fmt.Errorf("user %s roles: %w", p.Subject, err)
	}
	kept := make([]string, 0, len(p.Roles))
	for _, r := range p.Roles {
		if slices.Contains(current, r) {
			kept = append(kept, r)
		}
	}
	p.Roles = kept
	return nil
}

func principal(user User) *auth.Principal {
	return &auth.Principal{Subject: user.ID, Name: user.Username, Roles: user.Roles}
}

// hashSlot waits for one of the hash_concurrency slots, so a flood of
// logins can't run thousands of 19 MiB hashes at once. A request whose
// context ends first is unavailable (503).
func (u *Users) hashSlot(ctx context.Context) (release func(), err error) {
	select {
	case u.hashing <- struct{}{}:
		return func() { <-u.hashing }, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("%w: waiting to check a password: %w", auth.ErrUnavailable, ctx.Err())
	}
}

// Verify checks a username and password. Wrong credentials, unknown or
// disabled users and throttled usernames all return
// auth.ErrInvalidCredentials. Password checks run at most hash_concurrency
// at a time; one that can't start before ctx ends returns
// auth.ErrUnavailable.
func (u *Users) Verify(ctx context.Context, username, password string) (*auth.Principal, error) {
	username = normalize(username)
	userKey := "user:" + username
	client, _ := ctx.Value(clientKey{}).(string)
	key := userKey + "|" + client
	var hash string
	user, err := scanUser(u.db.QueryRowContext(ctx, u.q(`SELECT `+columns+`, password_hash FROM tegel_users WHERE username = $1`), username), &hash)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, fmt.Errorf("%w: %w", auth.ErrUnavailable, err)
	}
	found := err == nil
	// A recently verified password (HTTP Basic sends it on every request)
	// skips the hash and the throttle: only a correct password hits it.
	cacheKey := sha256.Sum256([]byte(username + "\x00" + password))
	if found && !user.Disabled {
		u.mu.Lock()
		c, hit := u.cache[cacheKey]
		u.mu.Unlock()
		if hit && c.hash == hash && c.userID == user.ID && u.now().Before(c.expires) {
			return principal(user), nil
		}
	}
	// Per username and client first, so one client guessing can't lock
	// the owner out; then a higher ceiling per username across clients.
	if ok, _ := u.limiter.Allow(ctx, key); !ok {
		u.log.WarnContext(ctx, "login throttled", "username", username, "client", client)
		return nil, auth.ErrInvalidCredentials
	}
	if ok, _ := u.userLimiter.Allow(ctx, userKey); !ok {
		u.log.WarnContext(ctx, "login throttled for all clients", "username", username)
		return nil, auth.ErrInvalidCredentials
	}
	release, err := u.hashSlot(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	if !found {
		_, _, _ = u.checkPassword(u.dummy(), password)
		return nil, auth.ErrInvalidCredentials
	}
	// Disabled users pay for the check too, so timing doesn't reveal them.
	ok, rehash, err := u.checkPassword(hash, password)
	if err != nil {
		u.log.ErrorContext(ctx, "checking password", "user", user.ID, "err", err)
		return nil, auth.ErrInvalidCredentials
	}
	if !ok || user.Disabled {
		return nil, auth.ErrInvalidCredentials
	}
	u.limiter.Reset(ctx, key)
	if rehash {
		if newHash, err := HashPassword(password); err == nil {
			if _, err := u.db.ExecContext(ctx, u.q(`UPDATE tegel_users SET password_hash = $1 WHERE id = $2 AND password_hash = $3`), newHash, user.ID, hash); err == nil {
				hash = newHash
			}
		}
	}
	if u.cfg.CacheTTL > 0 {
		u.mu.Lock()
		u.cache[cacheKey] = cached{userID: user.ID, hash: hash, expires: u.now().Add(u.cfg.CacheTTL)}
		u.mu.Unlock()
	}
	return principal(user), nil
}

// Basic is an HTTP Basic authenticator for these users; name is the realm
// and the scheme name.
func (u *Users) Basic(name string) auth.Authenticator {
	return clientBasic{auth.Basic(name, u.Verify)}
}

// clientBasic tells Verify the client IP, for the throttle.
type clientBasic struct{ auth.Authenticator }

func (b clientBasic) Authenticate(r *http.Request) (*auth.Principal, error) {
	return b.Authenticator.Authenticate(r.WithContext(WithClient(r.Context(), ratelimit.ByIP(r))))
}

type clientKey struct{}

// WithClient tells Verify who is calling, e.g. ratelimit.ByIP(r), so failed
// logins are throttled per username and client. The login routes and Basic
// do this themselves; call it in your own login flows.
func WithClient(ctx context.Context, client string) context.Context {
	return context.WithValue(ctx, clientKey{}, client)
}

// Me is the login response.
type Me struct {
	ID       string   `json:"id"`
	Username string   `json:"username"`
	Roles    []string `json:"roles"`
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (u *Users) login(w http.ResponseWriter, r *http.Request) {
	var in loginRequest
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			problem.Write(w, r, problem.New(http.StatusBadRequest, "invalid JSON"))
			return
		}
	} else {
		in.Username, in.Password = r.PostFormValue("username"), r.PostFormValue("password")
	}
	p, err := u.Verify(WithClient(r.Context(), ratelimit.ByIP(r)), in.Username, in.Password)
	switch {
	case errors.Is(err, auth.ErrInvalidCredentials):
		problem.Write(w, r, problem.New(http.StatusUnauthorized, "wrong username or password"))
		return
	case err != nil:
		u.log.ErrorContext(r.Context(), "login", "err", err)
		problem.Write(w, r, problem.New(http.StatusServiceUnavailable, ""))
		return
	}
	p.Scheme = "session"
	if err := auth.Login(r.Context(), p); err != nil {
		u.log.ErrorContext(r.Context(), "starting session", "err", err)
		problem.Write(w, r, problem.New(http.StatusInternalServerError, ""))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(Me{ID: p.Subject, Username: p.Name, Roles: p.Roles})
}

func (u *Users) logout(w http.ResponseWriter, r *http.Request) {
	auth.Logout(r.Context())
	w.WriteHeader(http.StatusNoContent)
}

func (u *Users) command(ctx context.Context, args []string) error {
	out := u.app.Stdout()
	usage := errors.New("usage: users list | create <name> [--role r]... | passwd <name>")
	if len(args) == 0 {
		return usage
	}
	readPassword := func() (string, error) {
		_, _ = fmt.Fprint(out, "password: ")
		line, err := bufio.NewReader(u.app.Stdin()).ReadString('\n')
		line = strings.TrimRight(line, "\r\n")
		if line == "" && err != nil {
			return "", fmt.Errorf("reading password: %w", err)
		}
		return line, nil
	}
	switch args[0] {
	case "list":
		users, err := u.List(ctx)
		if err != nil {
			return err
		}
		for _, user := range users {
			state := ""
			if user.Disabled {
				state = " (disabled)"
			}
			_, _ = fmt.Fprintf(out, "%-24s %-22s %s%s\n", user.Username, user.ID, strings.Join(user.Roles, ","), state)
		}
		return nil
	case "create":
		if len(args) < 2 {
			return usage
		}
		var roles []string
		for i := 2; i < len(args); i++ {
			if args[i] != "--role" || i+1 >= len(args) {
				return usage
			}
			roles = append(roles, args[i+1])
			i++
		}
		pw, err := readPassword()
		if err != nil {
			return err
		}
		user, err := u.Create(ctx, NewUser{Username: args[1], Password: pw, Roles: roles})
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(out, "\ncreated %s (%s)\n", user.Username, user.ID)
		return nil
	case "passwd":
		if len(args) != 2 {
			return usage
		}
		user, err := u.GetByUsername(ctx, args[1])
		if err != nil {
			return err
		}
		pw, err := readPassword()
		if err != nil {
			return err
		}
		if err := u.SetPassword(ctx, user.ID, pw); err != nil {
			return err
		}
		_, _ = fmt.Fprintln(out, "\npassword changed")
		if u.sessions == nil {
			return nil
		}
		n, err := u.sessions.DestroyOwner(ctx, user.ID, nil)
		if err != nil {
			return fmt.Errorf("ending sessions: %w", err)
		}
		_, _ = fmt.Fprintf(out, "sessions ended: %d\n", n)
		return nil
	}
	return usage
}
