package tracker

import (
	"context"
	"database/sql"
	"encoding/csv"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/tenant"
)

// WorklogEntry is one person's time on one epic (TaskID) or on no epic in
// a project (TaskID "", ProjectID set) on one day.
type WorklogEntry struct {
	UserID, Day, TaskID, ProjectID string
	Minutes                        int
}

const maxWorklogDays = 366

// SetProjectWorklogs switches time logging on or off for a project. Time
// already logged stays. The caller needs PermManage on the project.
func (t *Tracker) SetProjectWorklogs(ctx context.Context, projectRef string, on bool) error {
	p, err := t.Project(ctx, projectRef)
	if err != nil {
		return err
	}
	if err := t.can(ctx, t.db, PermManage, projectScope(p.ID)); err != nil {
		return err
	}
	return t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		_, err := tx.ExecContext(ctx, t.q(`UPDATE tracker_projects SET worklogs = $1 WHERE tenant_id = $2 AND id = $3`), flag(on), tenantID, p.ID)
		return err
	})
}

// LogTime sets the caller's time on an epic (a task of a planning type),
// or on no epic in a project, for a day: one entry per person, epic and
// day, replaced by each call; 0 minutes removes it. The project must have
// worklogs on, and the caller needs PermEdit there.
func (t *Tracker) LogTime(ctx context.Context, e WorklogEntry) error {
	if _, err := parseDate(e.Day); err != nil {
		return err
	}
	if e.Minutes < 0 || e.Minutes > 24*60 {
		return refuse("day_hours")
	}
	if e.TaskID == "" && e.ProjectID == "" {
		return fmt.Errorf("%w: an epic or a project", ErrInvalid)
	}
	return t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		if e.TaskID != "" {
			r, err := t.visible(ctx, tx, tenantID, e.TaskID)
			if err != nil {
				return err
			}
			var planning int
			if err := tx.QueryRowContext(ctx, t.q(`SELECT planning FROM tracker_types WHERE tenant_id = $1 AND id = $2`), tenantID, r.TypeID).Scan(&planning); err != nil {
				return err
			}
			if planning == 0 {
				return refuse("worklog_task", "Task", r.Key)
			}
			e.TaskID, e.ProjectID = r.ID, r.ProjectID
		} else if err := t.visibleProject(ctx, tx, tenantID, e.ProjectID); err != nil {
			return err
		}
		if err := t.can(ctx, tx, PermEdit, projectScope(e.ProjectID)); err != nil {
			return err
		}
		var on int
		if err := tx.QueryRowContext(ctx, t.q(`SELECT worklogs FROM tracker_projects WHERE tenant_id = $1 AND id = $2`), tenantID, e.ProjectID).Scan(&on); err != nil {
			return err
		}
		if on == 0 {
			return refuse("worklogs_off")
		}
		if _, err := tx.ExecContext(ctx, t.q(`DELETE FROM tracker_worklogs WHERE tenant_id = $1 AND user_id = $2 AND day = $3 AND project_id = $4 AND task_id = $5`),
			tenantID, actor(ctx), e.Day, e.ProjectID, e.TaskID); err != nil || e.Minutes == 0 {
			return err
		}
		_, err := tx.ExecContext(ctx, t.q(`INSERT INTO tracker_worklogs (tenant_id, user_id, day, project_id, task_id, minutes, updated_ms) VALUES ($1, $2, $3, $4, $5, $6, $7)`),
			tenantID, actor(ctx), e.Day, e.ProjectID, e.TaskID, e.Minutes, t.millis())
		return err
	})
}

func checkRange(from, to string) error {
	f, err := parseDate(from)
	if err != nil {
		return err
	}
	l, err := parseDate(to)
	if err != nil {
		return err
	}
	if l.Before(f) || l.Sub(f) > maxWorklogDays*24*time.Hour {
		return refuse("range", "Max", maxWorklogDays)
	}
	return nil
}

// MyWorklogs returns the caller's entries from one day to another
// (inclusive) in projects they can see, by day.
func (t *Tracker) MyWorklogs(ctx context.Context, from, to string) ([]WorklogEntry, error) {
	if err := checkRange(from, to); err != nil {
		return nil, err
	}
	if err := t.ensure(ctx); err != nil {
		return nil, err
	}
	return t.worklogs(ctx, `user_id = $2 AND day >= $3 AND day <= $4`, actor(ctx), from, to)
}

