package tracker

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/tenant"
)

// Period is a planning period ("engineering quarter"): tenant-wide, named,
// any length, back to back with the others. Start and End are inclusive
// dates (YYYY-MM-DD).
type Period struct {
	ID, Name, Start, End string
	// Started is when the period-start record was taken; zero until then.
	Started time.Time
}

// NewPeriod describes a period to add before the first or after the last.
type NewPeriod struct {
	Name, Start, End string
}

const dateLayout = "2006-01-02"

func parseDate(s string) (time.Time, error) {
	d, err := time.Parse(dateLayout, s)
	if err != nil || d.Format(dateLayout) != s {
		return d, fmt.Errorf("%w: %q is not a date (YYYY-MM-DD)", ErrInvalid, s)
	}
	return d, nil
}

func nextDay(s string) string {
	d, _ := time.Parse(dateLayout, s)
	return d.AddDate(0, 0, 1).Format(dateLayout)
}

// CreatePeriod adds a period right before the first or right after the
// last, so periods never overlap or leave gaps. The caller needs PermAdmin.
func (t *Tracker) CreatePeriod(ctx context.Context, np NewPeriod) (Period, error) {
	p := Period{Name: strings.TrimSpace(np.Name), Start: np.Start, End: np.End}
	if err := t.can(ctx, t.db, PermAdmin, authz.All); err != nil {
		return p, err
	}
	if p.Name == "" || len(p.Name) > 80 {
		return p, fmt.Errorf("%w: a period needs a name of 1-80 bytes", ErrInvalid)
	}
	start, err := parseDate(p.Start)
	if err != nil {
		return p, err
	}
	end, err := parseDate(p.End)
	if err != nil {
		return p, err
	}
	if end.Before(start) {
		return p, fmt.Errorf("%w: a period ends on or after its start", ErrInvalid)
	}
	err = t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		var first, last string
		if err := tx.QueryRowContext(ctx, t.q(`SELECT COALESCE(MIN(start_date), ''), COALESCE(MAX(end_date), '') FROM tracker_periods WHERE tenant_id = $1`),
			tenantID).Scan(&first, &last); err != nil {
			return err
		}
		if first != "" && p.Start != nextDay(last) && nextDay(p.End) != first {
			return fmt.Errorf("%w: a new period starts on %s or ends the day before %s", ErrInvalid, nextDay(last), first)
		}
		p.ID = newID("per_")
		_, err := tx.ExecContext(ctx, t.q(`INSERT INTO tracker_periods (tenant_id, id, name, start_date, end_date, created_ms) VALUES ($1, $2, $3, $4, $5, $6)`),
			tenantID, p.ID, p.Name, p.Start, p.End, t.millis())
		return err
	})
	return p, err
}

// RenamePeriod renames a period. The caller needs PermAdmin.
func (t *Tracker) RenamePeriod(ctx context.Context, id, name string) (Period, error) {
	name = strings.TrimSpace(name)
	if err := t.can(ctx, t.db, PermAdmin, authz.All); err != nil {
		return Period{}, err
	}
	if name == "" || len(name) > 80 {
		return Period{}, fmt.Errorf("%w: a period needs a name of 1-80 bytes", ErrInvalid)
	}
	var p Period
	err := t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		res, err := tx.ExecContext(ctx, t.q(`UPDATE tracker_periods SET name = $1 WHERE tenant_id = $2 AND id = $3`), name, tenantID, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		p, err = t.period(ctx, tx, tenantID, id)
		return err
	})
	return p, err
}

// DeletePeriod deletes the first or the last period, if no task targets
// it. The caller needs PermAdmin.
func (t *Tracker) DeletePeriod(ctx context.Context, id string) error {
	if err := t.can(ctx, t.db, PermAdmin, authz.All); err != nil {
		return err
	}
	return t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		p, err := t.period(ctx, tx, tenantID, id)
		if err != nil {
			return err
		}
		var before, after, used int
		if err := tx.QueryRowContext(ctx, t.q(`SELECT
	(SELECT COUNT(*) FROM tracker_periods WHERE tenant_id = $1 AND start_date < $2),
	(SELECT COUNT(*) FROM tracker_periods WHERE tenant_id = $3 AND start_date > $4),
	(SELECT COUNT(*) FROM tracker_tasks WHERE tenant_id = $5 AND period_id = $6)`),
			tenantID, p.Start, tenantID, p.Start, tenantID, id).Scan(&before, &after, &used); err != nil {
			return err
		}
		if before > 0 && after > 0 {
			return fmt.Errorf("%w: only the first or the last period can go, so no gap opens", ErrInvalid)
		}
		if used > 0 {
			return fmt.Errorf("%w: %d tasks target %s", ErrConflict, used, p.Name)
		}
		if _, err := tx.ExecContext(ctx, t.q(`DELETE FROM tracker_period_starts WHERE tenant_id = $1 AND period_id = $2`), tenantID, id); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, t.q(`DELETE FROM tracker_periods WHERE tenant_id = $1 AND id = $2`), tenantID, id)
		return err
	})
}

