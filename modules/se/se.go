// Package se checks and formats Swedish company numbers and personal
// numbers, and VAT numbers of EU countries. It makes no network calls: a
// number that passes is well-formed, not necessarily registered.
package se

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ErrInvalid is wrapped by every parse error.
var ErrInvalid = errors.New("invalid number")

// luhn checks digits against the last one (modulus 10).
func luhn(digits string) bool {
	sum := 0
	for i := range len(digits) {
		d := int(digits[i] - '0')
		if (len(digits)-i)%2 == 0 {
			if d *= 2; d > 9 {
				d -= 9
			}
		}
		sum += d
	}
	return sum%10 == 0
}

// CompanyNumber is an organisationsnummer, which every Swedish company and
// association has. The zero value is none.
type CompanyNumber struct{ digits string }

var companyForm = regexp.MustCompile(`^(?:16)?([0-9]{6})-?([0-9]{4})$`)

// ParseCompanyNumber reads "556016-0680", with or without the dash and the
// prefix 16. A sole trader uses their personal number instead.
func ParseCompanyNumber(s string) (CompanyNumber, error) {
	m := companyForm.FindStringSubmatch(strings.ReplaceAll(s, " ", ""))
	// The third digit is at least 2, which no month in a personal number is.
	if m == nil || m[1][2] < '2' || !luhn(m[1]+m[2]) {
		return CompanyNumber{}, fmt.Errorf("%w: not a Swedish company number", ErrInvalid)
	}
	return CompanyNumber{m[1] + m[2]}, nil
}

// String is the usual form, 556016-0680.
func (c CompanyNumber) String() string {
	if c.digits == "" {
		return ""
	}
	return c.digits[:6] + "-" + c.digits[6:]
}

// Digits is the number without the dash, for storing and comparing.
func (c CompanyNumber) Digits() string { return c.digits }

// VAT is the VAT number the company has if it is registered for VAT.
func (c CompanyNumber) VAT() string {
	if c.digits == "" {
		return ""
	}
	return "SE" + c.digits + "01"
}

// PersonalNumber is a personnummer or samordningsnummer. It is personal
// data: printing, logging and encoding it show the birth date only. Use
// Full where the number itself is needed.
type PersonalNumber struct {
	date, last string // YYYYMMDD as written, and the last four
	born       time.Time
}

var personalForm = regexp.MustCompile(`^([0-9]{2})?([0-9]{6})([-+]?)([0-9]{4})$`)

// ParsePersonalNumber reads a personal or coordination number with 10 or 12
// digits. With 10, now settles the century: the latest that isn't in the
// future, or the one before with a plus sign.
func ParsePersonalNumber(s string, now time.Time) (PersonalNumber, error) {
	invalid := fmt.Errorf("%w: not a Swedish personal number", ErrInvalid)
	m := personalForm.FindStringSubmatch(strings.ReplaceAll(s, " ", ""))
	if m == nil || !luhn(m[2]+m[4]) || (m[1] != "" && m[3] == "+") {
		return PersonalNumber{}, invalid
	}
	born := func(century int) (time.Time, bool) {
		yy, _ := strconv.Atoi(m[2][:2])
		month, _ := strconv.Atoi(m[2][2:4])
		day, _ := strconv.Atoi(m[2][4:])
		if day > 60 { // coordination number
			day -= 60
		}
		d := time.Date(century*100+yy, time.Month(month), day, 0, 0, 0, 0, time.UTC)
		return d, int(d.Month()) == month && d.Day() == day && !d.After(now)
	}
	if m[1] != "" {
		century, _ := strconv.Atoi(m[1])
		d, ok := born(century)
		if !ok || century < 19 {
			return PersonalNumber{}, invalid
		}
		return PersonalNumber{date: m[1] + m[2], last: m[4], born: d}, nil
	}
	for century := now.Year() / 100; century >= now.Year()/100-2; century-- {
		d, ok := born(century)
		if !ok || (m[3] == "+" && now.Year()-d.Year() < 100) {
			continue
		}
		return PersonalNumber{date: strconv.Itoa(century) + m[2], last: m[4], born: d}, nil
	}
	return PersonalNumber{}, invalid
}

