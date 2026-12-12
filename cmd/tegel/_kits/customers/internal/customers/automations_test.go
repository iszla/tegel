package customers_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/iszla/tegel/kits/customers/internal/customers"
	"github.com/iszla/tegel/modules/automations"
	"github.com/iszla/tegel/modules/tenant"
)

// rule makes an automation that tags customers.
func (e *env) rule(ctx context.Context, event, tag string, conditions ...automations.Condition) automations.Rule {
	e.t.Helper()
	r, err := e.ws.SaveRule(ctx, automations.Rule{Name: "Tag " + tag, Event: event, Enabled: true, Conditions: conditions, Actions: []automations.Action{{Type: "customer.tag", Params: map[string]string{"tag": tag}}}})
	must(e.t, err)
	return r
}

// runs waits until a company's automations are at rest, and returns their
// log, the latest first.
func (e *env) runs(company string) []automations.Run {
	e.t.Helper()
	ctx := tenant.With(context.Background(), company)
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		waiting, err := e.au.Runs(ctx, automations.RunFilter{Status: automations.Waiting})
		must(e.t, err)
		if len(waiting) == 0 {
			all, err := e.au.Runs(ctx, automations.RunFilter{})
			must(e.t, err)
			return all
		}
	}
	e.t.Fatal("still waiting")
	return nil
}

// automate uses a company of its own rules, and removes them again.
func (e *env) automate() {
	t, olle := e.t, as(a, "olle")
	rules := []automations.Rule{
		e.rule(olle, "customer.created", "{city}, {name}"), // a comma: refused
		e.rule(olle, "customer.created", "{kind} of {owner}", automations.Condition{Field: "tags", Op: automations.Is, Value: "VIP"}, automations.Condition{Field: "owner", Op: automations.Is, Value: "anna"}),
		e.rule(olle, "customer.imported", "Imported {tags}", automations.Condition{Field: "kind", Op: automations.Is, Value: customers.KindCompany}),
	}
	id := e.add(as(a, "anna"), customers.Customer{Name: "Åsens Bageri", City: "Uppsala", Owner: "anna", Tags: []string{"vip"}})
	var got []string
	for _, r := range e.runs(a) {
		got = append(got, string(r.Status)+" "+r.Message)
	}
	slices.Sort(got)
	if want := []string{"done ", "failed A tag is at most 40 characters, without commas."}; !slices.Equal(got, want) {
		t.Fatalf("%q", got)
	}
	if x := e.get(olle, id); !slices.Equal(x.Tags, []string{"company of anna", "vip"}) || x.Owner != "anna" {
		t.Fatalf("%+v", x)
	}

	// An import has its own event, so nobody is welcomed by the hundred.
	_, err := e.c.Import(olle, customers.Import{File: "Name;Type;Tags\nKalle;person;\nBrf Linden;company;new\n", To: []string{"name", "kind", "tags"}})
	must(t, err)
	if n := len(e.runs(a)); n != 3 {
		t.Fatalf("%d runs", n)
	}
	list, _, err := e.c.List(olle, customers.Filter{Tag: "imported new"})
	if must(t, err); len(list) != 1 || list[0].Name != "Brf Linden" {
		t.Fatalf("%+v", list)
	}
	if n := len(e.runs(b)); n != 0 {
		t.Fatal("another company's rules ran")
	}

	for _, r := range rules {
		must(t, e.ws.DeleteRule(olle, r.ID))
	}
	all, _, err := e.c.List(olle, customers.Filter{})
	must(t, err)
	for _, x := range all {
		must(t, e.c.Erase(olle, x.ID, ""))
	}
}

// A tag isn't lost, nor in the way, when several things change a customer.
func TestTag(t *testing.T) {
	e := start(t)
	anna := as(a, "anna")
	id := e.add(anna, customers.Customer{Name: "Acme"})
	done := make(chan error)
	for _, tag := range []string{"One", "two", "one"} {
		go func() { done <- e.c.Tag(anna, id, tag) }()
	}
	for range 3 {
		must(t, <-done)
	}
	if got := strings.Join(e.get(anna, id).Tags, " "); got != "one two" {
		t.Fatal(got)
	}
	if err := e.c.Tag(as(a, "elin"), id, "x"); err == nil {
		t.Fatal("the accountant can't change customers")
	}
}
