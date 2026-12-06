package totp_test

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/iszla/tegel/modules/auth/totp"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/keyring"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/tegeltest"
)

var ctx = context.Background()

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func setup(t *testing.T, env ...string) (*totp.TOTP, *db.DB, *clock) {
	t.Helper()
	key, _ := keyring.GenerateKey()
	app := tegeltest.New(t, tegeltest.WithEnv(append([]string{"TEGEL_KEYRING_KEYS=k1=" + key, "TEGEL_AUTH_TOTP_ISSUER=Example Co"}, env...)...))
	database := sqlite.New(app, sqlite.WithPath(t.TempDir()+"/app.db"))
	migrate.New(app, database, migrate.MustMerge(totp.Migrations))
	c := &clock{t: time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)}
	tp := totp.New(app, database, keyring.New(app), totp.WithClock(c.now))
	tegeltest.Start(t, app)
	return tp, database, c
}

func codeAt(t *testing.T, secret string, at time.Time) string {
	t.Helper()
	c, err := totp.Generate(secret, at)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func enroll(t *testing.T, tp *totp.TOTP, c *clock) (string, []string) {
	t.Helper()
	const user = "usr_1"
	e, err := tp.Begin(ctx, user, user+"@example.com")
	if err != nil {
		t.Fatal(err)
	}
	codes, err := tp.Confirm(ctx, user, codeAt(t, e.Secret, c.now()))
	if err != nil {
		t.Fatal(err)
	}
	c.add(30 * time.Second) // the confirm code's step is used up
	return e.Secret, codes
}

func TestEnrollment(t *testing.T) {
	tp, database, c := setup(t)
	e, err := tp.Begin(ctx, "usr_1", "anna@example.com")
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(e.URI)
	if err != nil || u.Scheme != "otpauth" || u.Host != "totp" || u.Query().Get("secret") != e.Secret || u.Query().Get("issuer") != "Example Co" || !strings.Contains(u.Path, "anna@example.com") {
		t.Fatalf("uri %q", e.URI)
	}
	if png, err := e.QR(); err != nil || !strings.HasPrefix(string(png), "\x89PNG") {
		t.Fatalf("qr: %v", err)
	}
	if on, _ := tp.Enabled(ctx, "usr_1"); on {
		t.Fatal("enabled before confirm")
	}
	if _, err := tp.Verify(ctx, "usr_1", codeAt(t, e.Secret, c.now())); !errors.Is(err, totp.ErrNotEnrolled) {
		t.Fatalf("verify before confirm: %v", err)
	}
	if _, err := tp.Confirm(ctx, "usr_1", "000000"); !errors.Is(err, totp.ErrInvalidCode) {
		t.Fatalf("bad confirm: %v", err)
	}
	codes, err := tp.Confirm(ctx, "usr_1", codeAt(t, e.Secret, c.now()))
	if err != nil || len(codes) != 10 {
		t.Fatalf("confirm: %v %v", codes, err)
	}
	if on, _ := tp.Enabled(ctx, "usr_1"); !on {
		t.Fatal("not enabled")
	}
	var stored string
	if err := database.QueryRowContext(ctx, `SELECT secret FROM tegel_totp WHERE user_id = 'usr_1'`).Scan(&stored); err != nil || strings.Contains(stored, e.Secret) || !strings.HasPrefix(stored, "k1.") {
		t.Fatalf("secret stored as %q (%v)", stored, err)
	}
	// The code used to confirm can't log in.
	if _, err := tp.Verify(ctx, "usr_1", codeAt(t, e.Secret, c.now())); !errors.Is(err, totp.ErrInvalidCode) {
		t.Fatalf("confirm code replayed: %v", err)
	}
}

func TestVerifyWindowAndReplay(t *testing.T) {
	tp, _, c := setup(t)
	secret, _ := enroll(t, tp, c)
	c.add(30 * time.Second)

	if _, err := tp.Verify(ctx, "usr_1", codeAt(t, secret, c.now().Add(-30*time.Second))); err != nil {
		t.Fatalf("previous step: %v", err)
	}
	cur := codeAt(t, secret, c.now())
	if _, err := tp.Verify(ctx, "usr_1", cur); err != nil {
		t.Fatalf("current: %v", err)
	}
	if _, err := tp.Verify(ctx, "usr_1", cur); !errors.Is(err, totp.ErrInvalidCode) {
		t.Fatalf("replay: %v", err)
	}
	if _, err := tp.Verify(ctx, "usr_1", codeAt(t, secret, c.now().Add(-30*time.Second))); !errors.Is(err, totp.ErrInvalidCode) {
		t.Fatalf("older than last used: %v", err)
	}
	if _, err := tp.Verify(ctx, "usr_1", codeAt(t, secret, c.now().Add(90*time.Second))); !errors.Is(err, totp.ErrInvalidCode) {
		t.Fatalf("outside window: %v", err)
	}
	c.add(30 * time.Second)
	if _, err := tp.Verify(ctx, "usr_1", " "+codeAt(t, secret, c.now())[:3]+" "+codeAt(t, secret, c.now())[3:]); err != nil {
		t.Fatalf("spaces: %v", err)
	}
}

func TestRecoveryCodes(t *testing.T) {
	tp, _, c := setup(t)
	_, codes := enroll(t, tp, c)
	res, err := tp.Verify(ctx, "usr_1", strings.ToUpper(strings.ReplaceAll(codes[0], "-", "")))
	if err != nil || !res.Recovery || res.RecoveryLeft != 9 {
		t.Fatalf("recovery: %+v %v", res, err)
	}
	if _, err := tp.Verify(ctx, "usr_1", codes[0]); !errors.Is(err, totp.ErrInvalidCode) {
		t.Fatalf("reused: %v", err)
	}
	fresh, err := tp.RegenerateRecoveryCodes(ctx, "usr_1")
	if err != nil || len(fresh) != 10 {
		t.Fatal(err)
	}
	if _, err := tp.Verify(ctx, "usr_1", codes[1]); !errors.Is(err, totp.ErrInvalidCode) {
		t.Fatalf("old set still valid: %v", err)
	}
	if res, err := tp.Verify(ctx, "usr_1", fresh[0]); err != nil || res.RecoveryLeft != 9 {
		t.Fatalf("new set: %+v %v", res, err)
	}
	if _, err := tp.Verify(ctx, "usr_2", codes[2]); !errors.Is(err, totp.ErrNotEnrolled) {
		t.Fatalf("other user: %v", err)
	}
}

// Recovery codes are stored as a fast hash, so they need enough entropy
// (80 bits: 16 base32 characters) that a leaked table can't be searched.
func TestRecoveryCodesHave80Bits(t *testing.T) {
	tp, _, c := setup(t)
	_, codes := enroll(t, tp, c)
	for _, code := range codes {
		if n := len(strings.ReplaceAll(code, "-", "")); n < 16 {
			t.Fatalf("recovery code %q has %d characters (%d bits)", code, n, n*5)
		}
	}
}

func TestThrottle(t *testing.T) {
	tp, _, c := setup(t)
	secret, _ := enroll(t, tp, c)
	for range 5 {
		if _, err := tp.Verify(ctx, "usr_1", "000000"); !errors.Is(err, totp.ErrInvalidCode) {
			t.Fatalf("wrong code: %v", err)
		}
	}
	if _, err := tp.Verify(ctx, "usr_1", codeAt(t, secret, c.now())); !errors.Is(err, totp.ErrThrottled) {
		t.Fatalf("not throttled: %v", err)
	}
	c.add(time.Minute)
	if _, err := tp.Verify(ctx, "usr_1", codeAt(t, secret, c.now())); err != nil {
		t.Fatalf("after a minute: %v", err)
	}
}

// The per-minute throttle alone lets 7200 guesses a day through. After
// lockout_after failures in a row, each further failure locks the user
// out for twice as long as the last, up to max_lockout. The count is
// stored, so restarts and replicas don't reset it.
func TestConsecutiveFailuresLockOutLonger(t *testing.T) {
	tp, _, c := setup(t, "TEGEL_RATELIMIT_TOTP_LIMIT=1000",
		"TEGEL_AUTH_TOTP_LOCKOUT_AFTER=3", "TEGEL_AUTH_TOTP_LOCKOUT=1m", "TEGEL_AUTH_TOTP_MAX_LOCKOUT=3m")
	secret, _ := enroll(t, tp, c)
	verify := func() error {
		_, err := tp.Verify(ctx, "usr_1", codeAt(t, secret, c.now()))
		return err
	}
	fail := func() {
		t.Helper()
		if _, err := tp.Verify(ctx, "usr_1", "000000"); !errors.Is(err, totp.ErrInvalidCode) {
			t.Fatalf("wrong code: %v", err)
		}
	}
	fail()
	fail()
	fail() // third in a row: locked for 1m
	if n, err := tp.Failures(ctx, "usr_1"); err != nil || n != 3 {
		t.Fatalf("failures %d %v", n, err)
	}
	if err := verify(); !errors.Is(err, totp.ErrThrottled) {
		t.Fatalf("locked: %v", err)
	}
	c.add(time.Minute)
	fail() // fourth: 2m
	c.add(time.Minute + 30*time.Second)
	if err := verify(); !errors.Is(err, totp.ErrThrottled) {
		t.Fatalf("second lockout is longer: %v", err)
	}
	c.add(30 * time.Second)
	fail() // fifth: 4m, capped at 3m
	c.add(3 * time.Minute)
	if err := verify(); err != nil {
		t.Fatalf("after max_lockout: %v", err)
	}
	if n, _ := tp.Failures(ctx, "usr_1"); n != 0 {
		t.Fatalf("a correct code resets failures, got %d", n)
	}
}

// Confirm swaps the secret and hands out recovery codes, so guessing its
// code must be as slow as guessing a login code.
func TestConfirmIsThrottled(t *testing.T) {
	tp, _, c := setup(t)
	e, err := tp.Begin(ctx, "usr_1", "anna")
	if err != nil {
		t.Fatal(err)
	}
	for range 5 {
		if _, err := tp.Confirm(ctx, "usr_1", "000000"); !errors.Is(err, totp.ErrInvalidCode) {
			t.Fatalf("wrong code: %v", err)
		}
	}
	if _, err := tp.Confirm(ctx, "usr_1", codeAt(t, e.Secret, c.now())); !errors.Is(err, totp.ErrThrottled) {
		t.Fatalf("not throttled: %v", err)
	}
	c.add(time.Minute)
	if _, err := tp.Confirm(ctx, "usr_1", codeAt(t, e.Secret, c.now())); err != nil {
		t.Fatalf("after a minute: %v", err)
	}
}

// An abandoned enrolment mustn't leave a secret that can be confirmed
// (guessed) forever.
func TestPendingSecretExpires(t *testing.T) {
	tp, _, c := setup(t, "TEGEL_AUTH_TOTP_ENROLMENT_TIMEOUT=5m")
	e, err := tp.Begin(ctx, "usr_1", "anna")
	if err != nil {
		t.Fatal(err)
	}
	c.add(5*time.Minute + time.Second)
	if _, err := tp.Confirm(ctx, "usr_1", codeAt(t, e.Secret, c.now())); !errors.Is(err, totp.ErrNotEnrolled) {
		t.Fatalf("confirm after the enrolment timeout: %v", err)
	}
	e, err = tp.Begin(ctx, "usr_1", "anna")
	if err != nil {
		t.Fatal(err)
	}
	c.add(4 * time.Minute)
	if _, err := tp.Confirm(ctx, "usr_1", codeAt(t, e.Secret, c.now())); err != nil {
		t.Fatalf("confirm within the enrolment timeout: %v", err)
	}
}

func TestReenrolKeepsOldUntilConfirmedAndDisable(t *testing.T) {
	tp, _, c := setup(t)
	old, _ := enroll(t, tp, c)
	e, err := tp.Begin(ctx, "usr_1", "anna")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tp.Verify(ctx, "usr_1", codeAt(t, old, c.now())); err != nil {
		t.Fatalf("old secret during re-enrol: %v", err)
	}
	c.add(30 * time.Second)
	if _, err := tp.Confirm(ctx, "usr_1", codeAt(t, e.Secret, c.now())); err != nil {
		t.Fatal(err)
	}
	c.add(30 * time.Second)
	if _, err := tp.Verify(ctx, "usr_1", codeAt(t, old, c.now())); !errors.Is(err, totp.ErrInvalidCode) {
		t.Fatalf("old secret after re-enrol: %v", err)
	}
	if err := tp.Disable(ctx, "usr_1"); err != nil {
		t.Fatal(err)
	}
	if on, _ := tp.Enabled(ctx, "usr_1"); on {
		t.Fatal("still enabled")
	}
	if n, err := tp.RecoveryCodesLeft(ctx, "usr_1"); err != nil || n != 0 {
		t.Fatalf("recovery left %d %v", n, err)
	}
}
