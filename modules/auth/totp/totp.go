// Package totp adds authenticator-app codes (RFC 6238) as a second factor:
// enrolment with an otpauth URI and QR code, verification with a ±1 step
// window and replay protection, recovery codes, and per-user throttling.
// Secrets are sealed with keyring.
package totp

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // RFC 6238 default; the only algorithm every authenticator app supports
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"strings"
	"time"

	"rsc.io/qr"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/keyring"
	"github.com/iszla/tegel/modules/ratelimit"
)

const (
	period     = 30 * time.Second
	digits     = 6
	secretSize = 20 // 160 bits, RFC 4226's recommendation
)

// Errors.
var (
	ErrNotEnrolled = errors.New("totp: not enrolled")
	ErrInvalidCode = errors.New("totp: invalid code")
	ErrThrottled   = errors.New("totp: too many attempts")
)

// Config is the auth_totp config section.
type Config struct {
	// Issuer is shown in authenticator apps. Default: the app name.
	Issuer string `koanf:"issuer"`
	// Skew is how many 30-second steps before and after now are accepted.
	Skew int `koanf:"skew"`
	// RecoveryCodes is how many one-time recovery codes Confirm creates.
	RecoveryCodes int `koanf:"recovery_codes"`
}

// Validate checks the config.
func (c Config) Validate() error {
	if c.Issuer == "" || strings.Contains(c.Issuer, ":") {
		return errors.New("issuer is required and must not contain ':'")
	}
	if c.Skew < 0 || c.Skew > 2 {
		return errors.New("skew must be 0-2")
	}
	if c.RecoveryCodes < 1 || c.RecoveryCodes > 32 {
		return errors.New("recovery_codes must be 1-32")
	}
	return nil
}

// Option configures New.
type Option func(*TOTP)

// WithClock replaces time.Now, for tests.
func WithClock(now func() time.Time) Option { return func(t *TOTP) { t.now = now } }

// WithTable stores secrets in table (and recovery codes in table_recovery).
func WithTable(name string) Option { return func(t *TOTP) { t.table = name } }

// TOTP manages second factors.
type TOTP struct {
	db      *db.DB
	keys    *keyring.Keyring
	cfg     Config
	log     *slog.Logger
	table   string
	now     func() time.Time
	limiter *ratelimit.Limiter
}

var (
	identifier  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	placeholder = regexp.MustCompile(`\$\d+`)
	//nolint:gochecknoglobals // immutable encoding, like base32.StdEncoding itself
	b32 = base32.StdEncoding.WithPadding(base32.NoPadding)
)

// New stores secrets in database, sealed with keys. Failed codes are
// throttled per user (section ratelimit_totp, default 5 per minute).
func New(app *core.App, database *db.DB, keys *keyring.Keyring, opts ...Option) *TOTP {
	t := &TOTP{db: database, keys: keys, cfg: Config{Issuer: app.Name(), Skew: 1, RecoveryCodes: 10}, log: app.Logger("auth.totp"), table: "tegel_totp", now: time.Now}
	for _, o := range opts {
		o(t)
	}
	t.limiter = ratelimit.New(app, "totp", ratelimit.Rate{Limit: 5, Period: time.Minute}, ratelimit.WithClock(t.now))
	if !identifier.MatchString(t.table) {
		app.AddError(fmt.Errorf("auth/totp: table %q is not a valid identifier", t.table))
		return t
	}
	if err := app.Bind("auth_totp", &t.cfg); err != nil {
		return t
	}
	app.Hook(core.Hook{Name: "auth.totp", Start: t.start})
	return t
}

func (t *TOTP) q(query string) string {
	query = strings.ReplaceAll(query, "{table}", t.table)
	if t.db.Dialect() == db.Postgres {
		return query
	}
	return placeholder.ReplaceAllString(query, "?")
}

func (t *TOTP) start(ctx context.Context) error {
	for _, stmt := range []string{`CREATE TABLE IF NOT EXISTS {table} (
	user_id        TEXT PRIMARY KEY,
	secret         TEXT,
	pending_secret TEXT,
	last_step      BIGINT NOT NULL DEFAULT 0,
	confirmed_ms   BIGINT
)`, `CREATE TABLE IF NOT EXISTS {table}_recovery (
	user_id   TEXT NOT NULL,
	code_hash TEXT NOT NULL,
	PRIMARY KEY (user_id, code_hash)
)`} {
		if _, err := t.db.ExecContext(ctx, t.q(stmt)); err != nil {
			return fmt.Errorf("auth/totp: creating tables: %w", err)
		}
	}
	return nil
}

// Enrollment is a secret waiting for its first code.
type Enrollment struct {
	// Secret is base32, for typing into an app by hand.
	Secret string
	// URI is the otpauth:// URI that QR codes carry.
	URI string
}

