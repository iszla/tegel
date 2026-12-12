package crm

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/iszla/tegel/kits/crm/internal/customers"
	"github.com/iszla/tegel/kits/crm/internal/workspace"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/automations"
	"github.com/iszla/tegel/modules/i18n"
)

// Ids of the automations' records: deals and follow-ups.
const (
	subjectDeal     = "deal"
	subjectFollowUp = "followup"
)

// ruleEvents are what rules can wait for, of all the webhooks are told.
// followup.due is raised by Remind.
func ruleEvents() []automations.EventType {
	event := func(id, subject string) automations.EventType {
		return automations.EventType{ID: id, Label: "crm.event_" + strings.ReplaceAll(id, ".", "_"), Subject: subject, Perm: PermView}
	}
	return []automations.EventType{
		event("deal.created", subjectDeal), event("deal.moved", subjectDeal), event("deal.won", subjectDeal), event("deal.lost", subjectDeal), event("deal.reopened", subjectDeal),
		event("followup.created", subjectFollowUp), event("followup.due", subjectFollowUp), event("followup.done", subjectFollowUp),
	}
}

func (c *CRM) wireAutomations() {
	person := func(id, label, ref string) automations.Field {
		return automations.Field{ID: id, Label: label, Ref: ref, Kind: automations.Person}
	}
	text := func(id, label string) automations.Field {
		return automations.Field{ID: id, Label: label, Kind: automations.Text}
	}
	who := person("who", "crm.param_who", "")
	who.Required = true
	choice := func(id, label string, options func(context.Context) ([]automations.Item, error)) automations.Field {
		return automations.Field{ID: id, Label: label, Kind: automations.Choice, Options: options, Required: true}
	}
	required := func(id, label string, long bool) automations.Field {
		return automations.Field{ID: id, Label: label, Kind: automations.Text, Required: true, Long: long}
	}
	customer, deal := []string{customers.Subject}, []string{subjectDeal}
	c.ws.Automate(workspace.Automation{
		Subjects: []automations.Subject{
			{ID: subjectDeal, Label: "crm.subject_deal", About: customer, Load: c.loadDeal, Fields: []automations.Field{
				text("name", "crm.field_deal"), text("customer", "crm.field_customer"),
				{ID: "stage", Label: "crm.field_stage", Kind: automations.Choice, Options: c.stageItems},
				{ID: "status", Label: "crm.field_status", Kind: automations.Choice, Options: c.statusItems},
				{ID: "value", Label: "crm.field_value", Kind: automations.Money},
				person("owner", "crm.field_owner", "crm.ref_owner"), text("tags", "crm.field_tags"),
			}},
			{ID: subjectFollowUp, Label: "crm.subject_followup", About: []string{customers.Subject, subjectDeal}, Load: c.loadFollowUp, Fields: []automations.Field{
				text("what", "crm.field_what"), text("customer", "crm.field_customer"), text("deal", "crm.field_deal"),
				person("person", "crm.param_who", "crm.ref_person"), text("tags", "crm.field_tags"),
			}},
		},
		Events: ruleEvents(),
		Actions: []automations.ActionType{
			{ID: "crm.followup", Label: "crm.action_followup", Subjects: customer, Run: c.autoFollowUp, Params: []automations.Field{
				required("what", "crm.field_what", false), who, choice("days", "crm.param_days", c.dayItems),
			}},
			{ID: "crm.email", Label: "crm.action_email", Subjects: customer, Run: c.autoEmail, Params: []automations.Field{choice("template", "crm.param_template", c.templateItems)}},
			{ID: "crm.note", Label: "crm.action_note", Subjects: customer, Run: c.autoNote, Params: []automations.Field{required("text", "crm.param_text", true)}},
			{ID: "crm.move", Label: "crm.action_move", Subjects: deal, Run: c.autoMove, Params: []automations.Field{choice("stage", "crm.field_stage", c.stageItems)}},
			{ID: "crm.owner", Label: "crm.action_owner", Subjects: deal, Run: c.autoOwner, Params: []automations.Field{who}},
		},
		Records: map[string]func(context.Context, []string) (map[string]workspace.Hit, error){subjectDeal: c.dealHits, subjectFollowUp: c.followUpHits},
		Ideas:   c.ideas(),
	})
}

