package totp

import (
	"testing"
	"time"
)

// RFC 6238 appendix B, SHA-1, 8 digits.
func TestRFC6238Vectors(t *testing.T) {
	secret := []byte("12345678901234567890")
	for unix, want := range map[int64]string{
		59:          "94287082",
		1111111109:  "07081804",
		1111111111:  "14050471",
		1234567890:  "89005924",
		2000000000:  "69279037",
		20000000000: "65353130",
	} {
		if got := generate(secret, step(time.Unix(unix, 0), 30*time.Second), 8); got != want {
			t.Errorf("%d: got %s want %s", unix, got, want)
		}
	}
}
