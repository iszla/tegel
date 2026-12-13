package customers

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/csv"
	"errors"
	"io"
	"regexp"
	"slices"
	"strings"

	"github.com/iszla/tegel/kits/customers/internal/workspace"
)

const (
	maxImport  = 10_000 // rows
	maxReports = 100    // rows named in an import's answer
)

// Places a column can go to, besides a field of the company's own, as
// "field:" and its id.
func places() []string {
	return []string{"name", "kind", "number", "vat_number", "email", "phone", "website", "address", "postcode", "city", "country", "tags", "contact_name", "contact_title", "contact_email", "contact_phone"}
}

// known are column names that say where they go, in lowercase.
func known(column string) string {
	switch strings.ToLower(strings.TrimSpace(column)) {
	case "name", "namn", "kundnamn", "customer", "kund", "company", "företag", "företagsnamn":
		return "name"
	case "kind", "type", "typ", "kundtyp":
		return "kind"
	case "number", "company number", "organisation number", "organization number", "organisationsnummer", "orgnr", "org.nr", "org nr", "org.nummer":
		return "number"
	case "vat number", "vat", "momsnummer", "momsregistreringsnummer", "vat-nummer", "momsregnr":
		return "vat_number"
	case "email", "e-mail", "e-post", "epost", "mejl", "mail", "e-postadress":
		return "email"
	case "phone", "telephone", "telefon", "tel", "telefonnummer", "mobil":
		return "phone"
	case "website", "web", "hemsida", "webbplats", "webb":
		return "website"
	case "address", "adress", "street", "gatuadress", "utdelningsadress": //nolint:misspell // Swedish
		return "address"
	case "postcode", "zip", "postal code", "postnummer", "postnr":
		return "postcode"
	case "city", "town", "ort", "postort", "stad":
		return "city"
	case "country", "land", "landskod":
		return "country"
	case "tags", "taggar", "etiketter":
		return "tags"
	case "contact", "contact person", "kontakt", "kontaktperson", "er referens": //nolint:misspell // Swedish
		return "contact_name"
	case "contact title", "kontaktpersonens titel":
		return "contact_title"
	case "contact email", "kontaktpersonens e-post":
		return "contact_email"
	case "contact phone", "kontaktpersonens telefon":
		return "contact_phone"
	}
	return ""
}

// Column is a column of a file to import.
type Column struct {
	Name, Example string
	// To is where it looks like it goes; "" is nowhere.
	To string
}

// ReadColumns says what a CSV file has, for the person to match.
func (c *Customers) ReadColumns(ctx context.Context, file string) (columns []Column, rows int, err error) {
	if err := c.ws.Can(ctx, PermEdit); err != nil {
		return nil, 0, err
	}
	fields, err := c.fields(ctx)
	if err != nil {
		return nil, 0, err
	}
	head, body, err := readCSV(file)
	if err != nil {
		return nil, 0, err
	}
	taken := map[string]bool{"": true}
	for i, name := range head {
		col := Column{Name: name}
		for _, row := range body {
			if i < len(row) && row[i] != "" {
				col.Example = row[i]
				break
			}
		}
		to := known(name)
		if to == "" {
			if f := slices.IndexFunc(fields, func(f Field) bool { return strings.EqualFold(f.Name, strings.TrimSpace(name)) }); f >= 0 {
				to = "field:" + fields[f].ID
			}
		}
		if !taken[to] {
			col.To, taken[to] = to, true
		}
		columns = append(columns, col)
	}
	return columns, len(body), nil
}

// Import is what to do with a file.
type Import struct {
	File string
	// To has where each column goes; "" skips it.
	To []string
	// Duplicates also adds customers that look like one there already is.
	Duplicates bool
	// Try only says what would happen.
	Try bool
}

// RowReport is about one row of the file, counted as a spreadsheet does.
type RowReport struct {
	Row  int
	Name string
	// Problem is why the row can't be imported, for the person importing.
	Problem string
	// Same is the customer it looks like, or "" when that is an earlier row.
	Same string
}

// ImportResult is what happened, or would happen.
type ImportResult struct {
	Added    int
	Problems int
	Doubles  int
	// Rows names the first problems and duplicates.
	Rows []RowReport
}