// ideas are automations to start from.
func (c *CRM) ideas() []workspace.Idea {
	followUp := func(t *i18n.Printer, text string) []automations.Action {
		return []automations.Action{{Type: "crm.followup", Params: map[string]string{"what": t.T(text), "who": "{owner}", "days": "0"}}}
	}
	const day = 24 * time.Hour
	return []workspace.Idea{
		{Name: "crm.idea_quote", About: "crm.idea_quote_about", Rule: func(ctx context.Context, t *i18n.Printer) (automations.Rule, error) {
			// The stage may have another name, and then it is chosen by hand.
			company, err := c.companyTexts(ctx)
			if err != nil {
				return automations.Rule{}, err
			}
			stages, err := c.stageItems(ctx)
			if err != nil {
				return automations.Rule{}, err
			}
			quote := ""
			for _, s := range stages {
				if s.Name == company.T("crm.stage_quote") {
					quote = s.ID
				}
			}
			return automations.Rule{Event: "deal.moved", Conditions: []automations.Condition{{Field: "stage", Op: automations.Is, Value: quote}}, Wait: 7 * day, Actions: followUp(t, "crm.idea_quote_what")}, nil
		}},
		{Name: "crm.idea_welcome", About: "crm.idea_welcome_about", Rule: func(context.Context, *i18n.Printer) (automations.Rule, error) {
			return automations.Rule{Event: "customer.created", Wait: time.Hour, Actions: []automations.Action{{Type: "crm.email", Params: map[string]string{"template": ""}}}}, nil
		}},
		{Name: "crm.idea_large", About: "crm.idea_large_about", Rule: func(ctx context.Context, t *i18n.Printer) (automations.Rule, error) {
			return automations.Rule{
				Event: "deal.won", Conditions: []automations.Condition{{Field: "value", Op: automations.Over, Value: "10000000"}},
				Actions: []automations.Action{{Type: "workspace.notify", Params: map[string]string{"who": workspace.UserID(ctx), "message": t.T("crm.idea_large_message")}}},
			}, nil
		}},
		{Name: "crm.idea_lost", About: "crm.idea_lost_about", Rule: func(_ context.Context, t *i18n.Printer) (automations.Rule, error) {
			return automations.Rule{Event: "deal.lost", Conditions: []automations.Condition{{Field: "status", Op: automations.Is, Value: Lost}}, Wait: 180 * day, Actions: followUp(t, "crm.idea_lost_what")}, nil
		}},
	}
}

func (c *CRM) stageItems(ctx context.Context) ([]automations.Item, error) {
	list, err := c.Stages(ctx)
	out := make([]automations.Item, len(list))
	for i, s := range list {
		out[i] = automations.Item{ID: s.ID, Name: s.Name}
	}
	return out, err
}

func (c *CRM) templateItems(ctx context.Context) ([]automations.Item, error) {
	list, err := c.Templates(ctx)
	out := make([]automations.Item, len(list))
	for i, t := range list {
		out[i] = automations.Item{ID: t.ID, Name: t.Name}
	}
	return out, err
}

// items are choices whose names are texts.
func (c *CRM) items(ctx context.Context, prefix string, ids ...string) []automations.Item {
	t := c.ws.Texts.For(ctx)
	out := make([]automations.Item, len(ids))
	for i, id := range ids {
		out[i] = automations.Item{ID: id, Name: t.T(prefix + id)}
	}
	return out
}

func (c *CRM) statusItems(ctx context.Context) ([]automations.Item, error) {
	return c.items(ctx, "crm.status_", Open, Won, Lost), nil
}

func (c *CRM) dayItems(ctx context.Context) ([]automations.Item, error) {
	return c.items(ctx, "crm.days_", "0", "1", "7"), nil
}

// dealValues are what rules compare. A decided deal is in no stage, so a
// rule that waits in one doesn't go on after the deal is won.
func dealValues(d Deal, x customers.Customer) automations.Values {
	v := automations.Values{"name": d.Name, "customer": x.Name, "customer_id": x.ID, "stage": d.Stage, "status": d.Status, "value": d.Value, "owner": d.Owner, "tags": x.Tags}
	if d.Status != Open {
		v["stage"] = ""
	}
	return v
}