// Periods lists the tenant's periods by start. Every member sees them.
func (t *Tracker) Periods(ctx context.Context) ([]Period, error) {
	if err := t.ensure(ctx); err != nil {
		return nil, err
	}
	rows, err := t.db.QueryContext(ctx, t.q(`SELECT id, name, start_date, end_date, started_ms FROM tracker_periods WHERE tenant_id = $1 ORDER BY start_date`),
		tenant.From(ctx))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Period{}
	for rows.Next() {
		p, err := scanPeriod(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func scanPeriod(s scanner) (Period, error) {
	var p Period
	var started int64
	err := s.Scan(&p.ID, &p.Name, &p.Start, &p.End, &started)
	if started != 0 {
		p.Started = time.UnixMilli(started).UTC()
	}
	return p, err
}

func (t *Tracker) period(ctx context.Context, q querier, tenantID, id string) (Period, error) {
	p, err := scanPeriod(q.QueryRowContext(ctx, t.q(`SELECT id, name, start_date, end_date, started_ms FROM tracker_periods WHERE tenant_id = $1 AND id = $2`),
		tenantID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, err
}

// checkPlan validates a target period and planned dates. A due date past
// the period's end is allowed (the plan flags it).
func (t *Tracker) checkPlan(ctx context.Context, q querier, tenantID, periodID, start, due string) error {
	if periodID != "" {
		if _, err := t.period(ctx, q, tenantID, periodID); errors.Is(err, ErrNotFound) {
			return fmt.Errorf("%w: no period %s", ErrInvalid, periodID)
		} else if err != nil {
			return err
		}
	}
	for _, d := range []string{start, due} {
		if d != "" {
			if _, err := parseDate(d); err != nil {
				return err
			}
		}
	}
	if start != "" && due != "" && due < start {
		return fmt.Errorf("%w: due %s is before start %s", ErrInvalid, due, start)
	}
	return nil
}

// plan applies the patch's period and dates. A new period starts a new
// interval; dates don't.
func (u *update) plan(ctx context.Context, p Patch) error {
	period, start, due := u.cur.PeriodID, u.cur.Start, u.cur.Due
	if p.PeriodID != nil {
		period = *p.PeriodID
	}
	if p.Start != nil {
		start = *p.Start
	}
	if p.Due != nil {
		due = *p.Due
	}
	if period == u.cur.PeriodID && start == u.cur.Start && due == u.cur.Due {
		return nil
	}
	if err := u.t.checkPlan(ctx, u.tx, u.tenantID, period, start, due); err != nil {
		return err
	}
	for _, c := range []struct {
		field, column string
		cur           *string
		to            string
		state         bool
	}{{"period", "period_id", &u.cur.PeriodID, period, true}, {"start", "start_date", &u.cur.Start, start, false}, {"due", "due_date", &u.cur.Due, due, false}} {
		if *c.cur == c.to {
			continue
		}
		if err := u.set(ctx, c.column, c.to); err != nil {
			return err
		}
		from := *c.cur
		*c.cur = c.to
		if err := u.record(ctx, c.field, from, c.to, c.state); err != nil {
			return err
		}
	}
	return nil
}

// ProjectLoad is a project's share of a period: what is committed, what is
// done, and an advisory capacity from the points it finished in up to
// three earlier periods, per day, times this period's days (0 without
// history).
type ProjectLoad struct {
	ProjectID                 string
	Tasks                     int
	Committed, Done, Capacity float64
}

// PeriodPlan is a period's planning view as the caller may see it.
type PeriodPlan struct {
	Period   Period
	Tasks    []Task
	Projects []ProjectLoad
	// Late marks tasks due after the period ends.
	Late map[string]bool
}

const capacityPeriods = 3

// Plan returns the tasks targeting a period that the caller can see, with
// committed points and capacity per project.
func (t *Tracker) Plan(ctx context.Context, periodID string) (PeriodPlan, error) {
	var plan PeriodPlan
	if err := t.ensure(ctx); err != nil {
		return plan, err
	}
	tenantID := tenant.From(ctx)
	p, err := t.period(ctx, t.db, tenantID, periodID)
	if err != nil {
		return plan, err
	}
	plan.Period, plan.Late = p, map[string]bool{}
	if plan.Tasks, err = t.List(ctx, ListOptions{Filter: Filter{Field: FieldPeriod, Values: []string{periodID}}, Limit: 2001}); err != nil {
		return plan, err
	}
	loads := map[string]*ProjectLoad{}
	var order []string
	for _, task := range plan.Tasks {
		l := loads[task.ProjectID]
		if l == nil {
			l = &ProjectLoad{ProjectID: task.ProjectID}
			loads[task.ProjectID] = l
			order = append(order, task.ProjectID)
		}
		l.Tasks++
		l.Committed += task.Estimate
		if task.Category == Done {
			l.Done += task.Estimate
		}
		if task.Due != "" && task.Due > p.End {
			plan.Late[task.ID] = true
		}
	}
	throughput, days, err := t.throughput(ctx, tenantID, p)
	if err != nil {
		return plan, err
	}
	length := daysIn(p)
	for _, id := range order {
		l := loads[id]
		if days > 0 {
			l.Capacity = throughput[id] / float64(days) * float64(length)
		}
		plan.Projects = append(plan.Projects, *l)
	}
	return plan, nil
}

func daysIn(p Period) int {
	s, _ := time.Parse(dateLayout, p.Start)
	e, _ := time.Parse(dateLayout, p.End)
	return int(e.Sub(s).Hours()/24) + 1
}

// throughput sums, per project, the points of tasks first done during up
// to capacityPeriods periods before p, and returns their days.
func (t *Tracker) throughput(ctx context.Context, tenantID string, p Period) (map[string]float64, int, error) {
	rows, err := t.db.QueryContext(ctx, t.q(`SELECT id, name, start_date, end_date, started_ms FROM tracker_periods
WHERE tenant_id = $1 AND end_date < $2 ORDER BY start_date DESC LIMIT `+strconv.Itoa(capacityPeriods)), tenantID, p.Start)
	if err != nil {
		return nil, 0, err
	}
	var earlier []Period
	for rows.Next() {
		e, err := scanPeriod(rows)
		if err != nil {
			_ = rows.Close()
			return nil, 0, err
		}
		earlier = append(earlier, e)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil || len(earlier) == 0 {
		return nil, 0, err
	}
	days := 0
	for _, e := range earlier {
		days += daysIn(e)
	}
	from, _ := time.Parse(dateLayout, earlier[len(earlier)-1].Start)
	to, _ := time.Parse(dateLayout, nextDay(earlier[0].End))
	rows, err = t.db.QueryContext(ctx, t.q(`SELECT i.project_id, SUM(i.estimate) FROM tracker_intervals i
WHERE i.tenant_id = $1 AND i.category = 'done' AND i.from_ms >= $2 AND i.from_ms < $3
AND NOT EXISTS (SELECT 1 FROM tracker_intervals e WHERE e.tenant_id = i.tenant_id AND e.task_id = i.task_id AND e.category = 'done' AND e.from_seq < i.from_seq)
GROUP BY i.project_id`), tenantID, from.UnixMilli(), to.UnixMilli())
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]float64{}
	for rows.Next() {
		var id string
		var pts float64
		if err := rows.Scan(&id, &pts); err != nil {
			return nil, 0, err
		}
		out[id] = pts
	}
	return out, days, rows.Err()
}

// StartEntry is a task that was in a period when it started.
type StartEntry struct {
	TaskID, ProjectID string
	Estimate          float64
}

// RecordPeriodStarts records, once, which tasks target each period that
// has started by now and not yet ended. It returns the rows written. The
// hourly tracker-period-start job runs it for every tenant. A period added
// after its start date is left to an admin (TakePeriodStart): what
// targets it so soon after it was added isn't its plan.
func (t *Tracker) RecordPeriodStarts(ctx context.Context, now time.Time) (int, error) {
	today := now.UTC().Format(dateLayout)
	n := 0
	err := t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		rows, err := tx.QueryContext(ctx, t.q(`SELECT id, start_date, created_ms FROM tracker_periods WHERE tenant_id = $1 AND started_ms = 0 AND start_date <= $2 AND end_date >= $3`),
			tenantID, today, today)
		if err != nil {
			return err
		}
		var ids []string
		for rows.Next() {
			var id, start string
			var created int64
			if err := rows.Scan(&id, &start, &created); err != nil {
				_ = rows.Close()
				return err
			}
			if created != 0 && time.UnixMilli(created).UTC().Format(dateLayout) > start {
				continue
			}
			ids = append(ids, id)
		}
		_ = rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, id := range ids {
			added, err := t.recordStart(ctx, tx, tenantID, id, now)
			if err != nil {
				return err
			}
			n += added
		}
		return nil
	})
	return n, err
}

// TakePeriodStart takes (or retakes) a started period's start record now,
// replacing any earlier one: for a period added after it started, or a
// record taken too early. The caller needs PermAdmin.
func (t *Tracker) TakePeriodStart(ctx context.Context, periodID string) (Period, error) {
	if err := t.can(ctx, t.db, PermAdmin, authz.All); err != nil {
		return Period{}, err
	}
	now := t.now()
	var p Period
	err := t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		var err error
		if p, err = t.period(ctx, tx, tenantID, periodID); err != nil {
			return err
		}
		if p.Start > now.UTC().Format(dateLayout) {
			return fmt.Errorf("%w: %s starts on %s", ErrInvalid, p.Name, p.Start)
		}
		if _, err := tx.ExecContext(ctx, t.q(`DELETE FROM tracker_period_starts WHERE tenant_id = $1 AND period_id = $2`), tenantID, periodID); err != nil {
			return err
		}
		if _, err := t.recordStart(ctx, tx, tenantID, periodID, now); err != nil {
			return err
		}
		p, err = t.period(ctx, tx, tenantID, periodID)
		return err
	})
	return p, err
}

// recordStart records which tasks target a period now and marks it
// started. It returns the rows written.
func (t *Tracker) recordStart(ctx context.Context, tx *sql.Tx, tenantID, periodID string, now time.Time) (int, error) {
	res, err := tx.ExecContext(ctx, t.q(`INSERT INTO tracker_period_starts (tenant_id, period_id, task_id, project_id, estimate)
SELECT tenant_id, CAST($1 AS TEXT), id, project_id, estimate FROM tracker_tasks WHERE tenant_id = $2 AND period_id = $3 AND archived_ms = 0`),
		periodID, tenantID, periodID)
	if err != nil {
		return 0, err
	}
	added, _ := res.RowsAffected()
	if _, err := tx.ExecContext(ctx, t.q(`UPDATE tracker_periods SET started_ms = $1 WHERE tenant_id = $2 AND id = $3`), now.UnixMilli(), tenantID, periodID); err != nil {
		return 0, err
	}
	return int(added), nil
}

// PeriodStart returns the period-start record as the caller may see it.
func (t *Tracker) PeriodStart(ctx context.Context, periodID string) ([]StartEntry, error) {
	if err := t.ensure(ctx); err != nil {
		return nil, err
	}
	tenantID := tenant.From(ctx)
	if _, err := t.period(ctx, t.db, tenantID, periodID); err != nil {
		return nil, err
	}
	scopes, all, err := t.az.Scopes(ctx, PermView)
	if err != nil {
		return nil, err
	}
	rows, err := t.db.QueryContext(ctx, t.q(`SELECT task_id, project_id, estimate FROM tracker_period_starts WHERE tenant_id = $1 AND period_id = $2 ORDER BY task_id`),
		tenantID, periodID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []StartEntry{}
	for rows.Next() {
		var e StartEntry
		if err := rows.Scan(&e.TaskID, &e.ProjectID, &e.Estimate); err != nil {
			return nil, err
		}
		if all || slices.Contains(scopes, projectScope(e.ProjectID)) {
			out = append(out, e)
		}
	}
	return out, rows.Err()
}

// periodStartsAll runs RecordPeriodStarts for every tenant.
func (t *Tracker) periodStartsAll(ctx context.Context) error {
	ids, err := t.tenants(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, id := range ids {
		if _, err := t.RecordPeriodStarts(tenant.With(ctx, id), time.UnixMilli(t.millis())); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