// Import adds customers from a CSV file: every row that can be, in one
// transaction. Rows with problems and, unless asked for, duplicates are
// left out and reported.
func (c *Customers) Import(ctx context.Context, in Import) (ImportResult, error) {
	var res ImportResult
	if err := c.ws.Can(ctx, PermEdit); err != nil {
		return res, err
	}
	fields, err := c.fields(ctx)
	if err != nil {
		return res, err
	}
	_, body, err := readCSV(in.File)
	if err != nil {
		return res, err
	}
	if err := checkPlaces(in.To, fields); err != nil {
		return res, err
	}
	seen, err := c.identities(ctx)
	if err != nil {
		return res, err
	}
	var add []Customer
	texts := c.ws.Texts.For(ctx)
	report := func(r RowReport) {
		if len(res.Rows) < maxReports {
			res.Rows = append(res.Rows, r)
		}
	}
	for i, row := range body {
		x := fromRow(row, in.To)
		err := c.check(&x, fields)
		for j := range x.Contacts {
			err = errors.Join(err, checkContact(&x.Contacts[j]))
		}
		if err != nil {
			refusal, ok := errors.AsType[*workspace.RefusalError](err)
			if !ok {
				return res, err
			}
			res.Problems++
			report(RowReport{Row: i + 2, Name: x.Name, Problem: texts.T(refusal.Text, refusal.Pairs...)})
			continue
		}
		if same, ok := seen.find(x); ok {
			res.Doubles++
			report(RowReport{Row: i + 2, Name: x.Name, Same: same})
			if !in.Duplicates {
				continue
			}
		}
		seen.add(x)
		add = append(add, x)
	}
	res.Added = len(add)
	if in.Try || len(add) == 0 {
		return res, nil
	}
	err = c.db.Tx(ctx, func(tx *sql.Tx) error {
		for i := range add {
			if err := c.insert(ctx, tx, &add[i]); err != nil {
				return err
			}
			if err := c.raise(ctx, tx, eventImported, add[i]); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		c.record(ctx, "customers.imported", "", map[string]any{"added": res.Added})
	}
	return res, err
}

func checkPlaces(to []string, fields []Field) error {
	used := map[string]bool{}
	for _, p := range to {
		id, own := strings.CutPrefix(p, "field:")
		ok := p == "" || slices.Contains(places(), p) || (own && slices.ContainsFunc(fields, func(f Field) bool { return f.ID == id }))
		if !ok || (p != "" && used[p]) {
			return refuse("customers.import_columns")
		}
		used[p] = true
	}
	if !used["name"] {
		return refuse("customers.import_name")
	}
	return nil
}

// same holds what tells customers apart: number, email and name → name of
// the customer that has it.
type same map[string]string

func identity(x Customer) []string {
	out := []string{"name " + sortKey(x.Name)}
	if x.Number != "" {
		out = append(out, "number "+x.Number)
	}
	if x.Email != "" {
		out = append(out, "email "+x.Email)
	}
	return out
}

func (s same) find(x Customer) (string, bool) {
	for _, id := range identity(x) {
		if name, ok := s[id]; ok {
			return name, true
		}
	}
	return "", false
}

func (s same) add(x Customer) {
	for _, id := range identity(x) {
		if _, ok := s[id]; !ok {
			s[id] = x.Name
		}
	}
}

func (c *Customers) identities(ctx context.Context) (same, error) {
	out := same{}
	err := c.scan(ctx, `SELECT name, number, email FROM customers WHERE tenant_id = $1`, []any{tenantOf(ctx)}, func(rows *sql.Rows) error {
		var x Customer
		err := rows.Scan(&x.Name, &x.Number, &x.Email)
		out.add(x)
		return err
	})
	return out, err
}

func fromRow(row, to []string) Customer {
	x := Customer{Values: map[string]string{}}
	var p Contact
	for i, place := range to {
		if i >= len(row) {
			break
		}
		v := unguard(strings.TrimSpace(row[i]))
		switch place {
		case "name":
			x.Name = v
		case "kind":
			x.Kind = kindOf(v)
		case "number":
			x.Number = v
		case "vat_number":
			x.VATNumber = v
		case "email":
			x.Email = v
		case "phone":
			x.Phone = v
		case "website":
			x.Website = v
		case "address":
			x.Address = v
		case "postcode":
			x.Postcode = v
		case "city":
			x.City = v
		case "country":
			x.Country = countryOf(v)
		case "tags":
			x.Tags = strings.Split(v, ",")
		case "contact_name":
			p.Name = v
		case "contact_title":
			p.Title = v
		case "contact_email":
			p.Email = v
		case "contact_phone":
			p.Phone = v
		default:
			if id, ok := strings.CutPrefix(place, "field:"); ok {
				x.Values[id] = v
			}
		}
	}
	if x.Kind == "" { // not said
		x.Kind = KindCompany
		if x.Number == "" && x.VATNumber == "" && p == (Contact{}) && slices.Contains(to, "number") && !companyName(x.Name) {
			x.Kind = KindPerson
		}
	}
	if p != (Contact{}) {
		x.Contacts = []Contact{p}
	}
	return x
}

// companyName reports whether a name says that it is a company's.
func companyName(name string) bool {
	return slices.ContainsFunc(strings.Fields(strings.ToLower(name)), func(w string) bool {
		switch strings.Trim(w, ".,()") {
		case "ab", "hb", "kb", "brf", "förening", "föreningen", "stiftelsen", "kommun", "as", "aps", "oy", "oyj", "gmbh", "ltd", "llc", "inc":
			return true
		}
		return false
	})
}

func kindOf(v string) string {
	switch strings.ToLower(v) {
	case "person", "private", "privatperson", "privat":
		return KindPerson
	case "company", "företag", "organisation", "organization", "förening":
		return KindCompany
	}
	return v
}

func countryOf(v string) string {
	switch strings.ToLower(v) {
	case "sverige", "sweden":
		return "SE"
	case "norge", "norway":
		return "NO"
	case "danmark", "denmark":
		return "DK"
	case "finland":
		return "FI"
	case "tyskland", "germany":
		return "DE"
	}
	return v
}

// readCSV reads a file with comma, semicolon or tab between its columns,
// whichever its first line has most of. Swedish spreadsheets use semicolons.
func readCSV(file string) (head []string, body [][]string, err error) {
	file = strings.TrimPrefix(file, "\ufeff")
	first, _, _ := strings.Cut(file, "\n")
	sep := ','
	for _, s := range ";\t" {
		if strings.Count(first, string(s)) > strings.Count(first, string(sep)) {
			sep = s
		}
	}
	r := csv.NewReader(strings.NewReader(file))
	r.Comma, r.FieldsPerRecord, r.LazyQuotes, r.TrimLeadingSpace = sep, -1, true, true
	for {
		row, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, refuse("customers.import_unreadable")
		}
		if head == nil {
			head = row
			continue
		}
		body = append(body, row)
		if len(body) > maxImport {
			return nil, nil, refuse("customers.import_rows", "Max", maxImport)
		}
	}
	if len(body) == 0 || len(head) > 200 {
		return nil, nil, refuse("customers.import_empty")
	}
	return head, body, nil
}

// A spreadsheet runs a cell starting with one of these as a formula, which
// can send the sheet's contents somewhere. Phone numbers and negative
// numbers start with them too, and are harmless.
const formulaStart = "=+-@\t\r"

var plainNumber = regexp.MustCompile(`^[+-]?[0-9][0-9 ,.()/-]*$`)

// guard makes a spreadsheet show a cell as text, and unguard undoes it.
func guard(s string) string {
	if s != "" && strings.ContainsRune(formulaStart, rune(s[0])) && !plainNumber.MatchString(s) {
		return "'" + s
	}
	return s
}

func unguard(s string) string {
	if rest, ok := strings.CutPrefix(s, "'"); ok && guard(rest) == s {
		return rest
	}
	return s
}

// Export writes the customers f chooses as CSV that opens in a spreadsheet,
// with the first contact of each, in the caller's language. Import reads it
// back.
func (c *Customers) Export(ctx context.Context, w io.Writer, f Filter) error {
	if err := c.ws.Can(ctx, PermView); err != nil {
		return err
	}
	fields, err := c.fields(ctx)
	if err != nil {
		return err
	}
	texts := c.ws.Texts.For(ctx)
	buf := bufio.NewWriter(w)
	_, _ = buf.WriteString("\ufeff") // or Excel reads å as Ã¥; errors come at Flush
	out := csv.NewWriter(buf)
	if texts.Lang() == "sv" {
		out.Comma = ';'
	}
	head := []string{}
	for _, p := range places() {
		head = append(head, texts.T("customers.column_"+p))
	}
	for _, field := range fields {
		head = append(head, guard(field.Name))
	}
	if err := out.Write(head); err != nil {
		return err
	}
	where, args := c.where(ctx, f)
	for f.Limit, f.Offset = 500, 0; ; f.Offset += f.Limit {
		list, err := c.page(ctx, f, where, args)
		if err != nil {
			return err
		}
		first, err := c.firstContacts(ctx, list)
		if err != nil {
			return err
		}
		for _, x := range list {
			p := first[x.ID]
			row := []string{x.Name, texts.T("customers.kind_" + x.Kind), x.Number, x.VATNumber, x.Email, x.Phone, x.Website, x.Address, x.Postcode, x.City, x.Country, strings.Join(x.Tags, ", "), p.Name, p.Title, p.Email, p.Phone}
			for _, field := range fields {
				row = append(row, x.Values[field.ID])
			}
			for i := range row {
				row[i] = guard(row[i])
			}
			if err := out.Write(row); err != nil {
				return err
			}
		}
		if len(list) < f.Limit {
			break
		}
	}
	out.Flush()
	if err := errors.Join(out.Error(), buf.Flush()); err != nil {
		return err
	}
	c.record(ctx, "customers.list_exported", "", nil)
	return nil
}

func (c *Customers) firstContacts(ctx context.Context, list []Customer) (map[string]Contact, error) {
	out := map[string]Contact{}
	if len(list) == 0 {
		return out, nil
	}
	args, marks := []any{tenantOf(ctx)}, []string{}
	for _, x := range list {
		args = append(args, x.ID)
		marks = append(marks, c.db.Dialect().Placeholder(len(args)))
	}
	err := c.scan(ctx, `SELECT customer_id, id, name, title, email, phone FROM customers_contacts WHERE tenant_id = $1 AND customer_id IN (`+strings.Join(marks, ", ")+`) ORDER BY created_ms, id`, args, func(rows *sql.Rows) error {
		var id string
		var p Contact
		err := rows.Scan(&id, &p.ID, &p.Name, &p.Title, &p.Email, &p.Phone)
		if _, ok := out[id]; !ok {
			out[id] = p
		}
		return err
	})
	return out, err
}
