package tracker

import (
	"context"
	"database/sql"
	"slices"
	"strconv"
	"time"

	"github.com/iszla/tegel/modules/tenant"
)

// Reports are computed from intervals (one row per span of time in which
// a task's category, project, estimate and period stayed the same), so
// they agree with each other. Each takes a filter for its scope; tasks in
// projects the caller can't see are left out, archived ones are kept.

const dayMs = int64(24 * time.Hour / time.Millisecond)

// scopeWhere returns the condition (on t, with taskFrom's joins) for the
// tasks the caller can see that match f. ok is false when they see none.
func (t *Tracker) scopeWhere(ctx context.Context, b *sqlBuilder, f Filter) (string, bool, error) {
	scopes, all, err := t.az.Scopes(ctx, PermView)
	if err != nil {
		return "", false, err
	}
	where := `t.tenant_id = ` + b.arg(b.tenantID)
	if !all {
		ids := projectIDs(scopes)
		if len(ids) == 0 {
			return "", false, nil
		}
		where += ` AND t.project_id IN (` + b.args(ids) + `)`
	}
	cond, err := b.compile(ctx, f, 0)
	if err != nil {
		return "", false, err
	}
	if cond != "" {
		where += ` AND (` + cond + `)`
	}
	return where, true, nil
}

// FlowDay is the state of the scope at the end of a day (UTC): tasks and
// points per category. Cumulative flow plots Count; burnup plots the
// total points against Points[Done].
type FlowDay struct {
	Day    string
	Count  map[Category]int
	Points map[Category]float64
}

func categories() []Category { return []Category{ToDo, InProgress, Blocked, Done} }

