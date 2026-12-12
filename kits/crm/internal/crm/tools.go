package crm

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/iszla/tegel/kits/crm/internal/workspace"
	"github.com/iszla/tegel/modules/mcp"
)

// wireTools gives people's AI assistants the CRM (ADR-0028). They write
// notes and follow-ups, but a person sends email to customers.
func (c *CRM) wireTools() {
	c.ws.ExplainTools(`Tools that start with crm_ follow the business's deals: what it may sell to a customer.
- An open deal is in a stage, on its way to won or lost. crm_overview has the stages.
- A customer's timeline has notes, calls, meetings, emails and files, and what happened to their deals. Write down what came of a call or meeting with crm_write.
- A follow-up is something a member will do about a customer by a day. An open deal without one is easily forgotten.
- You can't send email to customers. Write a suggestion for the person to send.`)
	add := mcp.Tool{Perm: PermEdit, Writes: true}
	read := mcp.Tool{Perm: PermView}
	tool := func(base mcp.Tool, name, title, description string) mcp.Tool {
		base.Name, base.Title, base.Description = name, title, description
		return base
	}
	workspace.AddTool(c.ws, tool(read, "crm_overview", "Deals at a glance", "Returns the stages with how many open deals are in each and their value, what was won and lost the last twelve months and why, and what open deals are expected to bring, in one currency."), c.toolOverview)
	workspace.AddTool(c.ws, tool(read, "crm_find_deals", "Find deals", "Finds deals by words, status, stage, customer, owner or expected date. Open ones come by expected date, others with the latest decided first."), c.toolDeals)
	workspace.AddTool(c.ws, tool(read, "crm_get_deal", "Read a deal", "Returns a deal with its follow-ups and the latest in its timeline."), c.toolDeal)
	workspace.AddTool(c.ws, tool(add, "crm_create_deal", "Add a deal", "Adds an open deal for a customer."), c.toolCreateDeal)
	workspace.AddTool(c.ws, tool(add, "crm_update_deal", "Change a deal", "Changes the fields you give of a deal and leaves the others. Use crm_move_deal for its stage, and when it is won or lost."), c.toolUpdateDeal)
	workspace.AddTool(c.ws, tool(add, "crm_move_deal", "Move a deal", "Puts a deal in a stage, or marks it as won or lost. A lost deal needs a reason."), c.toolMove)
	workspace.AddTool(c.ws, tool(read, "crm_timeline", "Read a timeline", "Returns what was said, sent and done about a customer or a deal, the latest first."), c.toolTimeline)
	workspace.AddTool(c.ws, tool(add, "crm_write", "Write in a timeline", "Adds a note, or what came of a call or a meeting, to a customer's or a deal's timeline."), c.toolWrite)
	workspace.AddTool(c.ws, tool(read, "crm_follow_ups", "Read follow-ups", "Lists what is to be done about customers, by when it is due, or what is done already."), c.toolFollowUps)
	workspace.AddTool(c.ws, tool(add, "crm_add_follow_up", "Add a follow-up", "Adds something for a member to do about a customer or a deal by a day. They are told if it is somebody else."), c.toolAddFollowUp)
	workspace.AddTool(c.ws, tool(add, "crm_update_follow_up", "Change a follow-up", "Marks a follow-up as done or not done, or changes the fields you give."), c.toolUpdateFollowUp)
}

type (
	toolDealDTO struct {
		ID         string           `json:"id"`
		Name       string           `json:"name"`
		Customer   string           `json:"customer"`
		CustomerID string           `json:"customer_id"`
		Value      float64          `json:"value"`
		Currency   string           `json:"currency"`
		Status     string           `json:"status"`
		Stage      string           `json:"stage,omitempty"`
		Reason     string           `json:"reason,omitempty"`
		Closes     string           `json:"closes,omitempty" jsonschema:"when it is expected to be decided"`
		Closed     string           `json:"closed,omitempty"`
		Owner      string           `json:"owner,omitempty"`
		Next       *toolFollowUpDTO `json:"next_follow_up,omitempty"`
		URL        string           `json:"url"`
	}
	toolFollowUpDTO struct {
		ID         string `json:"id"`
		What       string `json:"what"`
		Due        string `json:"due"`
		Late       bool   `json:"late,omitempty"`
		Person     string `json:"person"`
		Done       string `json:"done,omitempty"`
		Customer   string `json:"customer,omitempty"`
		CustomerID string `json:"customer_id,omitempty"`
		Deal       string `json:"deal,omitempty"`
		DealID     string `json:"deal_id,omitempty"`
	}
	toolEntryDTO struct {
		At       string            `json:"at"`
		Kind     string            `json:"kind"`
		By       string            `json:"by,omitempty"`
		Text     string            `json:"text,omitempty"`
		Customer string            `json:"customer,omitempty"`
		Deal     string            `json:"deal,omitempty"`
		Data     map[string]string `json:"data,omitempty"`
		Files    []string          `json:"files,omitempty"`
	}
)

