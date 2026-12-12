package crm_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/iszla/tegel/kits/crm/internal/crm"
	"github.com/iszla/tegel/kits/crm/internal/customers"
	"github.com/iszla/tegel/kits/crm/internal/workspace"
	"github.com/iszla/tegel/modules/automations"
	"github.com/iszla/tegel/modules/inbox"
	"github.com/iszla/tegel/modules/tenant"
)

type params = map[string]string

func do(action string, p params) automations.Action {
	return automations.Action{Type: action, Params: p}
}

func when(field string, op automations.Op, value string) []automations.Condition {
	return []automations.Condition{{Field: field, Op: op, Value: value}}
}

// rule saves an automation in a as the owner, named after its event.
func (e *env) rule(event string, conditions []automations.Condition, actions ...automations.Action) {
	e.t.Helper()
	e.waits(0, event, conditions, actions...)
}

func (e *env) waits(wait time.Duration, event string, conditions []automations.Condition, actions ...automations.Action) {
	e.t.Helper()
	_, err := e.ws.SaveRule(as(a, "olle"), automations.Rule{Name: event, Event: event, Enabled: true, Wait: wait, Conditions: conditions, Actions: actions})
	must(e.t, err)
}

// log waits until a company's automations are at rest, and returns what the
// runs came to since the last time, sorted.
func (e *env) log(company string) string {
	e.t.Helper()
	ctx := tenant.With(context.Background(), company)
	var all []automations.Run
	eventually(e.t, "the automations", func() bool {
		waiting, err := e.au.Runs(ctx, automations.RunFilter{Status: automations.Waiting})
		must(e.t, err)
		all, err = e.au.Runs(ctx, automations.RunFilter{})
		must(e.t, err)
		return len(waiting) == 0
	})
	var out []string
	for _, r := range all {
		if !e.seen[r.ID] {
			e.seen[r.ID] = true
			out = append(out, strings.TrimSpace(r.RuleName+" "+string(r.Status)+" "+r.Reason+" "+r.Message))
		}
	}
	slices.Sort(out)
	return strings.Join(out, " | ")
}

func (e *env) expect(company, want string) {
	e.t.Helper()
	if got := e.log(company); got != want {
		e.t.Fatalf("automations:\n%s\nwant\n%s", got, want)
	}
}

func (e *env) inboxOf(ctx context.Context) string {
	e.t.Helper()
	page, err := e.ib.List(ctx, inbox.ListOptions{})
	must(e.t, err)
	var out []string
	for _, n := range page.Entries {
		out = append(out, n.Item.Title)
	}
	slices.Sort(out)
	return strings.Join(out, " | ")
}

