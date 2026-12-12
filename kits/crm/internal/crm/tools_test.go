package crm_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/iszla/tegel/modules/mcp"
	"github.com/iszla/tegel/modules/mcp/mcptest"
)

type args = map[string]any

func (e *env) assistant(user string) *mcptest.Assistant {
	e.t.Helper()
	key, _, err := e.mcp.Issue(as(a, user), mcp.NewKey{Name: "Claude", Writes: true})
	must(e.t, err)
	out, err := mcptest.Connect(e.t.(*testing.T), e.srv, "/"+a, key)
	must(e.t, err)
	return out
}

func TestAssistantFollowsDeals(t *testing.T) {
	e := start(t)
	x := e.customer(as(a, "olle"), "Acme")
	anna := e.assistant("anna")

	type followUp struct {
		ID, What, Due, Person, Done, Customer, Deal string
		Late                                        bool
	}
	type deal struct {
		ID, Name, Customer, Status, Stage, Reason, Closes, Closed, Owner, Currency, URL string

		Value     float64
		Next      *followUp  `json:"next_follow_up"`
		FollowUps []followUp `json:"follow_ups"`
		Timeline  []struct{ Kind, By, Text string }
	}
	type overview struct {
		Currency string
		Stages   []struct {
			Name  string
			Count int
			Value float64
		}
		Months []struct {
			Won      int
			WonValue float64 `json:"won_value"`
		}
		Lost []struct{ Name string } `json:"lost_because"`
	}
	var has overview
	anna.Call("crm_overview", nil, &has)
	if len(has.Stages) < 3 || has.Currency != "SEK" {
		t.Fatalf("%+v", has)
	}
	var d deal
	anna.Call("crm_create_deal", args{"customer": "acme", "name": "Twelve windows", "value": 84000.5, "closes": "2026-12-31"}, &d)
	if d.Customer != "Acme" || d.Value != 84000.5 || d.Stage != has.Stages[0].Name || d.Owner != "Anna" || !strings.HasSuffix(d.URL, "/app/deals?deal="+d.ID) || e.get(as(a, "anna"), d.ID).Value != 8400050 {
		t.Fatalf("%+v", d)
	}
	id := d.ID
	anna.Call("crm_move_deal", args{"id": id, "to": has.Stages[1].Name}, &d)
	if d.Stage != has.Stages[1].Name {
		t.Fatalf("%+v", d)
	}
	d = deal{}
	anna.Call("crm_update_deal", args{"id": id, "value": 90000, "owner": "Olle", "closes": ""}, &d)
	if d.Value != 90000 || d.Owner != "Olle" || d.Closes != "" || d.Name != "Twelve windows" {
		t.Fatalf("%+v", d)
	}

	anna.Call("crm_write", args{"deal": id, "kind": "call", "text": "Wants it before summer."}, nil)
	anna.Call("crm_write", args{"customer": "Acme", "kind": "note", "text": "Has a dog."}, nil)
	var f followUp
	anna.Call("crm_add_follow_up", args{"deal": id, "what": "Send a quote", "due": "2026-12-09"}, &f)
	if !f.Late || f.Person != "Anna" || f.Deal != "Twelve windows" || f.Customer != "Acme" {
		t.Fatalf("%+v", f)
	}
	d = deal{}
	anna.Call("crm_get_deal", args{"id": id}, &d)
	if len(d.FollowUps) != 1 || d.Next == nil || !slices.ContainsFunc(d.Timeline, func(e struct{ Kind, By, Text string }) bool {
		return e.Kind == "call" && e.By == "Anna" && e.Text == "Wants it before summer."
	}) {
		t.Fatalf("%+v", d)
	}
	var line struct{ Entries []struct{ Kind, Text string } }
	anna.Call("crm_timeline", args{"customer": x, "written": true}, &line)
	if len(line.Entries) != 2 {
		t.Fatalf("%+v", line)
	}
	anna.Call("crm_update_follow_up", args{"id": f.ID, "due": "2026-12-11"}, &f)
	anna.Call("crm_update_follow_up", args{"id": f.ID, "done": true}, &f)
	if f.Due != "2026-12-11" || f.Done != "2026-12-10" {
		t.Fatalf("%+v", f)
	}
	var todo []followUp
	anna.Call("crm_follow_ups", args{"person": "me"}, &todo)
	if len(todo) != 0 {
		t.Fatalf("%+v", todo)
	}
	anna.Call("crm_follow_ups", args{"customer": "Acme", "done": true}, &todo)
	if len(todo) != 1 {
		t.Fatalf("%+v", todo)
	}

	anna.Call("crm_move_deal", args{"id": id, "to": "won"}, &d)
	var deals struct {
		Deals []deal
		Total int
	}
	anna.Call("crm_find_deals", args{"status": "won", "customer": "Acme", "owner": "olle", "text": "windows"}, &deals)
	if deals.Total != 1 || deals.Deals[0].Closed != "2026-12-10" {
		t.Fatalf("%+v", deals)
	}
	has = overview{}
	anna.Call("crm_overview", nil, &has)
	if m := has.Months[len(has.Months)-1]; m.Won != 1 || m.WonValue != 90000 {
		t.Fatalf("%+v", has)
	}

	for want, c := range map[string]struct {
		tool string
		in   args
	}{
		has.Stages[0].Name: {"crm_move_deal", args{"id": id, "to": "nowhere"}},
		"Nobody AB":        {"crm_create_deal", args{"customer": "Nobody AB", "name": "x"}},
		"Choose why":       {"crm_move_deal", args{"id": id, "to": "lost"}},
		"not found":        {"crm_get_deal", args{"id": "dl_none"}},
	} {
		if text, err := anna.Try(c.tool, c.in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %s %v", c.tool, text, err)
		}
	}
	// Accountants have nothing to do with deals.
	for _, name := range e.assistant("elin").Tools() {
		if strings.HasPrefix(name, "crm_") {
			t.Errorf("an accountant's assistant has %s", name)
		}
	}
}
