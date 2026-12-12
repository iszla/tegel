package crm

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"time"
)

// Sum is an amount, in the currency's smallest unit, of some deals.
type Sum struct {
	Value int64
	Count int
}

func (s *Sum) add(v int64) { s.Value += v; s.Count++ }

// Report is about deals in one currency.
type Report struct {
	Currency string
	// Currencies are those there are deals in.
	Currencies []string
	// Stages are the open deals by stage.
	Stages []StageSum
	// Months are the last twelve, the latest last.
	Months []MonthSum
	// Reasons are why deals were lost in those months, the most common
	// first.
	Reasons []ReasonSum
	// Forecast is what open deals are expected to bring, by the month they
	// are expected to be decided. Month "" has no date.
	Forecast []ForecastSum
}

type (
	// StageSum is the open deals in a stage.
	StageSum struct {
		Stage
		Sum
	}
	// MonthSum is the deals decided in a month, 2026-12.
	MonthSum struct {
		Month     string
		Won, Lost Sum
	}
	// ReasonSum is the deals lost for a reason.
	ReasonSum struct {
		Reason string
		Sum
	}
	// ForecastSum is a month's deals; Expected is their value times each
	// stage's probability.
	ForecastSum struct {
		Month    string
		Expected int64
		Sum
	}
)

const monthForm = "2006-01"

// Report sums up everybody's deals, or owner's, in currency ("" for the
// configured one).
func (c *CRM) Report(ctx context.Context, owner, currency string) (Report, error) {
	r := Report{Currency: strings.ToUpper(currency)}
	if err := c.may(ctx, PermView); err != nil {
		return r, err
	}
	if r.Currency == "" {
		r.Currency = c.cfg.Currency
	}
	if err := c.scan(ctx, c.db, `SELECT DISTINCT currency FROM crm_deals WHERE tenant_id = $1 ORDER BY currency`, []any{tenantOf(ctx)}, func(rows *sql.Rows) error {
		var s string
		err := rows.Scan(&s)
		r.Currencies = append(r.Currencies, s)
		return err
	}); err != nil {
		return r, err
	}
	if !slices.Contains(r.Currencies, r.Currency) {
		r.Currencies = append([]string{r.Currency}, r.Currencies...)
	}
	stages, err := c.stages(ctx, c.db)
	if err != nil {
		return r, err
	}
	byStage := map[string]int{}
	for i, s := range stages {
		r.Stages = append(r.Stages, StageSum{Stage: s})
		byStage[s.ID] = i
	}
	and, args := "", []any{tenantOf(ctx), r.Currency}
	if owner != "" {
		and, args = ` AND owner_id = $3`, append(args, owner)
	}
	forecast := map[string]*ForecastSum{}
	thisMonth := c.month(0).Format(monthForm)
	if err := c.scan(ctx, c.db, `SELECT stage_id, closes, value FROM crm_deals WHERE tenant_id = $1 AND status = 'open' AND currency = $2`+and, args, func(rows *sql.Rows) error {
		var stage, closes string
		var value int64
		if err := rows.Scan(&stage, &closes, &value); err != nil {
			return err
		}
		s := &r.Stages[byStage[stage]]
		s.add(value)
		month := ""
		if closes != "" {
			month = max(closes[:len(monthForm)], thisMonth) // late ones are expected now
		}
		if forecast[month] == nil {
			forecast[month] = &ForecastSum{Month: month}
		}
		forecast[month].add(value)
		forecast[month].Expected += value * int64(s.Probability) / 100
		return nil
	}); err != nil {
		return r, err
	}
	for _, f := range forecast {
		r.Forecast = append(r.Forecast, *f)
	}
	slices.SortFunc(r.Forecast, func(a, b ForecastSum) int {
		if a.Month == "" || b.Month == "" {
			return strings.Compare(b.Month, a.Month) // no date last
		}
		return strings.Compare(a.Month, b.Month)
	})
	return r, c.decided(ctx, &r, owner)
}

// decided fills in the last twelve months.
func (c *CRM) decided(ctx context.Context, r *Report, owner string) error {
	at := map[string]int{}
	for i := range 12 {
		m := c.month(i - 11).Format(monthForm)
		at[m] = i
		r.Months = append(r.Months, MonthSum{Month: m})
	}
	and, args := "", []any{tenantOf(ctx), c.month(-11).UnixMilli(), r.Currency}
	if owner != "" {
		and, args = ` AND owner_id = $4`, append(args, owner)
	}
	reasons := map[string]*ReasonSum{}
	if err := c.scan(ctx, c.db, `SELECT status, reason, value, closed_ms FROM crm_deals WHERE tenant_id = $1 AND closed_ms >= $2 AND currency = $3`+and, args, func(rows *sql.Rows) error {
		var status, reason string
		var value, closed int64
		if err := rows.Scan(&status, &reason, &value, &closed); err != nil {
			return err
		}
		i, ok := at[time.UnixMilli(closed).In(c.zone).Format(monthForm)]
		if !ok {
			return nil
		}
		if status == Won {
			r.Months[i].Won.add(value)
			return nil
		}
		r.Months[i].Lost.add(value)
		if reasons[reason] == nil {
			reasons[reason] = &ReasonSum{Reason: reason}
		}
		reasons[reason].add(value)
		return nil
	}); err != nil {
		return err
	}
	for _, s := range reasons {
		r.Reasons = append(r.Reasons, *s)
	}
	slices.SortFunc(r.Reasons, func(a, b ReasonSum) int {
		if a.Count != b.Count {
			return b.Count - a.Count
		}
		return strings.Compare(a.Reason, b.Reason)
	})
	return nil
}

// About is what a list of customers shows about each.
type About struct {
	Customer string
	// Open is the value of their open deals, by currency.
	Open map[string]int64
	// LastContact is when somebody last called, met or emailed them, or
	// wrote a note; zero for never.
	LastContact time.Time
}

// Customers returns what the CRM knows about some customers, for lists.
func (c *CRM) Customers(ctx context.Context, ids []string) ([]About, error) {
	if err := c.may(ctx, PermView); err != nil {
		return nil, err
	}
	out := make([]About, len(ids))
	at := map[string]int{}
	for i, id := range ids {
		out[i], at[id] = About{Customer: id, Open: map[string]int64{}}, i
	}
	if len(ids) == 0 {
		return out, nil
	}
	in, args := c.in([]any{tenantOf(ctx)}, ids)
	if err := c.scan(ctx, c.db, `SELECT customer_id, currency, CAST(SUM(value) AS BIGINT) FROM crm_deals WHERE tenant_id = $1 AND customer_id IN (`+in+`) AND status = 'open' GROUP BY customer_id, currency`, args, func(rows *sql.Rows) error {
		var id, currency string
		var value int64
		err := rows.Scan(&id, &currency, &value)
		out[at[id]].Open[currency] = value
		return err
	}); err != nil {
		return nil, err
	}
	err := c.scan(ctx, c.db, `SELECT customer_id, MAX(at_ms) FROM crm_entries WHERE tenant_id = $1 AND customer_id IN (`+in+`) AND kind IN ('note', 'call', 'meeting', 'email') GROUP BY customer_id`, args, func(rows *sql.Rows) error {
		var id string
		var ms int64
		err := rows.Scan(&id, &ms)
		out[at[id]].LastContact = time.UnixMilli(ms)
		return err
	})
	return out, err
}
