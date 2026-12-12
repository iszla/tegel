package i18n

import (
	"math"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/currency"
	"golang.org/x/text/language"
)

const nbsp = " "

// format is how a language writes dates, numbers and amounts. English is
// British: day before month, as readers in Europe expect. Screens should
// use en-GB in the browser's Intl to match.
type format struct {
	months              []string // nil: dates come as 2006-01-02
	short               string
	group, point, minus string
	symbols             map[string]string // other currencies show their code
	before              bool              // the currency comes first
}

func iso() format {
	return format{short: time.DateOnly, group: nbsp, point: ",", minus: "−"}
}

func formatFor(tag language.Tag) format {
	base, _ := tag.Base()
	switch base.String() {
	case "en":
		return format{
			months: []string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"},
			short:  "02/01/2006", group: ",", point: ".", minus: "-",
			symbols: map[string]string{"EUR": "€", "GBP": "£", "USD": "US$"}, before: true,
		}
	case "sv":
		f := iso()
		f.months = []string{"januari", "februari", "mars", "april", "maj", "juni", "juli", "augusti", "september", "oktober", "november", "december"}
		f.symbols = map[string]string{"SEK": "kr", "EUR": "€", "USD": "US$"}
		return f
	}
	return iso()
}

// Date is the day of d in its own time zone, with the month in words.
func (p *Printer) Date(d time.Time) string {
	if p.format.months == nil {
		return d.Format(time.DateOnly)
	}
	return strconv.Itoa(d.Day()) + " " + p.format.months[d.Month()-1] + " " + strconv.Itoa(d.Year())
}

// ShortDate is the day of d in digits.
func (p *Printer) ShortDate(d time.Time) string { return d.Format(p.format.short) }

// Time is the time of day of d, in 24 hours.
func (p *Printer) Time(d time.Time) string { return d.Format("15:04") }

// Number writes v with a fixed number of decimals.
func (p *Printer) Number(v float64, decimals int) string {
	whole, fraction, _ := strings.Cut(strconv.FormatFloat(math.Abs(v), 'f', decimals, 64), ".")
	negative := v < 0 && strings.Trim(whole+fraction, "0") != ""
	return p.sign(negative) + p.number(whole, fraction)
}

// Money writes an amount given in the currency's smallest unit (öre,
// cents). currency is its ISO code.
func (p *Printer) Money(minor int64, code string) string {
	decimals := 2
	if u, err := currency.ParseISO(code); err == nil {
		decimals, _ = currency.Standard.Rounding(u)
	}
	digits := strings.TrimPrefix(strconv.FormatInt(minor, 10), "-")
	if missing := decimals + 1 - len(digits); missing > 0 {
		digits = strings.Repeat("0", missing) + digits
	}
	cut := len(digits) - decimals
	amount, sign := p.number(digits[:cut], digits[cut:]), p.sign(minor < 0)
	symbol, known := p.format.symbols[code]
	switch {
	case p.format.before && known:
		return sign + symbol + amount
	case p.format.before:
		return sign + code + nbsp + amount
	case known:
		return sign + amount + nbsp + symbol
	}
	return sign + amount + nbsp + code
}

func (p *Printer) sign(negative bool) string {
	if negative {
		return p.format.minus
	}
	return ""
}

func (p *Printer) number(whole, fraction string) string {
	var b strings.Builder
	for i, d := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteString(p.format.group)
		}
		b.WriteRune(d)
	}
	if fraction != "" {
		b.WriteString(p.format.point + fraction)
	}
	return b.String()
}