func followUpValues(f FollowUp, deal string, x customers.Customer) automations.Values {
	return automations.Values{"what": f.What, "customer": x.Name, "customer_id": x.ID, "deal": deal, "deal_id": f.Deal, "person": f.Person, "tags": x.Tags}
}

// loadDeal is a deal's values as a text shows them.
func (c *CRM) loadDeal(ctx context.Context, id string) (automations.Values, error) {
	if err := c.may(ctx, PermView); err != nil {
		return nil, err
	}
	d, err := c.deal(ctx, c.db, id)
	if err != nil {
		return nil, err
	}
	x, err := c.cust.Get(ctx, d.Customer)
	if err != nil {
		return nil, err
	}
	stages, err := c.stages(ctx, c.db)
	if err != nil {
		return nil, err
	}
	v, t := dealValues(d, x), c.ws.Texts.For(ctx)
	if d.Status == Open {
		stage, _ := stageIn(stages, d.Stage)
		v["stage"] = automations.Shown{Value: d.Stage, Text: stage.Name}
	}
	v["status"] = automations.Shown{Value: d.Status, Text: t.T("crm.status_" + d.Status)}
	v["value"] = automations.Shown{Value: d.Value, Text: t.Money(d.Value, d.Currency)}
	return v, c.showPerson(ctx, v, "owner", d.Owner)
}

func (c *CRM) loadFollowUp(ctx context.Context, id string) (automations.Values, error) {
	if err := c.may(ctx, PermView); err != nil {
		return nil, err
	}
	f, err := c.followUp(ctx, c.db, id)
	if err != nil {
		return nil, err
	}
	x, err := c.cust.Get(ctx, f.Customer)
	if err != nil {
		return nil, err
	}
	var d Deal
	if f.Deal != "" {
		if d, err = c.deal(ctx, c.db, f.Deal); err != nil {
			return nil, err
		}
	}
	v := followUpValues(f, d.Name, x)
	return v, c.showPerson(ctx, v, "person", f.Person)
}

func (c *CRM) showPerson(ctx context.Context, v automations.Values, field, id string) error {
	p, err := c.ws.Person(ctx, id)
	v[field] = automations.Shown{Value: id, Text: p.Name}
	return err
}

// raiseDeal tells the automations about a deal, if there are any waiting
// for that.
func (c *CRM) raiseDeal(ctx context.Context, tx *sql.Tx, event string, d Deal) error {
	return c.raise(ctx, tx, event, d.ID, func(ctx context.Context) (automations.Values, error) {
		x, err := c.cust.In(ctx, tx, d.Customer)
		return dealValues(d, x), err
	})
}

func (c *CRM) raiseFollowUp(ctx context.Context, tx *sql.Tx, event string, f FollowUp) error {
	return c.raise(ctx, tx, event, f.ID, func(ctx context.Context) (automations.Values, error) {
		x, err := c.cust.In(ctx, tx, f.Customer)
		if err != nil || f.Deal == "" {
			return followUpValues(f, "", x), err
		}
		d, err := c.deal(ctx, tx, f.Deal)
		return followUpValues(f, d.Name, x), err
	})
}

func (c *CRM) raise(ctx context.Context, tx *sql.Tx, event, record string, fill func(context.Context) (automations.Values, error)) error {
	if !slices.ContainsFunc(ruleEvents(), func(e automations.EventType) bool { return e.ID == event }) {
		return nil
	}
	return c.ws.Raise(ctx, tx, automations.Event{Type: event, Record: record, Scope: authz.All, Fill: fill})
}

func (c *CRM) dealHits(ctx context.Context, ids []string) (map[string]workspace.Hit, error) {
	if err := c.may(ctx, PermView); err != nil {
		return nil, err
	}
	out := map[string]workspace.Hit{}
	in, args := c.in([]any{tenantOf(ctx)}, ids)
	err := c.scan(ctx, c.db, `SELECT id, name FROM crm_deals WHERE tenant_id = $1 AND id IN (`+in+`)`, args, func(rows *sql.Rows) error {
		var id, name string
		err := rows.Scan(&id, &name)
		out[id] = workspace.Hit{Title: name, Path: "deals?deal=" + id}
		return err
	})
	return out, err
}

