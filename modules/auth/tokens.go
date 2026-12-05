package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/tenant"
)

// Tokens issues long-lived, revocable API tokens (for devices, scripts,
// integrations) and authenticates them as bearer tokens. Only a SHA-256 hash
// of each token is stored.
//
// A token issued with a tenant in ctx (modules/tenant) only authenticates
// requests for that tenant, so the tenant resolver must run before auth:
// construct tenant.New before auth.New.
type Tokens struct {
	db     *db.DB
	table  string
	prefix string
	now    func() time.Time
}

// TokenOption configures Tokens.
type TokenOption func(*Tokens)

// WithTokenPrefix sets the token prefix (default "tok_"). A distinct prefix
// makes leaked tokens easy to find with secret scanners.
func WithTokenPrefix(p string) TokenOption { return func(t *Tokens) { t.prefix = p } }

// WithTokenTable sets the table name (default tegel_api_tokens).
func WithTokenTable(name string) TokenOption { return func(t *Tokens) { t.table = name } }

// WithTokenClock replaces time.Now, for tests.
func WithTokenClock(now func() time.Time) TokenOption { return func(t *Tokens) { t.now = now } }

var (
	tableName   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	placeholder = regexp.MustCompile(`\$\d+`)
)

// NewTokens stores tokens in database. Its table is created at start if it
// doesn't exist, so construct it after the database.
func NewTokens(app *core.App, database *db.DB, opts ...TokenOption) *Tokens {
	t := &Tokens{db: database, table: "tegel_api_tokens", prefix: "tok_", now: time.Now}
	for _, o := range opts {
		o(t)
	}
	if !tableName.MatchString(t.table) {
		app.AddError(fmt.Errorf("auth: token table %q is not a valid identifier", t.table))
		return t
	}
	app.Hook(core.Hook{Name: "auth.tokens", Start: t.init})
	return t
}

func (t *Tokens) q(query string) string {
	query = strings.ReplaceAll(query, "{table}", t.table)
	if t.db.Dialect() == db.Postgres {
		return query
	}
	return placeholder.ReplaceAllString(query, "?")
}

func (t *Tokens) init(ctx context.Context) error {
	_, err := t.db.ExecContext(ctx, t.q(`CREATE TABLE IF NOT EXISTS {table} (
	id           TEXT PRIMARY KEY,
	hash         TEXT NOT NULL UNIQUE,
	subject      TEXT NOT NULL,
	label        TEXT NOT NULL,
	principal    TEXT NOT NULL,
	created_ms   BIGINT NOT NULL,
	expires_ms   BIGINT NOT NULL,
	last_used_ms BIGINT NOT NULL,
	tenant_id    TEXT NOT NULL DEFAULT ''
)`))
	if err != nil {
		return fmt.Errorf("auth tokens: %w", err)
	}
	// Tables created before tenant_id existed get the column; their tokens
	// stay valid for every tenant.
	if _, err := t.db.ExecContext(ctx, t.q(`SELECT tenant_id FROM {table} WHERE 1 = 0`)); err != nil {
		if _, err := t.db.ExecContext(ctx, t.q(`ALTER TABLE {table} ADD COLUMN tenant_id TEXT NOT NULL DEFAULT ''`)); err != nil {
			return fmt.Errorf("auth tokens: adding tenant_id: %w", err)
		}
	}
	_, err = t.db.ExecContext(ctx, t.q(`CREATE INDEX IF NOT EXISTS {table}_subject ON {table} (subject)`))
	return err
}

// TokenSpec describes a token to issue.
type TokenSpec struct {
	// Principal is who the token authenticates as. Subject is required.
	Principal Principal
	// Label tells the owner which token is which, e.g. "Backup agent".
	Label string
	// Expires is when the token stops working; zero means never.
	Expires time.Time
	// Tenant binds the token to one tenant. Filled from the tenant in ctx
	// when empty; a token without a tenant works for every tenant.
	Tenant string
}

// TokenInfo describes an issued token, without the token itself.
type TokenInfo struct {
	ID       string    `json:"id"`
	Subject  string    `json:"subject"`
	Label    string    `json:"label"`
	Tenant   string    `json:"tenant,omitempty"`
	Roles    []string  `json:"roles,omitempty"`
	Created  time.Time `json:"created"`
	Expires  time.Time `json:"expires,omitzero"`
	LastUsed time.Time `json:"last_used,omitzero"`
}

func random(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}

func tokenHash(tok string) string {
	sum := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(sum[:])
}

func millis(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func fromMillis(ms int64) time.Time {
	if ms == 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms).UTC()
}

