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
	"embed"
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
	Issuer string `config:"issuer"`
	// Skew is how many 30-second steps before and after now are accepted.
	Skew int `config:"skew"`
	// RecoveryCodes is how many one-time recovery codes Confirm creates.
	RecoveryCodes int `config:"recovery_codes"`
	// LockoutAfter is how many failed codes in a row lock the user out.
	LockoutAfter int `config:"lockout_after"`
	// Lockout is the first lockout; each further failure doubles it.
	Lockout time.Duration `config:"lockout"`
	// MaxLockout caps the lockout.
	MaxLockout time.Duration `config:"max_lockout"`
	// EnrolmentTimeout is how long a secret from Begin can be confirmed.
	EnrolmentTimeout time.Duration `config:"enrolment_timeout"`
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
	if c.LockoutAfter < 1 || c.Lockout <= 0 || c.MaxLockout < c.Lockout {
		return errors.New("lockout_after must be at least 1, lockout positive and max_lockout at least lockout")
	}
	if c.EnrolmentTimeout <= 0 {
		return errors.New("enrolment_timeout must be positive")
	}
	return nil
}

// Option configures New.
type Option func(*TOTP)

// WithClock replaces time.Now, for tests.
func WithClock(now func() time.Time) Option { return func(t *TOTP) { t.now = now } }

// TOTP manages second factors.
type TOTP struct {
	db      *db.DB
	keys    *keyring.Keyring
	cfg     Config
	log     *slog.Logger
	now     func() time.Time
	limiter *ratelimit.Limiter
}

var (
	placeholder = regexp.MustCompile(`\$\d+`)
	//nolint:gochecknoglobals // immutable encoding, like base32.StdEncoding itself
	b32 = base32.StdEncoding.WithPadding(base32.NoPadding)
)

// Migrations are the module's SQL (tables tegel_totp, tegel_totp_recovery).
// The service applies them through its migrations/ folder; see
// modules/migrate.
//
//go:embed migrations/*.sql
var Migrations embed.FS

// New stores secrets in database (tables from Migrations, checked at
// start), sealed with keys. Failed codes are
// throttled per user (section ratelimit_totp, default 5 per minute).
func New(app *core.App, database *db.DB, keys *keyring.Keyring, opts ...Option) *TOTP {
	t := &TOTP{db: database, keys: keys, cfg: Config{
		Issuer: app.Name(), Skew: 1, RecoveryCodes: 10,
		LockoutAfter: 10, Lockout: time.Minute, MaxLockout: 24 * time.Hour,
		EnrolmentTimeout: 10 * time.Minute,
	}, log: app.Logger("auth.totp"), now: time.Now}
	for _, o := range opts {
		o(t)
	}
	t.limiter = ratelimit.New(app, "totp", ratelimit.Rate{Limit: 5, Period: time.Minute}, ratelimit.WithClock(t.now))
	if err := app.Bind("auth_totp", &t.cfg); err != nil {
		return t
	}
	app.Hook(core.Hook{Name: "auth.totp", Start: t.start})
	return t
}

func (t *TOTP) q(query string) string {
	if t.db.Dialect() == db.Postgres {
		return query
	}
	return placeholder.ReplaceAllString(query, "?")
}

func (t *TOTP) start(ctx context.Context) error {
	return t.db.CheckTables(ctx, "auth/totp", map[string][]string{
		"tegel_totp":          {"user_id", "secret", "pending_secret", "pending_ms", "last_step", "confirmed_ms", "failures", "locked_until_ms"},
		"tegel_totp_recovery": {"user_id", "code_hash"},
	})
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

// Begin creates a new secret for userID, labelled account in the app. It
// can be confirmed for enrolment_timeout. An existing confirmed secret
// keeps working until Confirm replaces it.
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
	if _, err := t.db.ExecContext(ctx, t.q(`INSERT INTO tegel_totp (user_id, pending_secret, pending_ms) VALUES ($1, $2, $3)
ON CONFLICT (user_id) DO UPDATE SET pending_secret = excluded.pending_secret, pending_ms = excluded.pending_ms`), userID, sealed, t.now().UnixMilli()); err != nil {
		return Enrollment{}, err
	}
	u := url.URL{Scheme: "otpauth", Host: "totp", Path: "/" + t.cfg.Issuer + ":" + account}
	u.RawQuery = url.Values{"secret": {secret}, "issuer": {t.cfg.Issuer}, "algorithm": {"SHA1"}, "digits": {"6"}, "period": {"30"}}.Encode()
	return Enrollment{Secret: secret, URI: u.String()}, nil
}

