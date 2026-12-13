package crm

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/tenant"

	"github.com/iszla/tegel/kits/crm/internal/customers"
	"github.com/iszla/tegel/kits/crm/internal/workspace"
)

// Sample data, for trying the CRM and for showing it: a made-up window
// maker's year, with dates relative to now. Delete this file and the command
// in New when you don't need it.

func (c *CRM) command(ctx context.Context, out io.Writer, args []string) error {
	if len(args) == 0 || len(args) > 2 || args[0] != "sample" {
		return errors.New("usage: crm sample [<tenant>]")
	}
	id := c.ws.Tenants.All()[0]
	if len(args) == 2 {
		id = args[1]
		if !slices.Contains(c.ws.Tenants.All(), id) {
			return fmt.Errorf("no tenant %q", id)
		}
	}
	n, err := c.Sample(tenant.With(ctx, id))
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "added %d made-up customers with deals and follow-ups\n", n)
	return err
}

// Sample fills ctx's company with made-up customers, deals and follow-ups,
// in its language, and returns how many customers it added. It needs an
// owner, and a company without customers.
func (c *CRM) Sample(ctx context.Context) (int, error) {
	grants, err := c.ws.Authz.Grants(ctx, authz.GrantFilter{Role: authz.Owner})
	if err != nil {
		return 0, err
	}
	var owner string
	for _, g := range grants {
		if user, ok := strings.CutPrefix(g.Subject, "user:"); ok && g.Scope == authz.All {
			owner = cmp.Or(owner, user)
		}
	}
	if owner == "" {
		return 0, errors.New("the company has no owner yet: sign in at /app first, as a user with the role admin")
	}
	ctx = auth.WithPrincipal(ctx, &auth.Principal{Subject: owner})
	if _, n, err := c.cust.List(ctx, customers.Filter{}); err != nil {
		return 0, err
	} else if n > 0 {
		return 0, errors.New("the company has customers already; sample data is only for an empty one")
	}
	members, err := c.ws.Members(ctx)
	if err != nil {
		return 0, err
	}
	// The clock is the sample's own, so that a running service keeps the time.
	s := &sample{people: []string{owner}, now: c.now().In(c.zone), c: &CRM{
		ws: c.ws, cust: c.cust, db: c.db, mail: c.mail, files: c.files, hooks: c.hooks,
		live: c.live, inbox: c.inbox, log: c.log, cfg: c.cfg, zone: c.zone,
	}}
	s.c.now = func() time.Time { return s.at }
	s.at = s.now
	for _, m := range members {
		if m.Role == workspace.Staff {
			s.people = append(s.people, m.ID)
		}
	}
	texts, err := c.companyTexts(ctx)
	if err != nil {
		return 0, err
	}
	s.swedish = texts.Lang() == "sv"
	if s.stages, err = s.c.Stages(ctx); err != nil {
		return 0, err
	}
	return len(sampleCustomers()), s.write(ctx)
}

type sample struct {
	c       *CRM
	now, at time.Time
	people  []string // user ids; the first is an owner
	stages  []Stage
	swedish bool
	ids     []string // of the customers
}

// text is in the two languages the kit has.
type text struct{ en, sv string }

func (s *sample) t(x text) string {
	if s.swedish {
		return x.sv
	}
	return x.en
}

func (s *sample) person(i int) string { return s.people[i%len(s.people)] }

func (s *sample) as(ctx context.Context, i int) context.Context {
	return auth.WithPrincipal(ctx, &auth.Principal{Subject: s.person(i)})
}

// ago is a time during a working day, days ago.
func (s *sample) ago(days, hour int) time.Time {
	t := time.Date(s.now.Year(), s.now.Month(), s.now.Day()-days, hour, (days*17+hour*7)%60, 0, 0, s.now.Location())
	if t.After(s.now) {
		return s.now
	}
	return t
}

func (s *sample) day(in int) string { return s.now.AddDate(0, 0, in).Format(time.DateOnly) }

func (s *sample) stage(i int) string { return s.stages[min(i, len(s.stages)-1)].ID }

type sampleCustomer struct {
	name, city, contact string
	title               text
	tag                 text
}

