package tracker

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/iszla/tegel/modules/tenant"
)

// Column is a board column: one or more statuses.
type Column struct {
	Name     string   `json:"name"`
	Statuses []string `json:"statuses"`
}

// Row groupings a board can use.
const (
	GroupNone     = ""
	GroupAssignee = "assignee"
	GroupParent   = "parent"
	GroupType     = "type"
)

// Board is a saved filter plus columns. It belongs to a project (who may
// see and change it), and its filter may span any projects.
type Board struct {
	ID, ProjectID, Name string
	Filter              Filter
	Columns             []Column
	GroupBy             string
	// DoneDays hides done tasks not updated for this many days; 0 shows
	// them all.
	DoneDays int
}

// NewBoard is what CreateBoard needs. DoneDays defaults to 14.
type NewBoard struct {
	ProjectID, Name string
	Filter          Filter
	Columns         []Column
	GroupBy         string
	DoneDays        int
}

const (
	maxColumns      = 20
	defaultDoneDays = 14
	maxBoardCards   = 2000
)

// CreateBoard creates a board. The caller needs PermManage on its project.
func (t *Tracker) CreateBoard(ctx context.Context, nb NewBoard) (Board, error) {
	if nb.DoneDays == 0 {
		nb.DoneDays = defaultDoneDays
	}
	b := Board{ID: newID("brd_"), ProjectID: nb.ProjectID, Name: strings.TrimSpace(nb.Name), Filter: nb.Filter, Columns: nb.Columns, GroupBy: nb.GroupBy, DoneDays: nb.DoneDays}
	if err := t.can(ctx, t.db, PermManage, projectScope(b.ProjectID)); err != nil {
		return Board{}, err
	}
	if err := t.validBoard(ctx, b); err != nil {
		return Board{}, err
	}
	err := t.tx(ctx, func(tx *sql.Tx, tenantID string) error { return t.insertBoard(ctx, tx, tenantID, b) })
	return b, err
}

func (t *Tracker) insertBoard(ctx context.Context, tx *sql.Tx, tenantID string, b Board) error {
	filter, columns, err := boardJSON(b)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, t.q(`INSERT INTO tracker_boards (tenant_id, id, project_id, name, filter, columns, group_by, done_days, created_ms)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`), tenantID, b.ID, b.ProjectID, b.Name, filter, columns, b.GroupBy, b.DoneDays, t.millis())
	return err
}

func boardJSON(b Board) (string, string, error) {
	filter, err := json.Marshal(b.Filter)
	if err != nil {
		return "", "", err
	}
	columns, err := json.Marshal(b.Columns)
	return string(filter), string(columns), err
}

// defaultBoard is a new project's board: its tasks, a column per status.
func (t *Tracker) defaultBoard(ctx context.Context, tx *sql.Tx, tenantID string, p Project) error {
	rows, err := tx.QueryContext(ctx, t.q(`SELECT id, name FROM tracker_statuses WHERE tenant_id = $1 ORDER BY position, id`), tenantID)
	if err != nil {
		return err
	}
	var columns []Column
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			_ = rows.Close()
			return err
		}
		columns = append(columns, Column{Name: name, Statuses: []string{id}})
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	return t.insertBoard(ctx, tx, tenantID, Board{
		ID: newID("brd_"), ProjectID: p.ID, Name: p.Name, Filter: Filter{Field: FieldProject, Values: []string{p.ID}},
		Columns: columns, DoneDays: defaultDoneDays,
	})
}

