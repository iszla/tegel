package se_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/iszla/tegel/modules/se"
)

func TestCompanyNumbers(t *testing.T) {
	for in, want := range map[string]string{
		"556016-0680":   "556016-0680",
		"5560160680":    "556016-0680",
		"556016 - 0680": "556016-0680",
		"16556016-0680": "556016-0680", // the 12-digit form authorities use
		"202100-5448":   "202100-5448",
	} {
		got, err := se.ParseCompanyNumber(in)
		if err != nil || got.String() != want || got.Digits() != strings.ReplaceAll(want, "-", "") {
			t.Errorf("%q: %v, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "556016-0681", "556016-068", "55601606800", "19556016-0680", "556016-068x", "５５６０１６0680", "121212-1212", "556016+0680"} {
		if got, err := se.ParseCompanyNumber(in); !errors.Is(err, se.ErrInvalid) {
			t.Errorf("%q: %v, %v", in, got, err)
		}
	}
}

func TestPersonalNumbers(t *testing.T) {
	now := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	for in, want := range map[string]string{
		"19121212-1212": "19121212-1212",
		"191212121212":  "19121212-1212",
		"121212+1212":   "19121212-1212", // + means 100 years or more
		"121212-1212":   "20121212-1212",
		"1212121212":    "20121212-1212",
	} {
		got, err := se.ParsePersonalNumber(in, now)
		if err != nil || got.Full() != want {
			t.Errorf("%q: %q, %v", in, got.Full(), err)
		}
	}
	// A coordination number has 60 added to the day.
	co, err := se.ParsePersonalNumber("701063-2391", now)
	if err != nil || !co.Coordination() || co.Born() != time.Date(1970, 10, 3, 0, 0, 0, 0, time.UTC) {
		t.Errorf("coordination number: %v %v %v", co.Coordination(), co.Born(), err)
	}
	for _, in := range []string{"", "121212-1213", "20121312-1212", "20120230-1212", "556016-0680", "20991212-1212", "1212-121212", "18121212-1212"} {
		if _, err := se.ParsePersonalNumber(in, now); !errors.Is(err, se.ErrInvalid) {
			t.Errorf("%q: %v", in, err)
		}
	}
}

// Printing or logging one by mistake must not leak it.
func TestPersonalNumbersAreMasked(t *testing.T) {
	p, err := se.ParsePersonalNumber("19121212-1212", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	slog.New(slog.NewTextHandler(&b, nil)).Info("x", "p", p, "nested", struct{ P se.PersonalNumber }{p})
	js, _ := json.Marshal(p)
	_, perr := se.ParsePersonalNumber("19121212-1213", time.Now())
	for _, out := range []string{p.String(), fmt.Sprintf("%v %+v %#v %s %q", p, p, p, p, p), b.String(), string(js), perr.Error()} {
		if strings.Contains(out, "121") && strings.Contains(out, "-121") || strings.Contains(out, "1212121") {
			t.Errorf("leaks: %s", out)
		}
	}
	if p.String() != "19121212-****" {
		t.Errorf("%s", p)
	}
}

func TestVATNumbers(t *testing.T) {
	c, err := se.ParseCompanyNumber("556016-0680")
	if err != nil || c.VAT() != "SE556016068001" {
		t.Fatalf("%v %v", c.VAT(), err)
	}
	for in, want := range map[string]string{
		"SE556016068001":    "SE556016068001",
		"se 556016-0680 01": "SE556016068001",
		"ATU12345678":       "ATU12345678",
		"DE 123 456 789":    "DE123456789",
		"EL123456789":       "EL123456789",
		"NL123456789B01":    "NL123456789B01",
		"IE1234567WA":       "IE1234567WA",
		"XI123456789":       "XI123456789",
	} {
		if got, err := se.ParseVATNumber(in); err != nil || got.String() != want || got.Country() != want[:2] {
			t.Errorf("%q: %v, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "SE", "SE556016068101", "SE556016068000", "SE5560160680", "GB123456789", "AT12345678", "DE12345678", "556016068001", "GR123456789"} {
		if got, err := se.ParseVATNumber(in); !errors.Is(err, se.ErrInvalid) {
			t.Errorf("%q: %v, %v", in, got, err)
		}
	}
}