func sampleCustomers() []sampleCustomer {
	return []sampleCustomer{
		{"Brf Tallbacken", "Uppsala", "Karin Holm", text{"Chair", "Ordförande"}, text{"housing association", "bostadsrättsförening"}},
		{"Åkerlunds Bygg AB", "Enköping", "Per Åkerlund", text{"Site manager", "Platschef"}, text{"builder", "byggföretag"}},
		{"Eva Sandström", "Knivsta", "", text{}, text{}},
		{"Hotell Gästis", "Sala", "Lena Berg", text{"Manager", "Hotellchef"}, text{"hotel", "hotell"}},
		{"Kyrkbyns förskola", "Uppsala", "Ali Demir", text{"Head", "Rektor"}, text{"school", "skola"}},
		{"Brf Strandängen", "Västerås", "Mikael Ström", text{"Treasurer", "Kassör"}, text{"housing association", "bostadsrättsförening"}},
		{"Norrby Fastigheter AB", "Uppsala", "Sofia Norrby", text{"Property manager", "Förvaltare"}, text{"landlord", "hyresvärd"}},
		{"Johan Wallin", "Östhammar", "", text{}, text{}},
		{"Café Hörnan", "Enköping", "Mira Aziz", text{"Owner", "Ägare"}, text{}},
		{"Fyrisskolan", "Uppsala", "Bengt Olsson", text{"Caretaker", "Vaktmästare"}, text{"school", "skola"}},
		{"Lundgrens Snickeri", "Heby", "Ida Lundgren", text{"Owner", "Ägare"}, text{"builder", "byggföretag"}},
		{"Brf Kvarnen", "Sala", "Anna-Lisa Frost", text{"Chair", "Ordförande"}, text{"housing association", "bostadsrättsförening"}},
	}
}

type sampleDeal struct {
	name  text
	value int64 // whole kronor
}

func sampleWork() []sampleDeal {
	return []sampleDeal{
		{text{"Windows, building A and B", "Fönster, hus A och B"}, 412_000},
		{text{"Entrance doors", "Entrépartier"}, 86_500},
		{text{"Patio door", "Altandörr"}, 24_900},
		{text{"22 new windows", "Byte av 22 fönster"}, 198_000},
		{text{"Roof windows in the dining hall", "Takfönster i matsalen"}, 54_000},
		{text{"Garage doors", "Garageportar"}, 71_000},
		{text{"Interior doors", "Innerdörrar"}, 39_000},
		{text{"Soundproof windows facing the street", "Ljudisolerade fönster mot gatan"}, 145_000},
		{text{"Glazed balconies", "Inglasade balkonger"}, 320_000},
		{text{"Painting and new seals", "Målning och nya tätningslister"}, 32_500},
		{text{"Shop window", "Skyltfönster"}, 28_000},
	}
}

type sampleNote struct {
	kind string
	text text
}

func sampleNotes() []sampleNote {
	return []sampleNote{
		{Call, text{"Wants triple glazing in the bedrooms. Will discuss it at home and with the neighbours.", "Vill ha treglas i sovrummen. Ska prata med grannarna först."}},
		{Meeting, text{"Measured everything. The frames on the north side are rotten, the rest can be kept.", "Mätte allt. Karmarna på norrsidan är ruttna, resten går att behålla."}},
		{Note, text{"They want white frames, and the work done outside of holidays.", "De vill ha vita karmar, och att arbetet görs efter semestern."}},
		{Call, text{"Has received two other quotes. Ours is the only one with installation included.", "Har fått två andra offerter. Vår är den enda med montering."}},
		{Email, text{"The quote\n\nHello! Here is the quote we talked about. It is valid for 30 days.", "Offerten\n\nHej! Här kommer offerten vi pratade om. Den gäller i 30 dagar."}},
		{Note, text{"Parking is behind the house. Ring the bell to the left.", "Parkering finns bakom huset. Ring på den vänstra klockan."}},
		{Meeting, text{"Showed samples. They liked the wooden ones with aluminium outside.", "Visade prover. De gillade trä med aluminium på utsidan."}},
	}
}