func (t *Tracker) validBoard(ctx context.Context, b Board) error {
	var errs []error
	if b.Name == "" {
		errs = append(errs, errors.New("empty name"))
	}
	if len(b.Columns) == 0 || len(b.Columns) > maxColumns {
		errs = append(errs, fmt.Errorf("a board needs 1-%d columns", maxColumns))
	}
	switch b.GroupBy {
	case GroupNone, GroupAssignee, GroupParent, GroupType:
	default:
		errs = append(errs, fmt.Errorf("unknown grouping %q", b.GroupBy))
	}
	if b.DoneDays < 0 {
		errs = append(errs, errors.New("done_days can't be negative"))
	}
	statuses, err := t.Statuses(ctx)
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for _, s := range statuses {
		known[s.ID] = true
	}
	used := map[string]bool{}
	for _, c := range b.Columns {
		if strings.TrimSpace(c.Name) == "" || len(c.Statuses) == 0 {
			errs = append(errs, errors.New("every column needs a name and a status"))
		}
		for _, s := range c.Statuses {
			switch {
			case !known[s]:
				errs = append(errs, fmt.Errorf("no status %s", s))
			case used[s]:
				errs = append(errs, fmt.Errorf("status %s is in two columns", s))
			}
			used[s] = true
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("%w: %w", ErrInvalid, errors.Join(errs...))
	}
	sb := &sqlBuilder{t: t, tenantID: tenant.From(ctx)}
	_, err = sb.compile(ctx, b.Filter, 0)
	return err
}

// Boards lists the boards of projects the caller can view, by project
// key, then name.
func (t *Tracker) Boards(ctx context.Context) ([]Board, error) {
	projects, err := t.Projects(ctx, false)
	if err != nil {
		return nil, err
	}
	out := []Board{}
	if len(projects) == 0 {
		return out, nil
	}
	ids := make([]string, len(projects))
	order := map[string]int{}
	for i, p := range projects {
		ids[i] = p.ID
		order[p.ID] = i
	}
	b := &sqlBuilder{t: t}
	query := `SELECT id, project_id, name, filter, columns, group_by, done_days FROM tracker_boards WHERE tenant_id = ` + b.arg(tenant.From(ctx)) +
		` AND project_id IN (` + b.args(ids) + `) ORDER BY name, id`
	rows, err := t.db.QueryContext(ctx, t.q(b.number(query)), b.values...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		bd, err := scanBoard(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, bd)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// By the projects' order (their keys), stable within a project.
	sorted := make([]Board, 0, len(out))
	for _, p := range projects {
		for _, bd := range out {
			if bd.ProjectID == p.ID {
				sorted = append(sorted, bd)
			}
		}
	}
	return sorted, nil
}

// Board returns a board the caller can view.
func (t *Tracker) Board(ctx context.Context, id string) (Board, error) {
	if err := t.ensure(ctx); err != nil {
		return Board{}, err
	}
	b, err := scanBoard(t.db.QueryRowContext(ctx, t.q(`SELECT id, project_id, name, filter, columns, group_by, done_days FROM tracker_boards
WHERE tenant_id = $1 AND id = $2`), tenant.From(ctx), id))
	if errors.Is(err, sql.ErrNoRows) {
		return Board{}, ErrNotFound
	}
	if err != nil {
		return Board{}, err
	}
	if t.can(ctx, t.db, PermView, projectScope(b.ProjectID)) != nil {
		return Board{}, ErrNotFound
	}
	return b, nil
}

func scanBoard(s scanner) (Board, error) {
	var b Board
	var filter, columns string
	if err := s.Scan(&b.ID, &b.ProjectID, &b.Name, &filter, &columns, &b.GroupBy, &b.DoneDays); err != nil {
		return b, err
	}
	if err := json.Unmarshal([]byte(filter), &b.Filter); err != nil {
		return b, err
	}
	return b, json.Unmarshal([]byte(columns), &b.Columns)
}

// UpdateBoard saves b (its project can't change). The caller needs
// PermManage on its project.
func (t *Tracker) UpdateBoard(ctx context.Context, b Board) error {
	cur, err := t.Board(ctx, b.ID)
	if err != nil {
		return err
	}
	if err := t.can(ctx, t.db, PermManage, projectScope(cur.ProjectID)); err != nil {
		return err
	}
	b.ProjectID, b.Name = cur.ProjectID, strings.TrimSpace(b.Name)
	if err := t.validBoard(ctx, b); err != nil {
		return err
	}
	filter, columns, err := boardJSON(b)
	if err != nil {
		return err
	}
	return t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		if _, err := tx.ExecContext(ctx, t.q(`UPDATE tracker_boards SET name = $1, filter = $2, columns = $3, group_by = $4, done_days = $5
WHERE tenant_id = $6 AND id = $7`), b.Name, filter, columns, b.GroupBy, b.DoneDays, tenantID, b.ID); err != nil {
			return err
		}
		return t.announceBoard(ctx, tx, b)
	})
}