// toolNames are read once per call.
type toolNames struct {
	members []workspace.Member
	stages  []Stage
}

func (c *CRM) toolNames(ctx context.Context) (toolNames, error) {
	members, err := c.ws.Members(ctx)
	if err != nil {
		return toolNames{}, err
	}
	stages, err := c.Stages(ctx)
	return toolNames{members: members, stages: stages}, err
}

func (n toolNames) stage(name string) (Stage, error) {
	return workspace.Pick("stage", name, n.stages, func(s Stage) []string { return []string{s.ID, s.Name} })
}

func (c *CRM) toolFollowUp(n toolNames, f FollowUp) toolFollowUpDTO {
	out := toolFollowUpDTO{ID: f.ID, What: f.What, Due: f.Due, Late: f.Done.IsZero() && f.Due < c.today(), Person: workspace.MemberName(n.members, f.Person), Customer: f.CustomerName, CustomerID: f.Customer, Deal: f.DealName, DealID: f.Deal}
	if !f.Done.IsZero() {
		out.Done = f.Done.In(c.zone).Format(time.DateOnly)
	}
	return out
}

func (c *CRM) toolDealOf(ctx context.Context, n toolNames, d Deal) toolDealDTO {
	out := toolDealDTO{
		ID: d.ID, Name: d.Name, Customer: d.CustomerName, CustomerID: d.Customer, Value: workspace.Units(d.Value), Currency: d.Currency,
		Status: d.Status, Reason: d.Reason, Closes: d.Closes, Owner: workspace.MemberName(n.members, d.Owner), URL: c.ws.PageURL(ctx, "deals?deal="+d.ID),
	}
	for _, s := range n.stages {
		if s.ID == d.Stage && d.Status == Open {
			out.Stage = s.Name
		}
	}
	if !d.Closed.IsZero() {
		out.Closed = d.Closed.In(c.zone).Format(time.DateOnly)
	}
	if d.Next != nil {
		next := c.toolFollowUp(n, *d.Next)
		next.Customer, next.CustomerID, next.Deal, next.DealID = "", "", "", ""
		out.Next = &next
	}
	return out
}

type (
	toolOverviewIn struct {
		Owner    string `json:"owner,omitempty" jsonschema:"only this member's deals: name or id, or me"`
		Currency string `json:"currency,omitempty" jsonschema:"the company's if left out"`
	}
	toolSumDTO struct {
		Name     string  `json:"name"`
		Count    int     `json:"count"`
		Value    float64 `json:"value"`
		Expected float64 `json:"expected,omitempty" jsonschema:"value times how likely its stage is to be won"`
	}
	toolStageDTO struct {
		toolSumDTO
		Probability int `json:"probability" jsonschema:"how many of a hundred deals here are won"`
	}
	toolMonthDTO struct {
		Month     string  `json:"month"`
		Won       int     `json:"won"`
		WonValue  float64 `json:"won_value"`
		Lost      int     `json:"lost"`
		LostValue float64 `json:"lost_value"`
	}
	toolOverviewDTO struct {
		Currency   string         `json:"currency"`
		Currencies []string       `json:"currencies" jsonschema:"there are deals in"`
		Stages     []toolStageDTO `json:"stages"`
		Months     []toolMonthDTO `json:"months"`
		Lost       []toolSumDTO   `json:"lost_because"`
		Forecast   []toolSumDTO   `json:"forecast" jsonschema:"open deals by the month they are expected to be decided; none has no date"`
	}
)

