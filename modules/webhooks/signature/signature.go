// Package signature signs and checks webhooks as the Standard Webhooks spec
// says. modules/webhooks sends with it. A service that receives webhooks
// needs only this package, which imports nothing else of tegel.
package signature

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// The headers of a delivery, as in the Standard Webhooks spec.
const (
	HeaderID        = "Webhook-Id"
	HeaderTimestamp = "Webhook-Timestamp"
	HeaderSignature = "Webhook-Signature"
)

const secretPrefix = "whsec_"

// ErrInvalid means Verify rejected a request.
var ErrInvalid = errors.New("webhooks: invalid signature")

// NewSecret returns a random secret for a sender and a receiver to share.
func NewSecret() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return secretPrefix + base64.StdEncoding.EncodeToString(b)
}

func secretKey(secret string) ([]byte, error) {
	key, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, secretPrefix))
	if err != nil || len(key) == 0 {
		return nil, errors.New("webhooks: secret must be whsec_ and base64")
	}
	return key, nil
}

// Sign returns the signature header value for a delivery: "v1," and the
// base64 HMAC-SHA256 of "<id>.<unix timestamp>.<body>" under the secret.
func Sign(secret, id string, ts time.Time, body []byte) (string, error) {
	key, err := secretKey(secret)
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, key)
	_, _ = fmt.Fprintf(mac, "%s.%d.", id, ts.Unix())
	_, _ = mac.Write(body)
	return "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil)), nil
}

// Verify checks a received delivery's signature, and that its timestamp is
// within tolerance of now. The error is ErrInvalid, unless the secret isn't
// one.
func Verify(secret string, h http.Header, body []byte, tolerance time.Duration) error {
	sec, err := strconv.ParseInt(h.Get(HeaderTimestamp), 10, 64)
	if err != nil {
		return fmt.Errorf("%w: bad timestamp", ErrInvalid)
	}
	ts := time.Unix(sec, 0)
	if d := time.Since(ts); d > tolerance || d < -tolerance {
		return fmt.Errorf("%w: timestamp outside tolerance", ErrInvalid)
	}
	want, err := Sign(secret, h.Get(HeaderID), ts, body)
	if err != nil {
		return err
	}
	for sig := range strings.FieldsSeq(h.Get(HeaderSignature)) {
		if hmac.Equal([]byte(sig), []byte(want)) {
			return nil
		}
	}
	return ErrInvalid
}
