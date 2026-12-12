package se

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// giro is s without spaces and dashes, checked: from to to digits, the last
// a check digit.
func giro(s, what string, from, to int) (string, error) {
	digits := strings.NewReplacer(" ", "", "-", "").Replace(s)
	if len(digits) < from || len(digits) > to || !onlyDigits(digits) || !luhn(digits) {
		return "", fmt.Errorf("%w: not a %s number", ErrInvalid, what)
	}
	return digits, nil
}

func onlyDigits(s string) bool {
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}

// ParseBankgiro reads a bankgiro number and returns its usual form,
// 5050-1055 or 991-2346.
func ParseBankgiro(s string) (string, error) {
	d, err := giro(s, "bankgiro", 7, 8)
	if err != nil {
		return "", err
	}
	return d[:len(d)-4] + "-" + d[len(d)-4:], nil
}

// ParsePlusgiro reads a plusgiro number and returns its usual form,
// 90 00 03-5: pairs from the right, then the check digit.
func ParsePlusgiro(s string) (string, error) {
	d, err := giro(s, "plusgiro", 2, 8)
	if err != nil {
		return "", err
	}
	out := "-" + d[len(d)-1:]
	for rest := d[:len(d)-1]; rest != ""; {
		at := max(len(rest)-2, 0)
		out = rest[at:] + out
		if rest = rest[:at]; rest != "" {
			out = " " + out
		}
	}
	return out, nil
}

// Reference makes a payment reference (OCR number) of digits, such as an
// invoice's number, by adding a check digit. With length a digit for the
// reference's length comes before it. Which one to use is in the company's
// agreement with its bank, and banks refuse payments with the wrong kind.
func Reference(digits string, length bool) (string, error) {
	if length {
		digits += strconv.Itoa((len(digits) + 2) % 10)
	}
	if !onlyDigits(digits) || len(digits) > 24 {
		return "", fmt.Errorf("%w: a reference is made of 1 to 24 digits", ErrInvalid)
	}
	for check := range 10 {
		if r := digits + strconv.Itoa(check); luhn(r) {
			return r, nil
		}
	}
	panic("se: one of ten check digits always fits")
}

// IsReference reports whether s can be a payment reference: 2 to 25 digits,
// the last a check digit.
func IsReference(s string) bool {
	return len(s) >= 2 && len(s) <= 25 && onlyDigits(s) && luhn(s)
}

// FoodVAT is the VAT rate of food in percent on the day it is delivered:
// 6 from 1 April 2026 to 31 December 2027 (SFS 2026:118, 2026:119), else
// 12. Meals in restaurants are always 12.
func FoodVAT(day time.Time) int {
	if d := day.Format(time.DateOnly); d >= "2026-04-01" && d <= "2027-12-31" {
		return 6
	}
	return 12
}

// LateMargin is what the Interest Act (6 §) adds to the reference rate on
// late payments, in hundredths of a percent.
const LateMargin = 800

// referenceRates are the Riksbank's, by the half-year they began, in
// hundredths of a percent. A new one is set on the last weekday of June and
// December.
func referenceRates() []struct {
	from string
	rate int64
} {
	return []struct {
		from string
		rate int64
	}{{"2023-01-01", 250}, {"2023-07-01", 350}, {"2024-01-01", 400}, {"2024-07-01", 400}, {"2025-01-01", 300}, {"2025-07-01", 200}, {"2026-01-01", 200}, {"2026-07-01", 200}}
}

// ReferenceRate is the reference rate (referensräntan) on a day, in
// hundredths of a percent. known is false for a half-year this version
// doesn't know the rate of; rate is then the nearest one it knows.
func ReferenceRate(day time.Time) (rate int64, known bool) {
	half := halfYear(day).Format(time.DateOnly)
	list := referenceRates()
	rate = list[0].rate
	for _, r := range list {
		if r.from > half {
			break
		}
		rate, known = r.rate, r.from == half
	}
	return rate, known
}

func halfYear(day time.Time) time.Time {
	month := time.January
	if day.Month() >= time.July {
		month = time.July
	}
	return time.Date(day.Year(), month, 1, 0, 0, 0, 0, time.UTC)
}

// InterestPart is interest at one rate.
type InterestPart struct {
	From, To time.Time // both included
	Days     int
	Rate     int64 // per year, in hundredths of a percent
	Amount   int64
}

// LateInterest is the simple interest on amount, in öre, from the day after
// due to to, at the reference rate plus margin. It is split where the rate
// changes, and each part rounded to whole öre.
func LateInterest(amount int64, due, to time.Time, margin int64) (total int64, parts []InterestPart) {
	date := func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC) }
	from, to := date(due).AddDate(0, 0, 1), date(to)
	for amount > 0 && !from.After(to) {
		end := halfYear(from).AddDate(0, 6, -1)
		if end.After(to) {
			end = to
		}
		reference, _ := ReferenceRate(from)
		p := InterestPart{From: from, To: end, Days: int(end.Sub(from).Hours()/24) + 1, Rate: reference + margin}
		const year = 365 * 10_000
		p.Amount = (amount*p.Rate*int64(p.Days) + year/2) / year
		if n := len(parts); n > 0 && parts[n-1].Rate == p.Rate {
			last := &parts[n-1]
			last.To, last.Days = p.To, last.Days+p.Days
			last.Amount = (amount*last.Rate*int64(last.Days) + year/2) / year
		} else {
			parts = append(parts, p)
		}
		from = end.AddDate(0, 0, 1)
	}
	for _, p := range parts {
		total += p.Amount
	}
	return total, parts
}