func (c *CRM) toolOverview(ctx context.Context, in toolOverviewIn) (toolOverviewDTO, error) {
	members, err := c.ws.Members(ctx)
	if err != nil {
		return toolOverviewDTO{}, err
	}
	owner, err := workspace.PickMember(ctx, members, in.Owner)
	if err != nil {
		return toolOverviewDTO{}, err
	}
	r, err := c.Report(ctx, owner, in.Currency)
	if err != nil {
		return toolOverviewDTO{}, err
	}
	out := toolOverviewDTO{Currency: r.Currency, Currencies: append([]string{}, r.Currencies...), Stages: []toolStageDTO{}, Months: []toolMonthDTO{}, Lost: []toolSumDTO{}, Forecast: []toolSumDTO{}}
	for _, s := range r.Stages {
		out.Stages = append(out.Stages, toolStageDTO{Name: s.Name, Count: s.Count, Value: workspace.Units(s.Value), Probability: s.Probability})
	}
	for _, m := range r.Months {
		out.Months = append(out.Months, toolMonthDTO{Month: m.Month, Won: m.Won.Count, WonValue: workspace.Units(m.Won.Value), Lost: m.Lost.Count, LostValue: workspace.Units(m.Lost.Value)})
	}
	for _, s := range r.Reasons {
		out.Lost = append(out.Lost, toolSumDTO{Name: s.Reason, Count: s.Count, Value: workspace.Units(s.Value)})
	}
	for _, s := range r.Forecast {
		if s.Month == "" {
			s.Month = "none"
		}
		out.Forecast = append(out.Forecast, toolSumDTO{Name: s.Month, Count: s.Count, Value: workspace.Units(s.Value), Expected: workspace.Units(s.Expected)})
	}
	return out, nil
}

type (
	toolDealsIn struct {
		Text     string `json:"text,omitempty" jsonschema:"words in the deal's or customer's name"`
		Status   string `json:"status,omitempty" enum:"open,won,lost" jsonschema:"all if left out"`
		Stage    string `json:"stage,omitempty" jsonschema:"name of a stage"`
		Customer string `json:"customer,omitempty" jsonschema:"id or name"`
		Owner    string `json:"owner,omitempty" jsonschema:"name or id of a member, or me"`
		ClosesBy string `json:"closes_by,omitempty" jsonschema:"expected to be decided by this day, 2026-12-31"`
		Limit    int    `json:"limit,omitempty" jsonschema:"how many, at most 200. 50 if left out"`
		Offset   int    `json:"offset,omitempty"`
	}
	toolDealsDTO struct {
		Deals []toolDealDTO `json:"deals"`
		Total int           `json:"total" jsonschema:"how many there are in all"`
	}
)

func (c *CRM) toolDeals(ctx context.Context, in toolDealsIn) (toolDealsDTO, error) {
	out := toolDealsDTO{Deals: []toolDealDTO{}}
	n, err := c.toolNames(ctx)
	if err != nil {
		return out, err
	}
	f := DealFilter{Q: in.Text, Status: in.Status, ClosesBy: in.ClosesBy, Offset: max(in.Offset, 0), Limit: min(in.Limit, 200)}
	if f.Limit <= 0 {
		f.Limit = 50
	}
	if f.Owner, err = workspace.PickMember(ctx, n.members, in.Owner); err != nil {
		return out, err
	}
	if in.Stage != "" {
		s, err := n.stage(in.Stage)
		if err != nil {
			return out, err
		}
		f.Stage, f.Status = s.ID, Open
	}
	if in.Customer != "" {
		x, err := c.cust.Named(ctx, in.Customer)
		if err != nil {
			return out, err
		}
		f.Customer = x.ID
	}
	list, total, err := c.Deals(ctx, f)
	for _, d := range list {
		out.Deals = append(out.Deals, c.toolDealOf(ctx, n, d))
	}
	out.Total = total
	return out, err
}

type (
	toolDealIn struct {
		ID string `json:"id" jsonschema:"of the deal"`
	}
	toolWholeDealDTO struct {
		toolDealDTO
		FollowUps []toolFollowUpDTO `json:"follow_ups"`
		Timeline  []toolEntryDTO    `json:"timeline"`
	}
)