// Full is the whole number, 19121212-1212.
func (p PersonalNumber) Full() string {
	if p.date == "" {
		return ""
	}
	return p.date + "-" + p.last
}

// Born is the date of birth.
func (p PersonalNumber) Born() time.Time { return p.born }

// Coordination reports whether it is a samordningsnummer, for people who
// aren't registered as living in Sweden.
func (p PersonalNumber) Coordination() bool { return p.date != "" && p.date[6] >= '6' }

// String hides the last four digits.
func (p PersonalNumber) String() string {
	if p.date == "" {
		return ""
	}
	return p.date + "-****"
}

// Format keeps every fmt verb from showing the number.
func (p PersonalNumber) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, p.String()) }

// LogValue implements slog.LogValuer.
func (p PersonalNumber) LogValue() slog.Value { return slog.StringValue(p.String()) }

// MarshalText hides the last four digits; encode Full to keep them.
func (p PersonalNumber) MarshalText() ([]byte, error) { return []byte(p.String()), nil }

// VATNumber is a VAT number of an EU country or Northern Ireland.
type VATNumber struct{ s string }

// vatForm is a country's structure in the European Commission's VIES FAQ,
// without the country itself. Greece is EL, Northern Ireland XI.
func vatForm(country string) string {
	switch country {
	case "AT":
		return `U[0-9]{8}`
	case "BE":
		return `[01][0-9]{9}`
	case "BG":
		return `[0-9]{9,10}`
	case "CY":
		return `[0-9]{8}[A-Z]`
	case "CZ":
		return `[0-9]{8,10}`
	case "DE", "EE", "EL", "PT":
		return `[0-9]{9}`
	case "DK", "FI", "HU", "LU", "MT", "SI":
		return `[0-9]{8}`
	case "ES":
		return `[A-Z][0-9]{7}[A-Z0-9]|[0-9]{8}[A-Z]`
	case "FR":
		return `[A-Z0-9]{2}[0-9]{9}`
	case "HR", "IT", "LV":
		return `[0-9]{11}`
	case "IE":
		return `[0-9][A-Z0-9+*][0-9]{5}[A-Z]|[0-9]{7}[A-Z]{2}`
	case "LT":
		return `[0-9]{9}|[0-9]{12}`
	case "NL":
		return `[A-Z0-9+*]{12}`
	case "PL", "SK":
		return `[0-9]{10}`
	case "RO":
		return `[0-9]{2,10}`
	case "SE":
		return `[0-9]{12}`
	case "XI":
		return `[0-9]{9}|[0-9]{12}|GD[0-9]{3}|HA[0-9]{3}`
	}
	return ""
}

// ParseVATNumber reads a VAT number starting with its country. Spaces,
// dots and dashes are dropped. Only Swedish check digits are verified.
func ParseVATNumber(s string) (VATNumber, error) {
	s = strings.ToUpper(strings.NewReplacer(" ", "", "-", "", ".", "").Replace(s))
	if len(s) > 2 {
		form := vatForm(s[:2])
		ok, _ := regexp.MatchString(`^(?:`+form+`)$`, s[2:])
		if form != "" && ok && (s[:2] != "SE" || (luhn(s[2:12]) && s[12:] != "00")) {
			return VATNumber{s}, nil
		}
	}
	return VATNumber{}, fmt.Errorf("%w: not an EU VAT number (it starts with the country, like SE556016068001)", ErrInvalid)
}

// String is the number with its country, without spaces.
func (v VATNumber) String() string { return v.s }

// Country is the number's country prefix (EL for Greece, XI for Northern
// Ireland), or "".
func (v VATNumber) Country() string {
	if v.s == "" {
		return ""
	}
	return v.s[:2]
}
