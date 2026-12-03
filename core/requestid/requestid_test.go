package requestid_test

import (
	"context"
	"testing"

	"github.com/iszla/tegel/core/requestid"
)

func TestRoundTrip(t *testing.T) {
	ctx := requestid.With(context.Background(), "abc")
	if got := requestid.From(ctx); got != "abc" {
		t.Fatalf("got %q", got)
	}
}

func TestMissingIsEmpty(t *testing.T) {
	if got := requestid.From(context.Background()); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestNewIsUniqueHex(t *testing.T) {
	a, b := requestid.New(), requestid.New()
	if a == b || len(a) != 32 {
		t.Fatalf("a=%q b=%q", a, b)
	}
	for _, c := range a {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			t.Fatalf("not hex: %q", a)
		}
	}
}