// DeleteBoard deletes a board. The caller needs PermManage on its project.
func (t *Tracker) DeleteBoard(ctx context.Context, id string) error {
	b, err := t.Board(ctx, id)
	if err != nil {
		return err
	}
	if err := t.can(ctx, t.db, PermManage, projectScope(b.ProjectID)); err != nil {
		return err
	}
	return t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		if _, err := tx.ExecContext(ctx, t.q(`DELETE FROM tracker_boards WHERE tenant_id = $1 AND id = $2`), tenantID, id); err != nil {
			return err
		}
		return t.announceBoard(ctx, tx, b)
	})
}

// ViewColumn is a column with its cards. Fallback columns hold tasks whose
// status isn't on the board, by category, so nothing disappears.
type ViewColumn struct {
	Column
	Fallback bool
	Cards    []Task
}

// View is everything a board screen shows, in one request.
type View struct {
	Board   Board
	Columns []ViewColumn
	// Seq is the live sequence the view is current to: connect with
	// since=Seq to miss nothing.
	Seq int64
	// Truncated is true when the board had more cards than it shows.
	Truncated bool
}

// BoardView returns a board with its cards.
func (t *Tracker) BoardView(ctx context.Context, id string) (View, error) {
	b, err := t.Board(ctx, id)
	if err != nil {
		return View{}, err
	}
	var v View
	v.Board = b
	if t.live != nil {
		if v.Seq, err = t.live.Seq(ctx); err != nil {
			return View{}, err
		}
	}
	o := ListOptions{Filter: b.Filter, Limit: maxBoardCards + 1}
	if b.DoneDays > 0 {
		o.DoneSince = time.UnixMilli(t.millis()).Add(-time.Duration(b.DoneDays) * 24 * time.Hour)
	}
	tasks, err := t.List(ctx, o)
	if err != nil {
		return View{}, err
	}
	if len(tasks) > maxBoardCards {
		tasks, v.Truncated = tasks[:maxBoardCards], true
	}
	column := map[string]int{}
	for i, c := range b.Columns {
		v.Columns = append(v.Columns, ViewColumn{Column: c, Cards: []Task{}})
		for _, s := range c.Statuses {
			column[s] = i
		}
	}
	fallback := map[Category]int{}
	for _, task := range tasks {
		i, ok := column[task.StatusID]
		if !ok {
			if i, ok = fallback[task.Category]; !ok {
				i = len(v.Columns)
				fallback[task.Category] = i
				v.Columns = append(v.Columns, ViewColumn{Name: categoryNames[task.Category] + " (not on the board)", Fallback: true, Cards: []Task{}})
			}
			v.Columns[i].Statuses = appendNew(v.Columns[i].Statuses, task.StatusID)
		}
		v.Columns[i].Cards = append(v.Columns[i].Cards, task)
	}
	return v, nil
}

var categoryNames = map[Category]string{ //nolint:gochecknoglobals // a fixed lookup table
	ToDo: "To do", InProgress: "In progress", Blocked: "Blocked", Done: "Done",
}

func appendNew(list []string, s string) []string {
	if slices.Contains(list, s) {
		return list
	}
	return append(list, s)
}