// QR returns the URI as a PNG QR code.
func (e Enrollment) QR() ([]byte, error) {
	c, err := qr.Encode(e.URI, qr.M)
	if err != nil {
		return nil, err
	}
	return c.PNG(), nil
}

func aad(userID string) []byte { return []byte("totp:" + userID) }

// Begin creates a new secret for userID, labelled account in the app. An
// existing confirmed secret keeps working until Confirm replaces it.
func (t *TOTP) Begin(ctx context.Context, userID, account string) (Enrollment, error) {
	raw := make([]byte, secretSize)
	if _, err := rand.Read(raw); err != nil {
		return Enrollment{}, err
	}
	secret := b32.EncodeToString(raw)
	sealed, err := t.keys.Seal([]byte(secret), aad(userID))
	if err != nil {
		return Enrollment{}, err
	}
	if _, err := t.db.ExecContext(ctx, t.q(`INSERT INTO {table} (user_id, pending_secret) VALUES ($1, $2)
ON CONFLICT (user_id) DO UPDATE SET pending_secret = excluded.pending_secret`), userID, sealed); err != nil {
		return Enrollment{}, err
	}
	u := url.URL{Scheme: "otpauth", Host: "totp", Path: "/" + t.cfg.Issuer + ":" + account}
	u.RawQuery = url.Values{"secret": {secret}, "issuer": {t.cfg.Issuer}, "algorithm": {"SHA1"}, "digits": {"6"}, "period": {"30"}}.Encode()
	return Enrollment{Secret: secret, URI: u.String()}, nil
}

// Confirm checks a code from the pending secret, activates it, and returns
// fresh recovery codes (shown to the user once; only hashes are stored).
func (t *TOTP) Confirm(ctx context.Context, userID, code string) ([]string, error) {
	var pending sql.NullString
	var last int64
	err := t.db.QueryRowContext(ctx, t.q(`SELECT pending_secret, last_step FROM {table} WHERE user_id = $1`), userID).Scan(&pending, &last)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !pending.Valid) {
		return nil, ErrNotEnrolled
	}
	if err != nil {
		return nil, err
	}
	matched, err := t.match(pending.String, userID, normalize(code), 0)
	if err != nil {
		return nil, err
	}
	codes := t.newRecoveryCodes()
	err = t.db.Tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, t.q(`UPDATE {table} SET secret = pending_secret, pending_secret = NULL, last_step = $1, confirmed_ms = $2
WHERE user_id = $3 AND pending_secret = $4`), matched, t.now().UnixMilli(), userID, pending.String)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return ErrNotEnrolled // replaced by a concurrent Begin
		}
		return t.storeRecovery(ctx, tx, userID, codes)
	})
	if err != nil {
		return nil, err
	}
	return codes, nil
}

// Enabled reports whether userID has a confirmed secret.
func (t *TOTP) Enabled(ctx context.Context, userID string) (bool, error) {
	var secret sql.NullString
	err := t.db.QueryRowContext(ctx, t.q(`SELECT secret FROM {table} WHERE user_id = $1`), userID).Scan(&secret)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return secret.Valid, err
}

// Result describes a successful Verify.
type Result struct {
	// Recovery is true when a recovery code was used up.
	Recovery     bool
	RecoveryLeft int
}

// Verify checks a TOTP code or a recovery code for userID. Each TOTP step
// is accepted once, and never one older than the last accepted.
func (t *TOTP) Verify(ctx context.Context, userID, code string) (Result, error) {
	key := "user:" + userID
	if ok, _ := t.limiter.Allow(ctx, key); !ok {
		t.log.WarnContext(ctx, "totp throttled", "user", userID)
		return Result{}, ErrThrottled
	}
	var secret sql.NullString
	var last int64
	err := t.db.QueryRowContext(ctx, t.q(`SELECT secret, last_step FROM {table} WHERE user_id = $1`), userID).Scan(&secret, &last)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !secret.Valid) {
		return Result{}, ErrNotEnrolled
	}
	if err != nil {
		return Result{}, err
	}
	code = normalize(code)
	var res Result
	if isDigits(code) {
		err = t.useStep(ctx, secret.String, userID, code, last)
	} else {
		res, err = t.useRecovery(ctx, userID, code)
	}
	if err != nil {
		return Result{}, err
	}
	t.limiter.Reset(ctx, key)
	return res, nil
}

func (t *TOTP) useStep(ctx context.Context, sealed, userID, code string, last int64) error {
	matched, err := t.match(sealed, userID, code, last)
	if err != nil {
		return err
	}
	res, err := t.db.ExecContext(ctx, t.q(`UPDATE {table} SET last_step = $1 WHERE user_id = $2 AND last_step < $3`), matched, userID, matched)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrInvalidCode // a concurrent Verify used this step
	}
	return nil
}