func (s *sample) write(ctx context.Context) error {
	for i, x := range sampleCustomers() {
		c := customers.Customer{Kind: "company", Name: x.name, City: x.city, Owner: s.person(i), Created: s.ago(380-i*3, 9)}
		// Numbers set aside for fiction, so nobody is called by mistake.
		phone, email := fmt.Sprintf("070-174 06 %02d", 10+i), fmt.Sprintf("kund%d@example.com", i+1)
		if x.contact == "" {
			c.Kind, c.Phone, c.Email = "person", phone, email
		} else {
			c.Contacts = []customers.Contact{{Name: x.contact, Title: s.t(x.title), Email: email, Phone: phone}}
		}
		if tag := s.t(x.tag); tag != "" {
			c.Tags = []string{tag}
		}
		id, err := s.c.cust.Create(s.as(ctx, i), c)
		if err != nil {
			return err
		}
		s.ids = append(s.ids, id)
	}
	// One decided deal every eleven days for a year: two won for each lost.
	lost := reasons()
	for i := 33; i >= 0; i-- {
		end := 1 + i*11
		id, err := s.deal(ctx, i, end+18+i%4*9, len(s.stages)-1, end, s.day(-end+i%9-4))
		if err != nil {
			return err
		}
		s.at = s.ago(end, 15)
		status, reason := Won, ""
		if i%3 == 1 {
			status, reason = Lost, lost[i/3%len(lost)]
		}
		if err := s.c.Move(s.as(ctx, i), id, status, "", reason); err != nil {
			return err
		}
	}
	// And those that are open now.
	for i, d := range []struct {
		started, stage, closes int
		todo                   []todo
	}{
		{34, 3, -2, []todo{{text{"Send the contract", "Skicka avtalet"}, 0}}},
		{29, 2, 12, []todo{{text{"Call about the quote", "Ring om offerten"}, -1}, {text{"Book a time to measure", "Boka mätning"}, 6}}},
		{26, 3, 8, []todo{{text{"Agree on a start date", "Bestäm startdatum"}, 3}}},
		{21, 2, 24, []todo{{text{"Send new samples", "Skicka nya prover"}, 2}}},
		{17, 1, 33, []todo{{text{"Bring samples to the meeting", "Ta med prover till mötet"}, 4}}},
		{12, 1, 41, nil},
		{8, 0, 60, []todo{{text{"Call back", "Ring upp"}, 0}}},
		{5, 0, 75, nil},
		{2, 0, 0, nil},
	} {
		closes := ""
		if d.closes != 0 {
			closes = s.day(d.closes)
		}
		id, err := s.deal(ctx, i+4, d.started, d.stage, 1, closes)
		if err != nil {
			return err
		}
		for n, x := range d.todo {
			s.at = s.ago(1, 11+n)
			if _, err := s.c.PutFollowUp(s.as(ctx, i+4), FollowUp{Deal: id, What: s.t(x.what), Due: s.day(x.due), Person: s.person(i + 4)}); err != nil {
				return err
			}
		}
	}
	s.at = s.ago(1, 14)
	_, err := s.c.PutFollowUp(ctx, FollowUp{Customer: s.ids[2], What: s.t(text{"Ask about the patio in the spring", "Fråga om altanen i vår"}), Due: s.day(90)})
	return err
}

type todo struct {
	what text
	due  int
}

// deal adds a deal from started days ago that has come as far as stage by
// end days ago, with what was said on the way.
func (s *sample) deal(ctx context.Context, i, started, stage, end int, closes string) (string, error) {
	ctx = s.as(ctx, i)
	works, notes := sampleWork(), sampleNotes()
	work, customer := works[(i*7+3)%len(works)], s.ids[(i*5+1)%len(s.ids)]
	s.at = s.ago(started, 9)
	id, err := s.c.CreateDeal(ctx, Deal{Customer: customer, Name: s.t(work.name), Value: work.value * 100, Currency: "SEK", Closes: closes, Stage: s.stage(0)})
	if err != nil {
		return "", err
	}
	step := max((started-end)/(stage+1), 1)
	for n := range stage + 1 {
		s.at = s.ago(max(started-n*step, end), 10+n)
		if n > 0 {
			if err := s.c.Move(ctx, id, Open, s.stage(n), ""); err != nil {
				return "", err
			}
		}
		note := notes[(i+n)%len(notes)]
		e := Entry{ID: newID("ent_"), Customer: customer, Deal: id, Kind: note.kind, Text: s.t(note.text), Author: workspace.UserID(ctx), At: s.at.Add(20 * time.Minute)}
		if e.At.After(s.now) {
			e.At = s.now
		}
		if e.Kind == Email { // written down, never sent
			var subject string
			subject, e.Text, _ = strings.Cut(e.Text, "\n\n")
			e.Data = map[string]string{"to": fmt.Sprintf("kund%d@example.com", (i*5+1)%len(s.ids)+1), "subject": subject}
		}
		if err := s.c.db.Tx(ctx, func(tx *sql.Tx) error { return s.c.insertEntry(ctx, tx, e) }); err != nil {
			return "", err
		}
	}
	return id, nil
}