func (c *CRM) followUpHits(ctx context.Context, ids []string) (map[string]workspace.Hit, error) {
	refs := make([]string, len(ids))
	for i, id := range ids {
		refs[i] = "followup:" + id
	}
	items, err := c.resolveFollowUps(ctx, refs)
	out := map[string]workspace.Hit{}
	for ref, x := range items {
		out[strings.TrimPrefix(ref, "followup:")] = workspace.Hit{Title: x.Title, Detail: x.Text, Path: x.Link}
	}
	return out, err
}

func (c *CRM) autoFollowUp(ctx context.Context, call automations.Call) error {
	days, err := strconv.Atoi(call.Params["days"])
	if err != nil {
		return refuse("crm.date")
	}
	_, err = c.PutFollowUp(ctx, FollowUp{
		Customer: call.ID(customers.Subject), Deal: call.ID(subjectDeal), What: call.Params["what"], Person: call.Params["who"],
		Due: c.now().In(c.zone).AddDate(0, 0, days).Format(time.DateOnly),
	})
	return err
}

func (c *CRM) autoNote(ctx context.Context, call automations.Call) error {
	_, err := c.Write(ctx, Entry{Customer: call.ID(customers.Subject), Deal: call.ID(subjectDeal), Kind: Note, Text: call.Params["text"]})
	return err
}

func (c *CRM) autoMove(ctx context.Context, call automations.Call) error {
	id := call.ID(subjectDeal)
	if id == "" {
		return refuse("crm.no_deal")
	}
	return c.Move(ctx, id, Open, call.Params["stage"], "")
}

func (c *CRM) autoOwner(ctx context.Context, call automations.Call) error {
	id := call.ID(subjectDeal)
	if id == "" {
		return refuse("crm.no_deal")
	}
	for try := 0; ; try++ {
		d, err := c.Deal(ctx, id)
		if err != nil {
			return err
		}
		if d.Owner == call.Params["who"] {
			return nil
		}
		d.Owner = call.Params["who"]
		// Somebody else's change in between isn't in the way of this one.
		if err = c.UpdateDeal(ctx, d); !errors.Is(err, workspace.ErrConflict) || try == 5 {
			return err
		}
	}
}

// autoEmail sends a template to a customer, in their language: to their own
// address, else to the first contact person who has one.
func (c *CRM) autoEmail(ctx context.Context, call automations.Call) error {
	x, err := c.cust.Get(ctx, call.ID(customers.Subject))
	if err != nil {
		return err
	}
	list, err := c.Templates(ctx)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(list, func(t Template) bool { return t.ID == call.Params["template"] })
	if i < 0 {
		return refuse("crm.no_such_template")
	}
	company, err := c.companyTexts(ctx)
	if err != nil {
		return err
	}
	text, ok := list[i].Texts[cmp.Or(x.Language, company.Lang())]
	if !ok || text.Text == "" {
		for _, lang := range append([]string{company.Lang()}, slices.Sorted(maps.Keys(list[i].Texts))...) {
			if text = list[i].Texts[lang]; text.Text != "" {
				break
			}
		}
	}
	l := Letter{Customer: x.ID, Deal: call.ID(subjectDeal), To: x.Email}
	name := ""
	if x.Kind == customers.KindPerson {
		name = x.Name
	}
	if l.To == "" {
		i := slices.IndexFunc(x.Contacts, func(p customers.Contact) bool { return p.Email != "" })
		if i < 0 {
			return refuse("crm.no_address")
		}
		l.To, l.Contact, name = x.Contacts[i].Email, x.Contacts[i].ID, x.Contacts[i].Name
	}
	me, err := c.ws.Person(ctx, workspace.UserID(ctx))
	if err != nil {
		return err
	}
	fill := func(s string) string {
		if name == "" { // "Hello {contact}," becomes "Hello,"
			s = strings.ReplaceAll(s, " {contact}", "")
		}
		return strings.NewReplacer("{contact}", name, "{customer}", x.Name, "{me}", me.Name).Replace(s)
	}
	l.Subject, l.Text = fill(text.Subject), fill(text.Text)
	_, err = c.SendEmail(ctx, l)
	return err
}