// WorklogSummary returns everyone's entries in a project from one day to
// another (inclusive). The caller needs PermManage on the project.
func (t *Tracker) WorklogSummary(ctx context.Context, projectRef, from, to string) ([]WorklogEntry, error) {
	if err := checkRange(from, to); err != nil {
		return nil, err
	}
	p, err := t.Project(ctx, projectRef)
	if err != nil {
		return nil, err
	}
	if err := t.can(ctx, t.db, PermManage, projectScope(p.ID)); err != nil {
		return nil, err
	}
	return t.worklogs(ctx, `project_id = $2 AND day >= $3 AND day <= $4`, p.ID, from, to)
}

// worklogs reads entries matching where ($1 is the tenant), keeping those
// in projects the caller can view.
func (t *Tracker) worklogs(ctx context.Context, where string, args ...any) ([]WorklogEntry, error) {
	scopes, all, err := t.az.Scopes(ctx, PermView)
	if err != nil {
		return nil, err
	}
	rows, err := t.db.QueryContext(ctx, t.q(`SELECT user_id, day, task_id, project_id, minutes FROM tracker_worklogs
WHERE tenant_id = $1 AND `+where+` ORDER BY day, project_id, task_id DESC, user_id`), append([]any{tenant.From(ctx)}, args...)...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []WorklogEntry{}
	for rows.Next() {
		var e WorklogEntry
		if err := rows.Scan(&e.UserID, &e.Day, &e.TaskID, &e.ProjectID, &e.Minutes); err != nil {
			return nil, err
		}
		if all || slices.Contains(scopes, projectScope(e.ProjectID)) {
			out = append(out, e)
		}
	}
	return out, rows.Err()
}

// WorklogTotal is the minutes everyone logged on an epic, as anyone who
// sees it may know.
func (t *Tracker) WorklogTotal(ctx context.Context, taskRef string) (int, error) {
	if err := t.ensure(ctx); err != nil {
		return 0, err
	}
	tenantID := tenant.From(ctx)
	r, err := t.visible(ctx, t.db, tenantID, taskRef)
	if err != nil {
		return 0, err
	}
	var total int
	err = t.db.QueryRowContext(ctx, t.q(`SELECT COALESCE(SUM(minutes), 0) FROM tracker_worklogs WHERE tenant_id = $1 AND task_id = $2`), tenantID, r.ID).Scan(&total)
	return total, err
}

// moveWorklogs keeps an epic's time with it when it changes project.
func (t *Tracker) moveWorklogs(ctx context.Context, tx *sql.Tx, tenantID, taskID, projectID string) error {
	_, err := tx.ExecContext(ctx, t.q(`UPDATE tracker_worklogs SET project_id = $1 WHERE tenant_id = $2 AND task_id = $3`), projectID, tenantID, taskID)
	return err
}

// WriteWorklogCSV writes a project's worklogs (see WorklogSummary) as
// CSV: day, person, epic key and title, minutes and hours. Cells that a
// spreadsheet would read as a formula are prefixed with a quote.
func (t *Tracker) WriteWorklogCSV(ctx context.Context, w io.Writer, projectRef, from, to string) error {
	entries, err := t.WorklogSummary(ctx, projectRef, from, to)
	if err != nil {
		return err
	}
	var users, epics []string
	for _, e := range entries {
		users = append(users, e.UserID)
		if e.TaskID != "" {
			epics = append(epics, e.TaskID)
		}
	}
	names := map[string]auth.Person{}
	if len(users) > 0 {
		if names, err = t.ws.People.People(ctx, slices.Compact(slices.Sorted(slices.Values(users)))); err != nil {
			return err
		}
	}
	tasks := map[string]Task{}
	if len(epics) > 0 {
		list, err := t.List(ctx, ListOptions{Filter: Filter{Field: FieldID, Values: slices.Compact(slices.Sorted(slices.Values(epics)))}, Archived: true, Limit: 2001})
		if err != nil {
			return err
		}
		for _, task := range list {
			tasks[task.ID] = task
		}
	}
	cw := csv.NewWriter(w)
	texts := t.ws.Texts.For(ctx)
	head := []string{}
	for _, c := range []string{"day", "person", "epic", "epic_title", "minutes", "hours"} {
		head = append(head, texts.T("tracker.csv_"+c))
	}
	_ = cw.Write(head)
	for _, e := range entries {
		person := names[e.UserID].Name
		if person == "" {
			person = e.UserID
		}
		key, title := "", texts.T("tracker.csv_no_epic")
		if task, ok := tasks[e.TaskID]; ok {
			key, title = task.Key, task.Title
		} else if e.TaskID != "" {
			title = texts.T("tracker.csv_hidden")
		}
		_ = cw.Write([]string{e.Day, csvSafe(person), key, csvSafe(title), strconv.Itoa(e.Minutes), strconv.FormatFloat(float64(e.Minutes)/60, 'f', 2, 64)})
	}
	cw.Flush()
	return cw.Error()
}

func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}