// match returns the step within the window, after last, that code is for.
func (t *TOTP) match(sealed, userID, code string, last int64) (int64, error) {
	if len(code) != digits || !isDigits(code) {
		return 0, ErrInvalidCode
	}
	plain, err := t.keys.Open(sealed, aad(userID))
	if err != nil {
		return 0, err
	}
	secret, err := b32.DecodeString(string(plain))
	if err != nil {
		return 0, err
	}
	now := step(t.now(), period)
	for s := now - int64(t.cfg.Skew); s <= now+int64(t.cfg.Skew); s++ {
		if s > last && subtle.ConstantTimeCompare([]byte(code), []byte(generate(secret, s, digits))) == 1 {
			return s, nil
		}
	}
	return 0, ErrInvalidCode
}

func (t *TOTP) useRecovery(ctx context.Context, userID, code string) (Result, error) {
	res, err := t.db.ExecContext(ctx, t.q(`DELETE FROM {table}_recovery WHERE user_id = $1 AND code_hash = $2`), userID, recoveryHash(userID, code))
	if err != nil {
		return Result{}, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return Result{}, ErrInvalidCode
	}
	left, err := t.RecoveryCodesLeft(ctx, userID)
	if err != nil {
		return Result{}, err
	}
	t.log.InfoContext(ctx, "recovery code used", "user", userID, "left", left)
	return Result{Recovery: true, RecoveryLeft: left}, nil
}

// RegenerateRecoveryCodes replaces userID's recovery codes.
func (t *TOTP) RegenerateRecoveryCodes(ctx context.Context, userID string) ([]string, error) {
	if on, err := t.Enabled(ctx, userID); err != nil || !on {
		return nil, errors.Join(ErrNotEnrolled, err)
	}
	codes := t.newRecoveryCodes()
	err := t.db.Tx(ctx, func(tx *sql.Tx) error { return t.storeRecovery(ctx, tx, userID, codes) })
	return codes, err
}

// RecoveryCodesLeft counts userID's unused recovery codes.
func (t *TOTP) RecoveryCodesLeft(ctx context.Context, userID string) (int, error) {
	var n int
	err := t.db.QueryRowContext(ctx, t.q(`SELECT COUNT(*) FROM {table}_recovery WHERE user_id = $1`), userID).Scan(&n)
	return n, err
}

// Disable removes userID's secret and recovery codes (lost device, admin
// reset).
func (t *TOTP) Disable(ctx context.Context, userID string) error {
	return t.db.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, t.q(`DELETE FROM {table}_recovery WHERE user_id = $1`), userID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, t.q(`DELETE FROM {table} WHERE user_id = $1`), userID)
		return err
	})
}

func (t *TOTP) newRecoveryCodes() []string {
	codes := make([]string, t.cfg.RecoveryCodes)
	for i := range codes {
		s := strings.ToLower(rand.Text()[:10])
		codes[i] = s[:5] + "-" + s[5:]
	}
	return codes
}

func (t *TOTP) storeRecovery(ctx context.Context, tx *sql.Tx, userID string, codes []string) error {
	if _, err := tx.ExecContext(ctx, t.q(`DELETE FROM {table}_recovery WHERE user_id = $1`), userID); err != nil {
		return err
	}
	for _, c := range codes {
		if _, err := tx.ExecContext(ctx, t.q(`INSERT INTO {table}_recovery (user_id, code_hash) VALUES ($1, $2)`), userID, recoveryHash(userID, normalize(c))); err != nil {
			return err
		}
	}
	return nil
}

// Recovery codes have 50 bits of entropy and are throttled, so a plain
// salted hash is enough.
func recoveryHash(userID, code string) string {
	sum := sha256.Sum256([]byte(userID + "\x00" + code))
	return hex.EncodeToString(sum[:])
}

func normalize(code string) string {
	return strings.ToLower(strings.NewReplacer(" ", "", "-", "", "\t", "").Replace(code))
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// Generate returns the code for a base32 secret at time at. Tests and
// tools use it; Verify does not need it.
func Generate(secret string, at time.Time) (string, error) {
	raw, err := b32.DecodeString(strings.ToUpper(strings.TrimRight(secret, "=")))
	if err != nil {
		return "", err
	}
	return generate(raw, step(at, period), digits), nil
}

func step(at time.Time, p time.Duration) int64 { return at.Unix() / int64(p/time.Second) }

func generate(secret []byte, s int64, n int) string {
	mac := hmac.New(sha1.New, secret)
	_ = binary.Write(mac, binary.BigEndian, s)
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	v := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	mod := uint32(1)
	for range n {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", n, v%mod)
}