// Confirm checks a code from the pending secret, activates it, and returns
// fresh recovery codes (shown to the user once; only hashes are stored).
// Failed codes are throttled like Verify's, and a secret older than
// enrolment_timeout gives ErrNotEnrolled: call Begin again.
func (t *TOTP) Confirm(ctx context.Context, userID, code string) ([]string, error) {
	key := "user:" + userID
	if ok, _ := t.limiter.Allow(ctx, key); !ok {
		t.log.WarnContext(ctx, "totp confirm throttled", "user", userID)
		return nil, ErrThrottled
	}
	var pending sql.NullString
	var last, pendingMS int64
	err := t.db.QueryRowContext(ctx, t.q(`SELECT pending_secret, pending_ms, last_step FROM tegel_totp WHERE user_id = $1`), userID).Scan(&pending, &pendingMS, &last)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !pending.Valid) {
		return nil, ErrNotEnrolled
	}
	if err != nil {
		return nil, err
	}
	if !t.now().Before(time.UnixMilli(pendingMS).Add(t.cfg.EnrolmentTimeout)) {
		return nil, ErrNotEnrolled
	}
	matched, err := t.match(pending.String, userID, normalize(code), 0)
	if err != nil {
		return nil, err
	}
	t.limiter.Reset(ctx, key)
	codes := t.newRecoveryCodes()
	err = t.db.Tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, t.q(`UPDATE tegel_totp SET secret = pending_secret, pending_secret = NULL, pending_ms = 0, last_step = $1, confirmed_ms = $2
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
	err := t.db.QueryRowContext(ctx, t.q(`SELECT secret FROM tegel_totp WHERE user_id = $1`), userID).Scan(&secret)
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
// is accepted once, and never one older than the last accepted. While the
// user is locked out after repeated failures, it returns ErrThrottled even
// for a correct code.
func (t *TOTP) Verify(ctx context.Context, userID, code string) (Result, error) {
	key := "user:" + userID
	if ok, _ := t.limiter.Allow(ctx, key); !ok {
		t.log.WarnContext(ctx, "totp throttled", "user", userID)
		return Result{}, ErrThrottled
	}
	var secret sql.NullString
	var last, lockedUntil int64
	err := t.db.QueryRowContext(ctx, t.q(`SELECT secret, last_step, locked_until_ms FROM tegel_totp WHERE user_id = $1`), userID).Scan(&secret, &last, &lockedUntil)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !secret.Valid) {
		return Result{}, ErrNotEnrolled
	}
	if err != nil {
		return Result{}, err
	}
	if t.now().UnixMilli() < lockedUntil {
		t.log.WarnContext(ctx, "totp locked out", "user", userID, "until", time.UnixMilli(lockedUntil).UTC())
		return Result{}, ErrThrottled
	}
	code = normalize(code)
	var res Result
	if isDigits(code) {
		err = t.useStep(ctx, secret.String, userID, code, last)
	} else {
		res, err = t.useRecovery(ctx, userID, code)
	}
	if errors.Is(err, ErrInvalidCode) {
		return Result{}, errors.Join(err, t.failed(ctx, userID))
	}
	if err != nil {
		return Result{}, err
	}
	t.limiter.Reset(ctx, key)
	if _, err := t.db.ExecContext(ctx, t.q(`UPDATE tegel_totp SET failures = 0, locked_until_ms = 0 WHERE user_id = $1`), userID); err != nil {
		return Result{}, err
	}
	return res, nil
}

// failed counts a failed code and, from LockoutAfter failures in a row on,
// locks the user out: Lockout, doubled for each further failure, up to
// MaxLockout.
func (t *TOTP) failed(ctx context.Context, userID string) error {
	var n int
	if err := t.db.QueryRowContext(ctx, t.q(`UPDATE tegel_totp SET failures = failures + 1 WHERE user_id = $1 RETURNING failures`), userID).Scan(&n); err != nil {
		return err
	}
	if n < t.cfg.LockoutAfter {
		return nil
	}
	d := t.cfg.Lockout
	for i := t.cfg.LockoutAfter; i < n && d < t.cfg.MaxLockout; i++ {
		d *= 2
	}
	d = min(d, t.cfg.MaxLockout)
	t.log.WarnContext(ctx, "totp locked out after failed codes", "user", userID, "failures", n, "for", d)
	_, err := t.db.ExecContext(ctx, t.q(`UPDATE tegel_totp SET locked_until_ms = $1 WHERE user_id = $2`), t.now().Add(d).UnixMilli(), userID)
	return err
}

// Failures returns how many codes in a row userID got wrong since the last
// correct one, so the app can alert the user or ask them to log in again.
func (t *TOTP) Failures(ctx context.Context, userID string) (int, error) {
	var n int
	err := t.db.QueryRowContext(ctx, t.q(`SELECT failures FROM tegel_totp WHERE user_id = $1`), userID).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return n, err
}

func (t *TOTP) useStep(ctx context.Context, sealed, userID, code string, last int64) error {
	matched, err := t.match(sealed, userID, code, last)
	if err != nil {
		return err
	}
	res, err := t.db.ExecContext(ctx, t.q(`UPDATE tegel_totp SET last_step = $1 WHERE user_id = $2 AND last_step < $3`), matched, userID, matched)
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
	res, err := t.db.ExecContext(ctx, t.q(`DELETE FROM tegel_totp_recovery WHERE user_id = $1 AND code_hash = $2`), userID, recoveryHash(userID, code))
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
	err := t.db.QueryRowContext(ctx, t.q(`SELECT COUNT(*) FROM tegel_totp_recovery WHERE user_id = $1`), userID).Scan(&n)
	return n, err
}

// Disable removes userID's secret and recovery codes (lost device, admin
// reset).
func (t *TOTP) Disable(ctx context.Context, userID string) error {
	return t.db.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, t.q(`DELETE FROM tegel_totp_recovery WHERE user_id = $1`), userID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, t.q(`DELETE FROM tegel_totp WHERE user_id = $1`), userID)
		return err
	})
}

func (t *TOTP) newRecoveryCodes() []string {
	codes := make([]string, t.cfg.RecoveryCodes)
	for i := range codes {
		s := strings.ToLower(rand.Text()[:16])
		codes[i] = s[:4] + "-" + s[4:8] + "-" + s[8:12] + "-" + s[12:]
	}
	return codes
}

func (t *TOTP) storeRecovery(ctx context.Context, tx *sql.Tx, userID string, codes []string) error {
	if _, err := tx.ExecContext(ctx, t.q(`DELETE FROM tegel_totp_recovery WHERE user_id = $1`), userID); err != nil {
		return err
	}
	for _, c := range codes {
		if _, err := tx.ExecContext(ctx, t.q(`INSERT INTO tegel_totp_recovery (user_id, code_hash) VALUES ($1, $2)`), userID, recoveryHash(userID, normalize(c))); err != nil {
			return err
		}
	}
	return nil
}

// Recovery codes have 80 bits of entropy, so a plain salted hash is enough:
// throttling covers online guessing, and even with the table leaked, a
// search through 2^80 codes is out of reach. (Codes from before had 50
// bits; they keep working until regenerated.)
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