func (c *CRM) toolDeal(ctx context.Context, in toolDealIn) (toolWholeDealDTO, error) {
	n, err := c.toolNames(ctx)
	if err != nil {
		return toolWholeDealDTO{}, err
	}
	d, err := c.Deal(ctx, in.ID)
	if err != nil {
		return toolWholeDealDTO{}, err
	}
	out := toolWholeDealDTO{toolDealDTO: c.toolDealOf(ctx, n, d), FollowUps: []toolFollowUpDTO{}}
	next, err := c.FollowUps(ctx, FollowUpFilter{Deal: d.ID})
	if err != nil {
		return out, err
	}
	for _, f := range next {
		out.FollowUps = append(out.FollowUps, c.toolFollowUp(n, f))
	}
	out.Timeline, _, err = c.toolEntries(ctx, n, Timeline{Deal: d.ID, Limit: 20})
	return out, err
}

func (c *CRM) toolEntries(ctx context.Context, n toolNames, t Timeline) ([]toolEntryDTO, string, error) {
	list, next, err := c.Entries(ctx, t)
	out := []toolEntryDTO{}
	for _, e := range list {
		v := toolEntryDTO{At: e.At.In(c.zone).Format(time.RFC3339), Kind: e.Kind, By: workspace.MemberName(n.members, e.Author), Text: e.Text, Customer: e.CustomerName, Deal: e.DealName, Data: e.Data}
		for _, f := range e.Files {
			v.Files = append(v.Files, f.Name)
		}
		out = append(out, v)
	}
	return out, next, err
}

func (c *CRM) toolCreateDeal(ctx context.Context, in struct {
	Customer string  `json:"customer" jsonschema:"id or name"`
	Name     string  `json:"name" jsonschema:"what it is about"`
	Value    float64 `json:"value,omitempty" jsonschema:"1250.5, without VAT"`
	Currency string  `json:"currency,omitempty" jsonschema:"the company's if left out"`
	Stage    string  `json:"stage,omitempty" jsonschema:"the first one if left out"`
	Closes   string  `json:"closes,omitempty" jsonschema:"when it is expected to be decided, 2026-12-31"`
	Owner    string  `json:"owner,omitempty" jsonschema:"name or id of a member. The person themselves if left out"`
},
) (toolDealDTO, error) {
	n, err := c.toolNames(ctx)
	if err != nil {
		return toolDealDTO{}, err
	}
	x, err := c.cust.Named(ctx, in.Customer)
	if err != nil {
		return toolDealDTO{}, err
	}
	d := Deal{Customer: x.ID, Name: in.Name, Value: workspace.FromUnits(in.Value), Currency: in.Currency, Closes: in.Closes}
	if d.Owner, err = workspace.PickMember(ctx, n.members, in.Owner); err != nil {
		return toolDealDTO{}, err
	}
	if in.Stage != "" {
		s, err := n.stage(in.Stage)
		if err != nil {
			return toolDealDTO{}, err
		}
		d.Stage = s.ID
	}
	id, err := c.CreateDeal(ctx, d)
	if err != nil {
		return toolDealDTO{}, err
	}
	return c.toolDealNow(ctx, n, id)
}

func (c *CRM) toolDealNow(ctx context.Context, n toolNames, id string) (toolDealDTO, error) {
	d, err := c.Deal(ctx, id)
	if err != nil {
		return toolDealDTO{}, err
	}
	return c.toolDealOf(ctx, n, d), nil
}

func (c *CRM) toolUpdateDeal(ctx context.Context, in struct {
	toolDealIn
	Name     *string  `json:"name,omitempty"`
	Value    *float64 `json:"value,omitempty"`
	Currency *string  `json:"currency,omitempty"`
	Closes   *string  `json:"closes,omitempty" jsonschema:"2026-12-31, or empty for none"`
	Owner    *string  `json:"owner,omitempty" jsonschema:"name or id of a member"`
},
) (toolDealDTO, error) {
	n, err := c.toolNames(ctx)
	if err != nil {
		return toolDealDTO{}, err
	}
	d, err := c.Deal(ctx, in.ID)
	if err != nil {
		return toolDealDTO{}, err
	}
	for to, from := range map[*string]*string{&d.Name: in.Name, &d.Currency: in.Currency, &d.Closes: in.Closes} {
		if from != nil {
			*to = *from
		}
	}
	if in.Value != nil {
		d.Value = workspace.FromUnits(*in.Value)
	}
	if in.Owner != nil {
		if d.Owner, err = workspace.PickMember(ctx, n.members, *in.Owner); err != nil {
			return toolDealDTO{}, err
		}
	}
	if err := c.UpdateDeal(ctx, d); err != nil {
		return toolDealDTO{}, err
	}
	return c.toolDealNow(ctx, n, d.ID)
}

