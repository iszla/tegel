package keyring_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/keyring"
	"github.com/iszla/tegel/tegeltest"
)

var ctx = context.Background()

func newKey(t *testing.T) string {
	t.Helper()
	k, err := keyring.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func started(t *testing.T, env ...string) *keyring.Keyring {
	t.Helper()
	app := tegeltest.New(t, tegeltest.WithEnv(env...))
	k := keyring.New(app)
	if err := app.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Stop(ctx) })
	return k
}

func TestSealOpen(t *testing.T) {
	k := started(t, "TEGEL_KEYRING_KEYS=k1="+newKey(t))
	aad := []byte("totp:usr_1")
	a, err := k.Seal([]byte("secret"), aad)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := k.Seal([]byte("secret"), aad)
	if a == b || strings.Contains(a, "secret") || !strings.HasPrefix(a, "k1.") {
		t.Fatalf("sealed %q %q", a, b)
	}
	got, err := k.Open(a, aad)
	if err != nil || string(got) != "secret" {
		t.Fatalf("open %q %v", got, err)
	}
	if _, err := k.Open(a, []byte("totp:usr_2")); !errors.Is(err, keyring.ErrDecrypt) {
		t.Fatalf("wrong aad: %v", err)
	}
	tampered := a[:len(a)-2] + "AA"
	if tampered == a {
		tampered = a[:len(a)-2] + "BB"
	}
	if _, err := k.Open(tampered, aad); !errors.Is(err, keyring.ErrDecrypt) {
		t.Fatalf("tampered: %v", err)
	}
	for _, bad := range []string{"", "k1", "k1.!!!", "nokey.AAAA"} {
		if _, err := k.Open(bad, aad); err == nil {
			t.Fatalf("%q opened", bad)
		}
	}
	if _, err := k.Open("k9."+strings.SplitN(a, ".", 2)[1], aad); !errors.Is(err, keyring.ErrUnknownKey) {
		t.Fatalf("unknown key: %v", err)
	}
}

func TestRotation(t *testing.T) {
	k1, k2 := newKey(t), newKey(t)
	old := started(t, "TEGEL_KEYRING_KEYS=k1="+k1)
	sealed, _ := old.Seal([]byte("v"), nil)

	k := started(t, "TEGEL_KEYRING_KEYS=k1="+k1+",k2="+k2, "TEGEL_KEYRING_PRIMARY=k2")
	if got, err := k.Open(sealed, nil); err != nil || string(got) != "v" {
		t.Fatalf("old key: %q %v", got, err)
	}
	if !k.NeedsReseal(sealed) {
		t.Fatal("old seal should need reseal")
	}
	fresh, changed, err := k.Reseal(sealed, nil)
	if err != nil || !changed || !strings.HasPrefix(fresh, "k2.") || k.NeedsReseal(fresh) {
		t.Fatalf("reseal %q %v %v", fresh, changed, err)
	}
	if same, changed, _ := k.Reseal(fresh, nil); changed || same != fresh {
		t.Fatal("primary seal resealed")
	}
}

func TestKeysFromFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keys")
	if err := os.WriteFile(path, []byte("k1="+newKey(t)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	k := started(t, "TEGEL_KEYRING_KEYS_FILE="+path)
	if s, err := k.Seal([]byte("x"), nil); err != nil || !strings.HasPrefix(s, "k1.") {
		t.Fatalf("%q %v", s, err)
	}
}

func TestDerive(t *testing.T) {
	key := newKey(t)
	a := started(t, "TEGEL_KEYRING_KEYS=k1="+key)
	b := started(t, "TEGEL_KEYRING_KEYS=k1="+key)
	x, y := a.Derive("oidc-tokens", 32), b.Derive("oidc-tokens", 32)
	if len(x) != 32 || !bytes.Equal(x, y) || bytes.Equal(x, a.Derive("other", 32)) {
		t.Fatal("derive not deterministic per purpose")
	}
	c := started(t, "TEGEL_KEYRING_KEYS=k1="+newKey(t))
	if bytes.Equal(x, c.Derive("oidc-tokens", 32)) {
		t.Fatal("derive ignores the key")
	}
}

func TestInvalidConfig(t *testing.T) {
	for name, env := range map[string][]string{
		"no keys":         nil,
		"bad base64":      {"TEGEL_KEYRING_KEYS=k1=!!!"},
		"short key":       {"TEGEL_KEYRING_KEYS=k1=AAAA"},
		"no primary":      {"TEGEL_KEYRING_KEYS=k1=" + newKey(t) + ",k2=" + newKey(t)},
		"unknown primary": {"TEGEL_KEYRING_KEYS=k1=" + newKey(t), "TEGEL_KEYRING_PRIMARY=k2"},
		"bad id":          {"TEGEL_KEYRING_KEYS=k.1=" + newKey(t)},
	} {
		app := tegeltest.New(t, tegeltest.WithEnv(env...))
		keyring.New(app)
		err := app.Start(ctx)
		if err == nil || !strings.Contains(err.Error(), "keyring") {
			t.Errorf("%s: %v", name, err)
		}
		_ = app.Stop(ctx)
	}
}

func TestGenerateCommandWorksWithoutKeys(t *testing.T) {
	var out bytes.Buffer
	app := tegeltest.New(t, tegeltest.WithCoreOptions(core.WithArgs([]string{"keyring", "generate"}), core.WithStdout(&out)))
	keyring.New(app)
	if err := app.RunContext(ctx); err != nil {
		t.Fatal(err)
	}
	line := strings.TrimSpace(out.String())
	if !strings.HasPrefix(line, "k") || !strings.Contains(line, "=") {
		t.Fatalf("output %q", line)
	}
	// The printed line is usable as the keys value.
	k := started(t, "TEGEL_KEYRING_KEYS="+line)
	if _, err := k.Seal([]byte("x"), nil); err != nil {
		t.Fatal(err)
	}
}

func TestGenerateCommandIDsDifferOnTheSameDay(t *testing.T) {
	generate := func() string {
		var out bytes.Buffer
		app := tegeltest.New(t, tegeltest.WithCoreOptions(core.WithArgs([]string{"keyring", "generate"}), core.WithStdout(&out)))
		keyring.New(app)
		if err := app.RunContext(ctx); err != nil {
			t.Fatal(err)
		}
		id, _, _ := strings.Cut(strings.TrimSpace(out.String()), "=")
		return id
	}
	// A same-day rotation appends a second generated key next to the first;
	// a shared ID would let the later pair silently replace the earlier.
	if a, b := generate(), generate(); a == b {
		t.Fatalf("two generated keys share the ID %q", a)
	}
}

func TestConfigPrintHidesKeys(t *testing.T) {
	key := newKey(t)
	var out bytes.Buffer
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_KEYRING_KEYS=k1="+key),
		tegeltest.WithCoreOptions(core.WithArgs([]string{"config", "print"}), core.WithStdout(&out)))
	keyring.New(app)
	if err := app.RunContext(ctx); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), key) || !strings.Contains(out.String(), "k1=******") {
		t.Fatalf("config print:\n%s", out.String())
	}
}