// automate goes through every event and action; also run on Postgres.
func (e *env) automate() {
	t, anna := e.t, as(a, "anna")
	st := e.stages(anna)
	ctx := as(a, "olle")
	templates, err := e.c.Templates(ctx)
	must(t, err)

	e.rule("customer.created", nil, do("crm.email", params{"template": templates[0].ID}))
	e.rule("deal.created", when("tags", automations.Is, "vip"), do("crm.owner", params{"who": "anna"}), do("crm.move", params{"stage": st[1]}))
	e.rule("deal.moved", when("stage", automations.Is, st[2]), do("crm.followup", params{"what": "Call {customer} about {name}, {value}", "who": "{owner}", "days": "1"}))
	e.rule("deal.won", when("value", automations.Over, "10000000"), do("workspace.notify", params{"who": "{owner}", "message": "{name}: {status}, {value}"}), do("customer.tag", params{"tag": "Large customer"}))
	e.rule("deal.lost", nil, do("crm.note", params{"text": "{owner} lost {name} ({stage})"}))
	e.rule("deal.reopened", when("customer", automations.Contains, "acm"), do("crm.note", params{"text": "Back in {stage}"}))
	e.rule("followup.created", when("deal", automations.Is, "Windows"), do("crm.note", params{"text": "{person} will: {what}"}))
	e.rule("followup.done", nil, do("crm.move", params{"stage": st[3]}))
	e.rule("followup.due", nil, do("crm.followup", params{"what": "Again: {what}", "who": "{person}", "days": "7"}))

	// A new customer gets an email in their language, unless there is
	// nowhere to send it.
	acme, err := e.cust.Create(anna, customers.Customer{Kind: customers.KindCompany, Name: "Acme", Language: "sv", Tags: []string{"vip"}, Contacts: []customers.Contact{{Name: "No Mail"}, {Name: "Ali", Email: "ali@acme.example"}}})
	must(t, err)
	e.expect(a, "customer.created done")
	eventually(t, "the email", func() bool { return len(e.mail.Messages()) == 1 })
	if m := e.mail.Messages()[0]; m.To[0].Email != "ali@acme.example" || m.Subject != "Tack för mötet" || !strings.HasPrefix(m.Text, "Hej Ali!") || !strings.HasSuffix(m.Text, "Olle") {
		t.Fatalf("%+v", m)
	}
	beta := e.customer(anna, "Beta")
	e.expect(a, "customer.created failed refused The customer has no email address.")
	_, err = e.cust.Create(anna, customers.Customer{Kind: customers.KindCompany, Name: "Info", Email: "info@info.example"})
	must(t, err)
	e.expect(a, "customer.created done")
	eventually(t, "the second email", func() bool { return len(e.mail.Messages()) == 2 })
	if m := e.mail.Messages()[1]; !strings.HasPrefix(m.Text, "Hello,") || m.Subject != "Thanks for the meeting" {
		t.Fatalf("%+v", m)
	}

	// Deals.
	deal := e.deal(ctx, crm.Deal{Customer: acme, Name: "Windows", Value: 150_000_00})
	e.expect(a, "deal.created done")
	if d := e.get(ctx, deal); d.Owner != "anna" || d.Stage != st[1] {
		t.Fatalf("%+v", d)
	}
	must(t, e.c.Move(ctx, deal, crm.Open, st[2], ""))
	e.expect(a, "deal.moved done | followup.created done")
	d := e.get(ctx, deal)
	if d.Next == nil || d.Next.What != "Call Acme about Windows, SEK 150,000.00" || d.Next.Person != "anna" || d.Next.Due != "2026-12-11" {
		t.Fatalf("%+v", d.Next)
	}
	must(t, e.c.Move(ctx, deal, crm.Lost, "", "price"))
	e.expect(a, "deal.lost done")
	must(t, e.c.Move(ctx, deal, crm.Open, st[0], ""))
	e.expect(a, "deal.reopened done")
	must(t, e.c.SetDone(ctx, d.Next.ID, true))
	e.expect(a, "followup.done done")
	must(t, e.c.Move(ctx, deal, crm.Won, "", ""))
	e.expect(a, "deal.won done")
	if s := e.inboxOf(anna); !strings.Contains(s, "Windows: Won, SEK\u00a0150,000.00") {
		t.Fatal(s)
	}
	if x, err := e.cust.Get(ctx, acme); err != nil || !slices.Contains(x.Tags, "large customer") {
		t.Fatalf("%+v %v", x, err)
	}
	entries, _, err := e.c.Entries(ctx, crm.Timeline{Deal: deal, Limit: 50})
	must(t, err)
	var notes, moved []string
	for _, x := range entries {
		if x.Kind == crm.Note {
			notes = append(notes, x.Data["automation"]+"> "+x.Text)
		}
		if x.Data["what"] == "stage" {
			moved = append(moved, x.Data["automation"]+">"+x.Data["to"])
		}
	}
	if got, want := strings.Join(notes, " | "), "deal.reopened> Back in Enquiry | deal.lost> Anna lost Windows () | followup.created> Anna will: Call Acme about Windows, SEK 150,000.00"; got != want {
		t.Fatalf("%s\n%s", got, want)
	}
	if got, want := strings.Join(moved, " | "), "followup.done>Negotiation | >Quote sent | deal.created>Meeting booked"; got != want {
		t.Fatalf("%s\n%s", got, want)
	}

	// Follow-ups: one that isn't about a deal can't move one.
	f := e.followUp(ctx, crm.FollowUp{Customer: beta, What: "Ring", Due: "2026-12-10", Person: "anna"})
	must(t, e.c.Remind(tenant.With(context.Background(), "")))
	e.expect(a, "followup.due done")
	must(t, e.c.SetDone(ctx, f, true))
	e.expect(a, "followup.done failed refused The follow-up isn't about a deal.")
	list, err := e.c.FollowUps(ctx, crm.FollowUpFilter{Customer: beta})
	if err != nil || len(list) != 1 || list[0].What != "Again: Ring" || list[0].Due != "2026-12-17" || list[0].Person != "anna" {
		t.Fatalf("%+v %v", list, err)
	}

	// Small deals, and another company's, are left alone.
	small := e.deal(ctx, crm.Deal{Customer: beta, Name: "Small", Value: 100_000_00})
	must(t, e.c.Move(ctx, small, crm.Won, "", ""))
	other := as(b, "olle")
	must(t, e.c.Move(other, e.deal(other, crm.Deal{Customer: e.customer(other, "Acme"), Name: "Big", Value: 900_000_00}), crm.Won, "", ""))
	e.expect(a, "")
	e.expect(b, "")
}

func TestAutomations(t *testing.T) { start(t).automate() }

// A rule that waits in a stage doesn't go on when the deal has been won
// since, though the deal remembers the stage.
func TestWonWhileWaiting(t *testing.T) {
	e := start(t)
	ctx := as(a, "olle")
	st := e.stages(ctx)
	e.waits(500*time.Millisecond, "deal.moved", when("stage", automations.Is, st[2]), do("crm.note", params{"text": "Still there"}))
	stays, won := e.deal(ctx, crm.Deal{Customer: e.customer(ctx, "Acme"), Name: "Stays"}), e.deal(ctx, crm.Deal{Customer: e.customer(ctx, "Beta"), Name: "Won"})
	for _, id := range []string{stays, won} {
		must(t, e.c.Move(ctx, id, crm.Open, st[2], ""))
	}
	must(t, e.c.Move(ctx, won, crm.Won, "", ""))
	e.expect(a, "deal.moved done | deal.moved skipped conditions")
	if s := e.story(ctx, crm.Timeline{Deal: stays, Written: true}); s != "note:Still there" {
		t.Fatal(s)
	}
}

// A rule can do no more than whoever made it.
func TestRulesKeepTheirOwnersRights(t *testing.T) {
	e := start(t)
	olle := as(a, "olle")
	e.rule("deal.created", nil, do("crm.note", params{"text": "x"}))
	must(t, e.ws.SetMember(olle, "anna", workspace.Owner))
	must(t, e.ws.SetMember(as(a, "anna"), "olle", workspace.Accountant))
	deal := e.deal(as(a, "anna"), crm.Deal{Customer: e.customer(as(a, "anna"), "Acme"), Name: "D"})
	if got := e.log(a); strings.Contains(got, "done") {
		t.Fatal(got)
	}
	if s := e.story(as(a, "anna"), crm.Timeline{Deal: deal, Written: true}); s != "" {
		t.Fatal(s)
	}
}