func (c *CRM) toolMove(ctx context.Context, in struct {
	toolDealIn
	To     string `json:"to" jsonschema:"name of a stage, won or lost"`
	Reason string `json:"reason,omitempty" enum:"price,competitor,not_needed,no_answer,other" jsonschema:"why it was lost"`
},
) (toolDealDTO, error) {
	n, err := c.toolNames(ctx)
	if err != nil {
		return toolDealDTO{}, err
	}
	status, stage := strings.ToLower(strings.TrimSpace(in.To)), ""
	if status != Won && status != Lost {
		s, err := n.stage(in.To)
		if err != nil {
			return toolDealDTO{}, fmt.Errorf("%w, won, lost", err)
		}
		status, stage = Open, s.ID
	}
	if err := c.Move(ctx, in.ID, status, stage, in.Reason); err != nil {
		return toolDealDTO{}, err
	}
	return c.toolDealNow(ctx, n, in.ID)
}

// about is the customer and deal a tool was told of.
func (c *CRM) toolAbout(ctx context.Context, customer, deal string) (string, string, error) {
	if deal != "" {
		d, err := c.Deal(ctx, deal)
		return d.Customer, d.ID, err
	}
	x, err := c.cust.Named(ctx, customer)
	return x.ID, "", err
}

func (c *CRM) toolTimeline(ctx context.Context, in struct {
	Customer string `json:"customer,omitempty" jsonschema:"id or name. Everybody's if this and deal are left out"`
	Deal     string `json:"deal,omitempty" jsonschema:"id"`
	Written  bool   `json:"written,omitempty" jsonschema:"only what people wrote and sent, without changes to deals"`
	After    string `json:"after,omitempty" jsonschema:"next of the page before"`
},
) (struct {
	Entries []toolEntryDTO `json:"entries"`
	Next    string         `json:"next,omitempty"`
}, error,
) {
	var out struct {
		Entries []toolEntryDTO `json:"entries"`
		Next    string         `json:"next,omitempty"`
	}
	n, err := c.toolNames(ctx)
	if err != nil {
		return out, err
	}
	t := Timeline{Written: in.Written, After: in.After, Limit: 50}
	if in.Customer != "" || in.Deal != "" {
		if t.Customer, t.Deal, err = c.toolAbout(ctx, in.Customer, in.Deal); err != nil {
			return out, err
		}
	}
	out.Entries, out.Next, err = c.toolEntries(ctx, n, t)
	return out, err
}

func (c *CRM) toolWrite(ctx context.Context, in struct {
	Customer string `json:"customer,omitempty" jsonschema:"id or name. May be left out with a deal"`
	Deal     string `json:"deal,omitempty" jsonschema:"id"`
	Kind     string `json:"kind" enum:"note,call,meeting"`
	Text     string `json:"text"`
	At       string `json:"at,omitempty" jsonschema:"when it was, 2026-12-31T14:00:00Z. Now if left out"`
},
) (struct {
	ID string `json:"id"`
}, error,
) {
	var out struct {
		ID string `json:"id"`
	}
	e := Entry{Kind: in.Kind, Text: in.Text}
	var err error
	if e.Customer, e.Deal, err = c.toolAbout(ctx, in.Customer, in.Deal); err != nil {
		return out, err
	}
	if in.At != "" {
		if e.At, err = time.Parse(time.RFC3339, in.At); err != nil {
			return out, refuse("crm.date")
		}
	}
	out.ID, err = c.Write(ctx, e)
	return out, err
}

