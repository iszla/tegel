package signature_test

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/iszla/tegel/modules/webhooks/signature"
)

func TestVerify(t *testing.T) {
	secret := "whsec_" + "MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw"
	body := []byte(`{"type":"x"}`)
	now := time.Now()
	sig, err := signature.Sign(secret, "msg_1", now, body)
	if err != nil {
		t.Fatal(err)
	}
	h := http.Header{}
	h.Set("Webhook-Id", "msg_1")
	h.Set("Webhook-Timestamp", strconv.FormatInt(now.Unix(), 10))
	h.Set("Webhook-Signature", "v1,bogus "+sig)
	if err := signature.Verify(secret, h, body, time.Minute); err != nil {
		t.Fatalf("any listed signature may match: %v", err)
	}
	old := h.Clone()
	old.Set("Webhook-Timestamp", "1")
	if err := signature.Verify(secret, old, body, time.Minute); err == nil {
		t.Fatal("stale timestamp verified")
	}
	if _, err := signature.Sign("whsec_!!", "msg_1", now, body); err == nil {
		t.Fatal("bad secret signed")
	}
	for name, h := range map[string]http.Header{"nothing": {}, "another id": with(h, signature.HeaderID, "msg_2"), "old": old} {
		if err := signature.Verify(secret, h, body, time.Minute); !errors.Is(err, signature.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func with(h http.Header, key, value string) http.Header {
	h = h.Clone()
	h.Set(key, value)
	return h
}

func TestNewSecret(t *testing.T) {
	a, b := signature.NewSecret(), signature.NewSecret()
	if a == b || !strings.HasPrefix(a, "whsec_") {
		t.Fatalf("%q %q", a, b)
	}
	if _, err := signature.Sign(a, "msg_1", time.Now(), nil); err != nil {
		t.Fatal(err)
	}
}