// Flow returns one FlowDay per day from one date to another (inclusive,
// up to 366 days), stopping at today.
func (t *Tracker) Flow(ctx context.Context, f Filter, from, to string) ([]FlowDay, error) {
	if err := checkRange(from, to); err != nil {
		return nil, err
	}
	if err := t.ensure(ctx); err != nil {
		return nil, err
	}
	start := utcDay(from)
	now := t.millis()
	n := int((utcDay(to)-start)/dayMs) + 1
	if today := int((now-start)/dayMs) + 1; today < n {
		n = max(today, 0)
	}
	b := &sqlBuilder{t: t, tenantID: tenant.From(ctx)}
	query := `SELECT i.from_ms, i.to_ms, i.category, i.estimate FROM tracker_intervals i WHERE i.tenant_id = ` + b.arg(b.tenantID) +
		` AND i.from_ms < ` + b.arg(start+int64(n)*dayMs) + ` AND (i.to_ms = 0 OR i.to_ms >= ` + b.arg(start+dayMs) + `)`
	where, ok, err := t.scopeWhere(ctx, b, f)
	if err != nil {
		return nil, err
	}
	out := make([]FlowDay, n)
	for d := range out {
		out[d] = FlowDay{Day: time.UnixMilli(start + int64(d)*dayMs).UTC().Format(dateLayout), Count: map[Category]int{}, Points: map[Category]float64{}}
	}
	if !ok || n == 0 {
		return out, nil
	}
	query += ` AND i.task_id IN (SELECT t.id ` + taskFrom + ` WHERE ` + where + `)`
	rows, err := t.db.QueryContext(ctx, t.q(b.number(query)), b.values...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	// A difference array per category: +1 on the first day an interval
	// covers at its end, -1 after the last.
	count := map[Category][]int{}
	points := map[Category][]float64{}
	for _, c := range categories() {
		count[c], points[c] = make([]int, n+1), make([]float64, n+1)
	}
	for rows.Next() {
		var fromMs, toMs int64
		var cat Category
		var est float64
		if err := rows.Scan(&fromMs, &toMs, &cat, &est); err != nil {
			return nil, err
		}
		// Day d ends at start+(d+1)*day; the interval covers it when
		// fromMs < end and (toMs == 0 or toMs >= end).
		first := max(int((fromMs-start)/dayMs), 0)
		if fromMs < start {
			first = 0
		}
		last := n - 1
		if toMs != 0 {
			last = min(int((toMs-start)/dayMs)-1, n-1)
		}
		if first > last || count[cat] == nil {
			continue
		}
		count[cat][first]++
		count[cat][last+1]--
		points[cat][first] += est
		points[cat][last+1] -= est
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, c := range categories() {
		run, pts := 0, 0.0
		for d := range out {
			run += count[c][d]
			pts += points[c][d]
			if run != 0 {
				out[d].Count[c] = run
				out[d].Points[c] = pts
			}
		}
	}
	return out, nil
}

func utcDay(s string) int64 {
	d, _ := time.Parse(dateLayout, s)
	return d.UnixMilli()
}

// Completion is a task first done in a report's range. Started is its
// first move out of To do (zero if it went straight to done); cycle time
// runs from there, lead time from creation.
type Completion struct {
	TaskID, Key, Title     string
	Created, Started, Done time.Time
	CycleDays, LeadDays    float64
	Estimate               float64
}

// Completions lists the tasks first done from one date to another
// (inclusive), in the order they were done: throughput, cycle and lead
// time all come from it.
func (t *Tracker) Completions(ctx context.Context, f Filter, from, to string) ([]Completion, error) {
	if err := checkRange(from, to); err != nil {
		return nil, err
	}
	if err := t.ensure(ctx); err != nil {
		return nil, err
	}
	// One pass over the scope's intervals: when each task was first done
	// and first left To do; then the tasks first done in the range.
	b := &sqlBuilder{t: t, tenantID: tenant.From(ctx)}
	query := `SELECT t.id, p.key, t.number, t.title, t.created_ms, t.estimate, x.done, x.started FROM (
	SELECT i.task_id, MIN(CASE WHEN i.category = 'done' THEN i.from_ms END) AS done,
		MIN(CASE WHEN i.category IN ('in_progress', 'blocked') THEN i.from_ms END) AS started
	FROM tracker_intervals i WHERE i.tenant_id = ` + b.arg(b.tenantID) + ` AND i.task_id IN (SELECT t.id ` + taskFrom + ` WHERE `
	where, ok, err := t.scopeWhere(ctx, b, f)
	if err != nil || !ok {
		return []Completion{}, err
	}
	query += where + `) GROUP BY i.task_id) x
JOIN tracker_tasks t ON t.tenant_id = ` + b.arg(b.tenantID) + ` AND t.id = x.task_id
JOIN tracker_projects p ON p.tenant_id = t.tenant_id AND p.id = t.project_id
WHERE x.done >= ` + b.arg(utcDay(from)) + ` AND x.done < ` + b.arg(utcDay(to)+dayMs)
	rows, err := t.db.QueryContext(ctx, t.q(b.number(query)), b.values...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Completion{}
	lo, hi := utcDay(from), utcDay(to)+dayMs
	for rows.Next() {
		var c Completion
		var number, created int64
		var done, started sql.NullInt64
		if err := rows.Scan(&c.TaskID, &c.Key, &number, &c.Title, &created, &c.Estimate, &done, &started); err != nil {
			return nil, err
		}
		if !done.Valid || done.Int64 < lo || done.Int64 >= hi { // done in range, but first done before it
			continue
		}
		c.Key += "-" + strconv.FormatInt(number, 10)
		c.Created, c.Done = time.UnixMilli(created).UTC(), time.UnixMilli(done.Int64).UTC()
		c.Started = c.Done
		if started.Valid && started.Int64 < done.Int64 {
			c.Started = time.UnixMilli(started.Int64).UTC()
		}
		c.CycleDays = days(c.Done.Sub(c.Started))
		c.LeadDays = days(c.Done.Sub(c.Created))
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b Completion) int { return a.Done.Compare(b.Done) })
	return out, rows.Err()
}

func days(d time.Duration) float64 { return float64(d.Round(time.Minute)) / float64(24*time.Hour) }

// Aging is a task in progress or blocked, and how long since it first
// left To do.
type Aging struct {
	TaskID, Key, Title, AssigneeID string
	Category                       Category
	Since                          time.Time
	Days                           float64
}

// AgingWork lists the scope's tasks in progress or blocked, oldest first.
func (t *Tracker) AgingWork(ctx context.Context, f Filter) ([]Aging, error) {
	if err := t.ensure(ctx); err != nil {
		return nil, err
	}
	b := &sqlBuilder{t: t, tenantID: tenant.From(ctx)}
	query := `SELECT t.id, p.key, t.number, t.title, t.assignee_id, s.category, x.since ` + taskFrom + `
LEFT JOIN (SELECT i.task_id, MIN(i.from_ms) AS since FROM tracker_intervals i
	WHERE i.tenant_id = ` + b.arg(b.tenantID) + ` AND i.category IN ('in_progress', 'blocked') GROUP BY i.task_id) x ON x.task_id = t.id
WHERE `
	where, ok, err := t.scopeWhere(ctx, b, f) // its arguments follow the join's
	if err != nil || !ok {
		return []Aging{}, err
	}
	query += where + ` AND t.archived_ms = 0 AND s.category IN ('in_progress', 'blocked') LIMIT 2000`
	rows, err := t.db.QueryContext(ctx, t.q(b.number(query)), b.values...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	now := time.UnixMilli(t.millis()).UTC()
	out := []Aging{}
	for rows.Next() {
		var a Aging
		var number int64
		var since sql.NullInt64
		if err := rows.Scan(&a.TaskID, &a.Key, &number, &a.Title, &a.AssigneeID, &a.Category, &since); err != nil {
			return nil, err
		}
		a.Key += "-" + strconv.FormatInt(number, 10)
		a.Since = now
		if since.Valid {
			a.Since = time.UnixMilli(since.Int64).UTC()
		}
		a.Days = days(now.Sub(a.Since))
		out = append(out, a)
	}
	slices.SortFunc(out, func(a, b Aging) int { return a.Since.Compare(b.Since) })
	return out, rows.Err()
}

// PeriodResult compares what was planned for a period when it started
// with where it stood at the end (or now, while it runs). Added work came
// into the period after it started; dropped work left it.
type PeriodResult struct {
	PeriodID, Name, Start, End       string
	Planned, PlannedDone             int
	PlannedPoints, PlannedDonePoints float64
	Added, AddedDone, Dropped        int
	AddedPoints, AddedDonePoints     float64
}

const plannedPeriods = 8

// PlannedDelivered returns the last periods that have a start record,
// oldest first.
func (t *Tracker) PlannedDelivered(ctx context.Context, f Filter) ([]PeriodResult, error) {
	if err := t.ensure(ctx); err != nil {
		return nil, err
	}
	tenantID := tenant.From(ctx)
	rows, err := t.db.QueryContext(ctx, t.q(`SELECT id, name, start_date, end_date, started_ms FROM tracker_periods
WHERE tenant_id = $1 AND started_ms <> 0 ORDER BY start_date DESC LIMIT `+strconv.Itoa(plannedPeriods)), tenantID)
	if err != nil {
		return nil, err
	}
	var periods []Period
	for rows.Next() {
		p, err := scanPeriod(rows)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		periods = append(periods, p)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	slices.Reverse(periods)
	out := []PeriodResult{}
	for _, p := range periods {
		r, err := t.periodResult(ctx, tenantID, f, p)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

func (t *Tracker) periodResult(ctx context.Context, tenantID string, f Filter, p Period) (PeriodResult, error) {
	r := PeriodResult{PeriodID: p.ID, Name: p.Name, Start: p.Start, End: p.End}
	at := min(utcDay(p.End)+dayMs, t.millis())
	b := &sqlBuilder{t: t, tenantID: tenantID}
	query := `SELECT i.task_id, i.category, i.period_id, i.estimate,
	CASE WHEN EXISTS (SELECT 1 FROM tracker_period_starts ps WHERE ps.tenant_id = i.tenant_id AND ps.period_id = ` + b.arg(p.ID) + ` AND ps.task_id = i.task_id) THEN 1 ELSE 0 END
FROM tracker_intervals i WHERE i.tenant_id = ` + b.arg(tenantID) + ` AND i.from_ms < ` + b.arg(at) + ` AND (i.to_ms = 0 OR i.to_ms >= ` + b.arg(at) + `)
AND (i.period_id = ` + b.arg(p.ID) + ` OR i.task_id IN (SELECT task_id FROM tracker_period_starts WHERE tenant_id = ` + b.arg(tenantID) + ` AND period_id = ` + b.arg(p.ID) + `))`
	where, ok, err := t.scopeWhere(ctx, b, f)
	if err != nil || !ok {
		return r, err
	}
	query += ` AND i.task_id IN (SELECT t.id ` + taskFrom + ` WHERE ` + where + `)`
	rows, err := t.db.QueryContext(ctx, t.q(b.number(query)), b.values...)
	if err != nil {
		return r, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, period string
		var cat Category
		var est float64
		var planned int
		if err := rows.Scan(&id, &cat, &period, &est, &planned); err != nil {
			return r, err
		}
		done := cat == Done
		switch planned {
		case 1:
			r.Planned++
			r.PlannedPoints += est
			if done {
				r.PlannedDone++
				r.PlannedDonePoints += est
			}
			if period != p.ID {
				r.Dropped++
			}
		default:
			r.Added++
			r.AddedPoints += est
			if done {
				r.AddedDone++
				r.AddedDonePoints += est
			}
		}
	}
	return r, rows.Err()
}
