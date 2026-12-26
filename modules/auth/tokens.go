package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"embed"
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
	prefix string
	now    func() time.Time
}

// TokenOption configures Tokens.
type TokenOption func(*Tokens)

// WithTokenPrefix sets the token prefix (default "tok_"). A distinct prefix
// makes leaked tokens easy to find with secret scanners.
func WithTokenPrefix(p string) TokenOption { return func(t *Tokens) { t.prefix = p } }

// WithTokenClock replaces time.Now, for tests.
func WithTokenClock(now func() time.Time) TokenOption { return func(t *Tokens) { t.now = now } }

var placeholder = regexp.MustCompile(`\$\d+`)

// Migrations are the SQL of Tokens (table tegel_api_tokens). The service
// applies them through its migrations/ folder; see modules/migrate.
//
//go:embed migrations/*.sql
var Migrations embed.FS

// NewTokens stores tokens in database, in table tegel_api_tokens (from
// Migrations, checked at start).
func NewTokens(app *core.App, database *db.DB, opts ...TokenOption) *Tokens {
	t := &Tokens{db: database, prefix: "tok_", now: time.Now}
	for _, o := range opts {
		o(t)
	}
	app.Hook(core.Hook{Name: "auth.tokens", Start: t.init})
	return t
}

func (t *Tokens) q(query string) string {
	if t.db.Dialect() == db.Postgres {
		return query
	}
	return placeholder.ReplaceAllString(query, "?")
}

func (t *Tokens) init(ctx context.Context) error {
	return t.db.CheckTables(ctx, "auth tokens", map[string][]string{
		"tegel_api_tokens": {"id", "hash", "subject", "label", "principal", "created_ms", "expires_ms", "last_used_ms", "tenant_id"},
	})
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
	ID      string   `json:"id"`
	Subject string   `json:"subject"`
	Label   string   `json:"label"`
	Tenant  string   `json:"tenant,omitempty"`
	Roles   []string `json:"roles,omitempty"`
	// Attrs are the principal's.
	Attrs    map[string]string `json:"attrs,omitempty"`
	Created  time.Time         `json:"created"`
	Expires  time.Time         `json:"expires,omitzero"`
	LastUsed time.Time         `json:"last_used,omitzero"`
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
		ID: hex.EncodeToString(random(12)), Subject: p.Subject, Label: spec.Label, Tenant: spec.Tenant, Roles: p.Roles, Attrs: p.Attrs,
		Created: t.now().UTC(), Expires: spec.Expires,
	}
	_, err = t.db.ExecContext(ctx, t.q(`INSERT INTO tegel_api_tokens (id, hash, subject, label, principal, created_ms, expires_ms, last_used_ms, tenant_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, 0, $8)`), info.ID, tokenHash(tok), info.Subject, info.Label, string(data), millis(info.Created), millis(info.Expires), info.Tenant)
	if err != nil {
		return "", TokenInfo{}, fmt.Errorf("auth: issuing token: %w", err)
	}
	return tok, info, nil
}

// List returns subject's tokens, oldest first. With a tenant in ctx it
// returns only the tokens bound to that tenant.
func (t *Tokens) List(ctx context.Context, subject string) ([]TokenInfo, error) {
	query, args := `SELECT id, label, principal, created_ms, expires_ms, last_used_ms, tenant_id FROM tegel_api_tokens WHERE subject = $1`, []any{subject}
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
		info.Subject, info.Roles, info.Attrs = subject, p.Roles, p.Attrs
		info.Created, info.Expires, info.LastUsed = fromMillis(created), fromMillis(expires), fromMillis(used)
		out = append(out, info)
	}
	return out, rows.Err()
}

// Revoke deletes the token with id. Revoking an unknown id is not an error.
func (t *Tokens) Revoke(ctx context.Context, id string) error {
	_, err := t.db.ExecContext(ctx, t.q(`DELETE FROM tegel_api_tokens WHERE id = $1`), id)
	return err
}

// RevokeAll deletes all of subject's tokens and returns how many there were.
func (t *Tokens) RevokeAll(ctx context.Context, subject string) (int, error) {
	res, err := t.db.ExecContext(ctx, t.q(`DELETE FROM tegel_api_tokens WHERE subject = $1`), subject)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// RevokeSubject is RevokeAll as a callback, e.g. for auth/oidc's OnDelete.
func (t *Tokens) RevokeSubject(ctx context.Context, subject string) error {
	_, err := t.RevokeAll(ctx, subject)
	return err
}

// Scheme implements Authenticator.
func (t *Tokens) Scheme() Scheme {
	return Scheme{Name: "token", Type: "http", HTTPScheme: "bearer", Challenge: "Bearer", Description: "API token (" + t.prefix + "…)"}
}

// Authenticate implements Authenticator. Bearer tokens without the prefix
// are left to other authenticators.
func (t *Tokens) Authenticate(r *http.Request) (*Principal, error) {
	p, id, used, err := t.find(r)
	if err != nil || p == nil {
		return nil, err
	}
	if now := t.now().UnixMilli(); now-used >= time.Minute.Milliseconds() {
		if _, err := t.db.ExecContext(r.Context(), t.q(`UPDATE tegel_api_tokens SET last_used_ms = $1 WHERE id = $2`), now, id); err != nil {
			return nil, err
		}
	}
	return p, nil
}

// find returns the principal of the request's token, with the token's ID
// and when it was last used. Without a token of ours there is none.
func (t *Tokens) find(r *http.Request) (p *Principal, id string, used int64, err error) {
	tok, ok := bearerToken(r)
	if !ok || !strings.HasPrefix(tok, t.prefix) {
		return nil, "", 0, nil
	}
	ctx := r.Context()
	var principal, bound string
	var expires int64
	err = t.db.QueryRowContext(ctx, t.q(`SELECT id, principal, expires_ms, last_used_ms, tenant_id FROM tegel_api_tokens WHERE hash = $1`), tokenHash(tok)).
		Scan(&id, &principal, &expires, &used, &bound)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", 0, ErrInvalidCredentials
	}
	if err != nil {
		return nil, "", 0, err
	}
	if bound != "" {
		if got, ok := tenant.Lookup(ctx); !ok || got != bound {
			return nil, "", 0, ErrInvalidCredentials
		}
	}
	if expires != 0 && t.now().UnixMilli() >= expires {
		return nil, "", 0, ErrInvalidCredentials
	}
	p = &Principal{}
	if err := json.Unmarshal([]byte(principal), p); err != nil {
		return nil, "", 0, err
	}
	return p, id, used, nil
}