func (c *CRM) toolFollowUps(ctx context.Context, in struct {
	Person   string `json:"person,omitempty" jsonschema:"who does it: name or id of a member, or me. Everybody's if left out"`
	Customer string `json:"customer,omitempty" jsonschema:"id or name"`
	Deal     string `json:"deal,omitempty" jsonschema:"id"`
	Done     bool   `json:"done,omitempty" jsonschema:"those that are done, the latest first"`
},
) ([]toolFollowUpDTO, error) {
	n, err := c.toolNames(ctx)
	if err != nil {
		return nil, err
	}
	f := FollowUpFilter{Deal: in.Deal, Done: in.Done}
	if f.Person, err = workspace.PickMember(ctx, n.members, in.Person); err != nil {
		return nil, err
	}
	if in.Customer != "" {
		if f.Customer, _, err = c.toolAbout(ctx, in.Customer, ""); err != nil {
			return nil, err
		}
	}
	list, err := c.FollowUps(ctx, f)
	out := []toolFollowUpDTO{}
	for _, v := range list {
		out = append(out, c.toolFollowUp(n, v))
	}
	return out, err
}

func (c *CRM) toolAddFollowUp(ctx context.Context, in struct {
	Customer string `json:"customer,omitempty" jsonschema:"id or name. May be left out with a deal"`
	Deal     string `json:"deal,omitempty" jsonschema:"id"`
	What     string `json:"what" jsonschema:"what to do: Call about the quote"`
	Due      string `json:"due" jsonschema:"2026-12-31"`
	Person   string `json:"person,omitempty" jsonschema:"who does it: name or id of a member. The person themselves if left out"`
},
) (toolFollowUpDTO, error) {
	n, err := c.toolNames(ctx)
	if err != nil {
		return toolFollowUpDTO{}, err
	}
	f := FollowUp{What: in.What, Due: in.Due}
	if f.Person, err = workspace.PickMember(ctx, n.members, in.Person); err != nil {
		return toolFollowUpDTO{}, err
	}
	if f.Customer, f.Deal, err = c.toolAbout(ctx, in.Customer, in.Deal); err != nil {
		return toolFollowUpDTO{}, err
	}
	if f.ID, err = c.PutFollowUp(ctx, f); err != nil {
		return toolFollowUpDTO{}, err
	}
	return c.toolFollowUpNow(ctx, n, f.ID)
}

func (c *CRM) toolFollowUpNow(ctx context.Context, n toolNames, id string) (toolFollowUpDTO, error) {
	f, err := c.followUp(ctx, c.db, id)
	if err != nil {
		return toolFollowUpDTO{}, err
	}
	names, err := c.cust.Names(ctx, []string{f.Customer})
	if err != nil {
		return toolFollowUpDTO{}, err
	}
	f.CustomerName = names[f.Customer]
	if f.Deal != "" {
		d, err := c.Deal(ctx, f.Deal)
		if err != nil {
			return toolFollowUpDTO{}, err
		}
		f.DealName = d.Name
	}
	return c.toolFollowUp(n, f), nil
}

func (c *CRM) toolUpdateFollowUp(ctx context.Context, in struct {
	ID     string  `json:"id"`
	Done   *bool   `json:"done,omitempty"`
	What   *string `json:"what,omitempty"`
	Due    *string `json:"due,omitempty"`
	Person *string `json:"person,omitempty" jsonschema:"name or id of a member"`
},
) (toolFollowUpDTO, error) {
	n, err := c.toolNames(ctx)
	if err != nil {
		return toolFollowUpDTO{}, err
	}
	f, err := c.followUp(ctx, c.db, in.ID)
	if err != nil {
		return toolFollowUpDTO{}, err
	}
	if in.What != nil || in.Due != nil || in.Person != nil {
		if in.What != nil {
			f.What = *in.What
		}
		if in.Due != nil {
			f.Due = *in.Due
		}
		if in.Person != nil {
			if f.Person, err = workspace.PickMember(ctx, n.members, *in.Person); err != nil {
				return toolFollowUpDTO{}, err
			}
		}
		if _, err := c.PutFollowUp(ctx, f); err != nil {
			return toolFollowUpDTO{}, err
		}
	}
	if in.Done != nil {
		if err := c.SetDone(ctx, f.ID, *in.Done); err != nil {
			return toolFollowUpDTO{}, err
		}
	}
	return c.toolFollowUpNow(ctx, n, f.ID)
}
