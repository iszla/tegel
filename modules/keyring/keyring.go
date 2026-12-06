// Package keyring encrypts small secrets at rest (TOTP secrets, signing
// keys) under master keys from config. Sealed values name the key that
// sealed them, so keys can be rotated: add a new key, make it primary, and
// reseal old values at leisure.
package keyring

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/iszla/tegel/core"
)

// KeySize is the master key length in bytes (AES-256).
const KeySize = 32

var (
	// ErrUnknownKey means the value was sealed with a key that isn't configured.
	ErrUnknownKey = errors.New("keyring: unknown key")
	// ErrDecrypt means the value is malformed, tampered with, or sealed with
	// different associated data.
	ErrDecrypt = errors.New("keyring: cannot decrypt")
)

// Config is the keyring config section.
type Config struct {
	// Keys maps key IDs to base64 (URL-safe or standard) 32-byte keys.
	// In env: TEGEL_KEYRING_KEYS=k1=<key>,k2=<key>, or TEGEL_KEYRING_KEYS_FILE.
	Keys map[string]string `config:"keys" secret:"true"`
	// Primary is the key that seals new values. Optional with one key.
	Primary string `config:"primary"`
}

var idPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

// Keyring seals and opens values with the configured master keys.
type Keyring struct {
	aeads   map[string]cipher.AEAD
	raw     map[string][]byte
	primary string
}

// New reads the keyring section. Malformed keys are config errors; a
// missing key fails start, so `keyring generate` still runs without one.
func New(app *core.App) *Keyring {
	k := &Keyring{aeads: map[string]cipher.AEAD{}, raw: map[string][]byte{}}
	var cfg Config
	if err := app.Bind("keyring", &cfg); err != nil {
		return k
	}
	if err := k.load(cfg); err != nil {
		app.AddError(fmt.Errorf("keyring: %w", err))
	}
	app.Hook(core.Hook{Name: "keyring", Start: func(context.Context) error { return k.ready() }})
	app.Command(core.Command{
		Name:  "keyring",
		Usage: "keyring generate   prints a new key as id=key for keyring.keys",
		Run: func(_ context.Context, args []string) error {
			if len(args) != 1 || args[0] != "generate" {
				return errors.New("usage: keyring generate")
			}
			key, err := GenerateKey()
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(app.Stdout(), "%s=%s\n", generateID(), key)
			return err
		},
	})
	return k
}

func (k *Keyring) load(cfg Config) error {
	for _, id := range slices.Sorted(maps.Keys(cfg.Keys)) {
		if !idPattern.MatchString(id) {
			return fmt.Errorf("key id %q: use letters, digits, - and _", id)
		}
		key, err := decodeKey(cfg.Keys[id])
		if err != nil {
			return fmt.Errorf("key %s: %w", id, err)
		}
		block, err := aes.NewCipher(key)
		if err != nil {
			return fmt.Errorf("key %s: %w", id, err)
		}
		aead, err := cipher.NewGCM(block)
		if err != nil {
			return fmt.Errorf("key %s: %w", id, err)
		}
		k.aeads[id], k.raw[id] = aead, key
	}
	switch {
	case cfg.Primary != "":
		if _, ok := k.aeads[cfg.Primary]; !ok {
			return fmt.Errorf("primary %q is not in keys", cfg.Primary)
		}
		k.primary = cfg.Primary
	case len(k.aeads) == 1:
		for id := range k.aeads {
			k.primary = id
		}
	case len(k.aeads) > 1:
		return errors.New("primary is required with more than one key")
	}
	return nil
}

func (k *Keyring) ready() error {
	if k.primary == "" {
		return errors.New("keyring: no keys configured; create one with `keyring generate` and set keyring.keys (TEGEL_KEYRING_KEYS_FILE in production)")
	}
	return nil
}

func decodeKey(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	key, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
	if err != nil {
		key, err = base64.StdEncoding.DecodeString(s)
	}
	if err != nil {
		return nil, errors.New("not base64")
	}
	if len(key) != KeySize {
		return nil, fmt.Errorf("want %d bytes, got %d", KeySize, len(key))
	}
	return key, nil
}

// generateID names a generated key after the day plus a random suffix, so
// two keys made on one day (a same-day rotation) still get distinct IDs.
func generateID() string {
	return "k" + time.Now().UTC().Format("20060102") + "-" + strings.ToLower(rand.Text()[:6])
}

// GenerateKey returns a new random key, base64url encoded.
func GenerateKey() (string, error) {
	key := make([]byte, KeySize)
	if _, err := rand.Read(key); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(key), nil
}

// Seal encrypts plaintext with the primary key. aad binds the value to its
// context (for example "totp:" + userID), so it can't be moved to another
// row; Open needs the same aad. The result is "<key id>.<base64url>".
func (k *Keyring) Seal(plaintext, aad []byte) (string, error) {
	if err := k.ready(); err != nil {
		return "", err
	}
	aead := k.aeads[k.primary]
	nonce := make([]byte, aead.NonceSize(), aead.NonceSize()+len(plaintext)+aead.Overhead())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	out := aead.Seal(nonce, nonce, plaintext, k.aad(k.primary, aad))
	return k.primary + "." + base64.RawURLEncoding.EncodeToString(out), nil
}

// Open decrypts a value from Seal.
func (k *Keyring) Open(sealed string, aad []byte) ([]byte, error) {
	id, body, ok := strings.Cut(sealed, ".")
	if !ok {
		return nil, ErrDecrypt
	}
	aead, ok := k.aeads[id]
	if !ok {
		return nil, fmt.Errorf("%w %q", ErrUnknownKey, id)
	}
	raw, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil || len(raw) < aead.NonceSize() {
		return nil, ErrDecrypt
	}
	out, err := aead.Open(nil, raw[:aead.NonceSize()], raw[aead.NonceSize():], k.aad(id, aad))
	if err != nil {
		return nil, ErrDecrypt
	}
	return out, nil
}

// The key ID is authenticated too, so a value can't be relabelled.
func (k *Keyring) aad(id string, aad []byte) []byte {
	return append([]byte(id+"\x00"), aad...)
}

// NeedsReseal reports whether sealed was made with a key other than the
// primary.
func (k *Keyring) NeedsReseal(sealed string) bool {
	id, _, _ := strings.Cut(sealed, ".")
	return id != k.primary
}

// Reseal re-encrypts sealed under the primary key if needed, reporting
// whether it changed.
func (k *Keyring) Reseal(sealed string, aad []byte) (string, bool, error) {
	if !k.NeedsReseal(sealed) {
		return sealed, false, nil
	}
	plain, err := k.Open(sealed, aad)
	if err != nil {
		return "", false, err
	}
	out, err := k.Seal(plain, aad)
	return out, err == nil, err
}

// Derive returns n bytes derived from the primary key for purpose (HKDF-SHA256),
// for libraries that want a raw key. Rotating the primary changes the result,
// so only use it for short-lived data.
func (k *Keyring) Derive(purpose string, n int) []byte {
	if k.primary == "" {
		return nil
	}
	out, err := hkdf.Key(sha256.New, k.raw[k.primary], nil, "tegel keyring: "+purpose, n)
	if err != nil {
		return nil
	}
	return out
}
