package customers

import (
	"context"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/iszla/tegel/kits/customers/internal/workspace"
	"github.com/iszla/tegel/modules/se"
)

const maxTags = 20

var (
	countryForm = regexp.MustCompile(`^[A-Z]{2}$`)
	phoneForm   = regexp.MustCompile(`^[+0-9][0-9 ()/.-]{3,}$`)
)

func refuse(text string, pairs ...any) error {
	return workspace.Refuse(workspace.ErrInvalid, text, pairs...)
}

// check tidies a customer and refuses what can't be right.
func (c *Customers) check(x *Customer, fields []Field) error {
	for _, s := range []*string{&x.Name, &x.Number, &x.VATNumber, &x.Email, &x.Phone, &x.Website, &x.Address, &x.Postcode, &x.City, &x.Country, &x.Language} {
		*s = strings.TrimSpace(*s)
		if utf8.RuneCountInString(*s) > 500 {
			return refuse("customers.too_long", "Max", 500)
		}
	}
	if x.Name = strings.Join(strings.Fields(x.Name), " "); x.Name == "" || utf8.RuneCountInString(x.Name) > 200 {
		return refuse("customers.name_length", "Max", 200)
	}
	if x.Kind != KindCompany && x.Kind != KindPerson {
		return refuse("customers.kind")
	}
	if x.Country = strings.ToUpper(x.Country); x.Country == "" {
		x.Country = "SE"
	}
	if !countryForm.MatchString(x.Country) {
		return refuse("customers.country")
	}
	if err := checkNumbers(x, c.now()); err != nil {
		return err
	}
	if err := checkReach(&x.Email, x.Phone); err != nil {
		return err
	}
	if x.Website != "" {
		if !strings.Contains(x.Website, "://") {
			x.Website = "https://" + x.Website
		}
		// Shown as a link, so nothing but web addresses.
		if u, err := url.Parse(x.Website); err != nil || (u.Scheme != "https" && u.Scheme != "http") || !strings.Contains(u.Host, ".") {
			return refuse("customers.website")
		}
	}
	if x.Language != "" && !slices.Contains(c.ws.Texts.Languages(), x.Language) {
		return refuse("customers.language")
	}
	var err error
	if x.Tags, err = checkTags(x.Tags); err != nil {
		return err
	}
	return checkValues(x, fields)
}

func checkNumbers(x *Customer, now time.Time) error {
	if x.Kind == KindPerson && x.Number != "" {
		return refuse("customers.number_person")
	}
	if x.Number != "" && x.Country == "SE" {
		if n, err := se.ParseCompanyNumber(x.Number); err == nil {
			x.Number = n.String()
		} else if p, err := se.ParsePersonalNumber(x.Number, now); err == nil { // a sole trader's
			d := p.Full()
			d = strings.ReplaceAll(d, "-", "")
			x.Number = d[len(d)-10:len(d)-4] + "-" + d[len(d)-4:]
		} else {
			return refuse("customers.number")
		}
	}
	if x.VATNumber != "" {
		v, err := se.ParseVATNumber(x.VATNumber)
		if err != nil {
			return refuse("customers.vat_number")
		}
		x.VATNumber = v.String()
	}
	return nil
}

func checkReach(email *string, phone string) error {
	if *email != "" {
		a, err := mail.ParseAddress(*email)
		if err != nil || a.Address != *email {
			return refuse("customers.email", "Email", *email)
		}
		*email = strings.ToLower(*email)
	}
	if phone != "" && !phoneForm.MatchString(phone) {
		return refuse("customers.phone", "Phone", phone)
	}
	return nil
}

func checkTags(tags []string) ([]string, error) {
	out := []string{}
	for _, t := range tags {
		t = strings.ToLower(strings.Join(strings.Fields(t), " "))
		if t == "" || slices.Contains(out, t) {
			continue
		}
		if utf8.RuneCountInString(t) > 40 || strings.Contains(t, ",") {
			return nil, refuse("customers.tag")
		}
		out = append(out, t)
	}
	if len(out) > maxTags {
		return nil, refuse("customers.tags", "Max", maxTags)
	}
	slices.Sort(out)
	return out, nil
}

func checkValues(x *Customer, fields []Field) error {
	out := map[string]string{}
	for id, v := range x.Values {
		if v = strings.TrimSpace(v); v == "" {
			continue
		}
		i := slices.IndexFunc(fields, func(f Field) bool { return f.ID == id })
		if i < 0 {
			return refuse("customers.no_such_field")
		}
		v, err := fields[i].check(v)
		if err != nil {
			return err
		}
		out[id] = v
	}
	x.Values = out
	return nil
}

// check tidies a value of the field.
func (f Field) check(v string) (string, error) {
	switch f.Kind {
	case FieldNumber:
		v = strings.ReplaceAll(strings.Join(strings.Fields(v), ""), ",", ".")
		if !regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?$`).MatchString(v) || len(v) > 30 {
			return "", refuse("customers.value_number", "Field", f.Name)
		}
	case FieldDate:
		if _, err := time.Parse(time.DateOnly, v); err != nil {
			return "", refuse("customers.value_date", "Field", f.Name)
		}
	case FieldChoice:
		i := slices.IndexFunc(f.Choices, func(c string) bool { return strings.EqualFold(c, v) })
		if i < 0 {
			return "", refuse("customers.value_choice", "Field", f.Name)
		}
		v = f.Choices[i]
	default:
		if utf8.RuneCountInString(v) > 2000 {
			return "", refuse("customers.too_long", "Max", 2000)
		}
	}
	return v, nil
}

func checkContact(x *Contact) error {
	for _, s := range []*string{&x.Name, &x.Title, &x.Email, &x.Phone} {
		if *s = strings.TrimSpace(*s); utf8.RuneCountInString(*s) > 200 {
			return refuse("customers.too_long", "Max", 200)
		}
	}
	if x.Name == "" {
		return refuse("customers.name_length", "Max", 200)
	}
	return checkReach(&x.Email, x.Phone)
}

// checkOwner refuses an owner who isn't a member of the company.
func (c *Customers) checkOwner(ctx context.Context, id string) error {
	if id == "" {
		return nil
	}
	ok, err := c.ws.Authz.IsMember(ctx, id)
	if err == nil && !ok {
		err = refuse("customers.owner")
	}
	return err
}

// digits keeps a number's digits, so 070-123 45 is found as 07012345.
func digits(s string) string {
	return strings.Map(func(r rune) rune {
		if _, err := strconv.Atoi(string(r)); err != nil {
			return -1
		}
		return r
	}, s)
}
