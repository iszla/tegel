package se_test

import (
	"errors"
	"testing"
	"time"

	"github.com/iszla/tegel/modules/se"
)

func TestGiroNumbers(t *testing.T) {
	for in, want := range map[string]string{"5050-1055": "5050-1055", "50501055": "5050-1055", "991-2346": "991-2346", "991 2346": "991-2346"} {
		if got, err := se.ParseBankgiro(in); err != nil || got != want {
			t.Errorf("bankgiro %q: %q, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "5050-1056", "12345", "505010555", "5050-105x"} {
		if got, err := se.ParseBankgiro(in); !errors.Is(err, se.ErrInvalid) {
			t.Errorf("bankgiro %q: %q, %v", in, got, err)
		}
	}
	for in, want := range map[string]string{"90 00 03-5": "90 00 03-5", "9000035": "90 00 03-5", "4-2": "4-2", "123458-3": ""} {
		got, err := se.ParsePlusgiro(in)
		if got != want || (want == "") != errors.Is(err, se.ErrInvalid) {
			t.Errorf("plusgiro %q: %q, %v", in, got, err)
		}
	}
}

func TestReferences(t *testing.T) {
	for _, c := range []struct {
		digits string
		length bool
		want   string
	}{{"1001", false, "10017"}, {"1001", true, "100164"}, {"7", false, "75"}} {
		got, err := se.Reference(c.digits, c.length)
		if err != nil || got != c.want || !se.IsReference(got) {
			t.Errorf("%+v: %q, %v", c, got, err)
		}
	}
	for _, in := range []string{"", "12a", "1234567890123456789012345"} {
		if got, err := se.Reference(in, false); !errors.Is(err, se.ErrInvalid) {
			t.Errorf("%q: %q, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "1", "10018", "1001 7", "x"} {
		if se.IsReference(in) {
			t.Errorf("%q passed", in)
		}
	}
}

func TestFoodVAT(t *testing.T) {
	for date, want := range map[string]int{"2026-03-31": 12, "2026-04-01": 6, "2027-12-31": 6, "2028-01-01": 12} {
		d, _ := time.Parse(time.DateOnly, date)
		if got := se.FoodVAT(d); got != want {
			t.Errorf("%s: %d", date, got)
		}
	}
}

func TestLateInterest(t *testing.T) {
	day := func(s string) time.Time { d, _ := time.Parse(time.DateOnly, s); return d }
	for _, c := range []struct {
		name          string
		due, to       string
		amount, total int64
		parts         int
	}{
		{"paid in time", "2026-12-10", "2026-12-10", 1_000_000, 0, 0},
		{"a day late", "2026-12-10", "2026-12-11", 1_000_000, 274, 1},                                   // 10,000 × 10% / 365
		{"a month late", "2026-09-30", "2026-10-30", 1_000_000, 8_219, 1},                               // 30 days
		{"over a half-year with another rate", "2025-06-20", "2025-07-10", 1_000_000, 3_014 + 2_740, 2}, // 10 days at 11%, 10 at 10%
		{"nothing owed", "2026-01-01", "2026-12-01", 0, 0, 0},
	} {
		total, parts := se.LateInterest(c.amount, day(c.due), day(c.to), se.LateMargin)
		if total != c.total || len(parts) != c.parts {
			t.Errorf("%s: %d %+v", c.name, total, parts)
		}
	}
	// The rate of a half-year that isn't decided yet is the last known one.
	if rate, known := se.ReferenceRate(day("2099-01-01")); rate == 0 || known {
		t.Errorf("%d %v", rate, known)
	}
	if rate, known := se.ReferenceRate(day("2026-12-31")); rate != 200 || !known {
		t.Errorf("%d %v", rate, known)
	}
}