// Issue creates a token. The token is returned only here: show it to the
// user once.
func (t *Tokens) Issue(ctx context.Context, spec TokenSpec) (string, TokenInfo, error) {
	if spec.Principal.Subject == "" {
		return "", TokenInfo{}, errors.New("auth: token principal needs a subject")
	}
	p := spec.Principal
	p.Scheme = ""
	data, err := json.Marshal(p)
	if err != nil {
		return "", TokenInfo{}, err
	}
	if spec.Tenant == "" {
		spec.Tenant, _ = tenant.Lookup(ctx)
	}
	tok := t.prefix + base64.RawURLEncoding.EncodeToString(random(32))
	info := TokenInfo{
		ID: hex.EncodeToString(random(12)), Subject: p.Subject, Label: spec.Label, Tenant: spec.Tenant, Roles: p.Roles,
		Created: t.now().UTC(), Expires: spec.Expires,
	}
	_, err = t.db.ExecContext(ctx, t.q(`INSERT INTO {table} (id, hash, subject, label, principal, created_ms, expires_ms, last_used_ms, tenant_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, 0, $8)`), info.ID, tokenHash(tok), info.Subject, info.Label, string(data), millis(info.Created), millis(info.Expires), info.Tenant)
	if err != nil {
		return "", TokenInfo{}, fmt.Errorf("auth: issuing token: %w", err)
	}
	return tok, info, nil
}

// List returns subject's tokens, oldest first. With a tenant in ctx it
// returns only the tokens bound to that tenant.
func (t *Tokens) List(ctx context.Context, subject string) ([]TokenInfo, error) {
	query, args := `SELECT id, label, principal, created_ms, expires_ms, last_used_ms, tenant_id FROM {table} WHERE subject = $1`, []any{subject}
	if id, ok := tenant.Lookup(ctx); ok {
		query, args = query+` AND tenant_id = $2`, append(args, id)
	}
	rows, err := t.db.QueryContext(ctx, t.q(query+` ORDER BY created_ms, id`), args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []TokenInfo
	for rows.Next() {
		var info TokenInfo
		var principal string
		var created, expires, used int64
		if err := rows.Scan(&info.ID, &info.Label, &principal, &created, &expires, &used, &info.Tenant); err != nil {
			return nil, err
		}
		var p Principal
		if err := json.Unmarshal([]byte(principal), &p); err != nil {
			return nil, err
		}
		info.Subject, info.Roles = subject, p.Roles
		info.Created, info.Expires, info.LastUsed = fromMillis(created), fromMillis(expires), fromMillis(used)
		out = append(out, info)
	}
	return out, rows.Err()
}

// Revoke deletes the token with id. Revoking an unknown id is not an error.
func (t *Tokens) Revoke(ctx context.Context, id string) error {
	_, err := t.db.ExecContext(ctx, t.q(`DELETE FROM {table} WHERE id = $1`), id)
	return err
}

// RevokeAll deletes all of subject's tokens and returns how many there were.
func (t *Tokens) RevokeAll(ctx context.Context, subject string) (int, error) {
	res, err := t.db.ExecContext(ctx, t.q(`DELETE FROM {table} WHERE subject = $1`), subject)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// Scheme implements Authenticator.
func (t *Tokens) Scheme() Scheme {
	return Scheme{Name: "token", Type: "http", HTTPScheme: "bearer", Challenge: "Bearer", Description: "API token (" + t.prefix + "…)"}
}

// Authenticate implements Authenticator. Bearer tokens without the prefix
// are left to other authenticators.
func (t *Tokens) Authenticate(r *http.Request) (*Principal, error) {
	tok, ok := bearerToken(r)
	if !ok || !strings.HasPrefix(tok, t.prefix) {
		return nil, nil
	}
	ctx := r.Context()
	var id, principal, bound string
	var expires, used int64
	err := t.db.QueryRowContext(ctx, t.q(`SELECT id, principal, expires_ms, last_used_ms, tenant_id FROM {table} WHERE hash = $1`), tokenHash(tok)).
		Scan(&id, &principal, &expires, &used, &bound)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrInvalidCredentials
	}
	if err != nil {
		return nil, err
	}
	if bound != "" {
		if got, ok := tenant.Lookup(ctx); !ok || got != bound {
			return nil, ErrInvalidCredentials
		}
	}
	now := t.now()
	if expires != 0 && now.UnixMilli() >= expires {
		return nil, ErrInvalidCredentials
	}
	var p Principal
	if err := json.Unmarshal([]byte(principal), &p); err != nil {
		return nil, err
	}
	if now.UnixMilli()-used >= time.Minute.Milliseconds() {
		if _, err := t.db.ExecContext(ctx, t.q(`UPDATE {table} SET last_used_ms = $1 WHERE id = $2`), now.UnixMilli(), id); err != nil {
			return nil, err
		}
	}
	return &p, nil
}
