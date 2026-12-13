package tracker

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/iszla/tegel/modules/tenant"
)

// Filter selects tasks. A leaf has a Field and Values (any of them
// matches); an inner node has Op "and", "or" or "not" (one child) and
// Children. The zero Filter matches everything. Boards, lists, reports and
// saved views all use it; the UI builds it from chips.
type Filter struct {
	Op       string   `json:"op,omitempty"`
	Children []Filter `json:"children,omitempty"`
	Field    string   `json:"field,omitempty"`
	Values   []string `json:"values,omitempty"`
}

// Fields a leaf can filter on.
const (
	FieldProject      = "project"       // project ids
	FieldType         = "type"          // type ids
	FieldStatus       = "status"        // status ids
	FieldCategory     = "category"      // categories
	FieldAssignee     = "assignee"      // user ids; "" is unassigned
	FieldReporter     = "reporter"      // user ids
	FieldParent       = "parent"        // task ids or keys; "" is top level
	FieldDescendantOf = "descendant_of" // task ids or keys, in any project
	FieldText         = "text"          // every word must appear in the title or description
	FieldID           = "id"            // task ids
	FieldLabel        = "label"         // labels; a task matches with any of them
	FieldPeriod       = "period"        // target period ids; "" is no period
	FieldArchived     = "archived"      // "yes" or "no"; only with ListOptions.Archived
	// "field:<id>" filters on a custom field's values; "" is empty.
)

const (
	maxFilterDepth  = 8
	maxFilterValues = 500 // per leaf
	// A whole tree's budget: each parent or descendant_of value costs a
	// lookup, each text word a LIKE over every task.
	maxFilterNodes       = 100
	maxFilterTotalValues = 1000 // text leaves count words instead
	maxFilterWords       = 20
)

// ListOptions says which tasks List returns.
type ListOptions struct {
	Filter Filter
	// Archived includes archived tasks.
	Archived bool
	// DoneSince leaves out done tasks last updated before it (zero: keep
	// them all).
	DoneSince time.Time
	// Limit defaults to 500, at most 2001.
	Limit  int
	Offset int
}

// List returns the tasks the caller can see that match o, most recently
// updated first, with their progress.
func (t *Tracker) List(ctx context.Context, o ListOptions) ([]Task, error) {
	if err := t.ensure(ctx); err != nil {
		return nil, err
	}
	tenantID := tenant.From(ctx)
	scopes, all, err := t.az.Scopes(ctx, PermView)
	if err != nil {
		return nil, err
	}
	fb := &sqlBuilder{t: t, tenantID: tenantID}
	where, err := fb.compile(ctx, o.Filter, 0)
	if err != nil {
		return nil, err
	}
	b := &sqlBuilder{t: t, tenantID: tenantID}
	query := `SELECT ` + taskColumns + ` ` + taskFrom + ` WHERE t.tenant_id = ` + b.arg(tenantID)
	if !o.Archived {
		query += ` AND t.archived_ms = 0`
	}
	if !o.DoneSince.IsZero() {
		query += ` AND (s.category <> 'done' OR t.updated_ms >= ` + b.arg(o.DoneSince.UnixMilli()) + `)`
	}
	if !all {
		ids := projectIDs(scopes)
		if len(ids) == 0 {
			return []Task{}, nil
		}
		query += ` AND t.project_id IN (` + b.args(ids) + `)`
	}
	if where != "" {
		query += ` AND (` + where + `)`
		b.values = append(b.values, fb.values...)
	}
	limit := o.Limit
	if limit <= 0 {
		limit = 500
	}
	limit = min(limit, maxBoardCards+1)
	query += fmt.Sprintf(` ORDER BY t.updated_ms DESC, t.id LIMIT %d OFFSET %d`, limit, max(o.Offset, 0))
	rows, err := t.db.QueryContext(ctx, t.q(b.number(query)), b.values...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Task{}
	for rows.Next() {
		r, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r.Task)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := t.progressOf(ctx, out, scopes, all); err != nil {
		return nil, err
	}
	if err := t.decorate(ctx, t.db, tenantID, out); err != nil {
		return nil, err
	}
	return out, t.hideParents(ctx, t.db, tenantID, out, t.az)
}

// progressOf fills the progress of tasks with one query.
func (t *Tracker) progressOf(ctx context.Context, tasks []Task, scopes []string, all bool) error {
	if len(tasks) == 0 {
		return nil
	}
	index := map[string]*Task{}
	ids := make([]string, 0, len(tasks))
	for i := range tasks {
		tasks[i].Progress = Progress{ByCategory: map[Category]int{}}
		index[tasks[i].ID] = &tasks[i]
		ids = append(ids, tasks[i].ID)
	}
	visible := map[string]bool{}
	for _, s := range scopes {
		visible[s] = true
	}
	b := &sqlBuilder{t: t}
	query := `SELECT ancestor_id, project_id, category, count, points FROM tracker_rollups WHERE tenant_id = ` + b.arg(tenant.From(ctx)) +
		` AND count <> 0 AND ancestor_id IN (` + b.args(ids) + `)`
	rows, err := t.db.QueryContext(ctx, t.q(b.number(query)), b.values...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, project string
		var cat Category
		var n int
		var points float64
		if err := rows.Scan(&id, &project, &cat, &n, &points); err != nil {
			return err
		}
		p := &index[id].Progress
		if !all && !visible[projectScope(project)] {
			p.Hidden += n
			continue
		}
		p.Total += n
		p.Points += points
		p.ByCategory[cat] += n
		if cat == Done {
			p.Done += n
			p.DonePoints += points
		}
	}
	return rows.Err()
}

// sqlBuilder collects arguments; placeholders are written as "\x00" and
// numbered in order at the end, so they always appear in argument order.
type sqlBuilder struct {
	t        *Tracker
	tenantID string
	values   []any
	view     *fieldView // loaded by the first custom field leaf
}

// filterCost is what a filter tree costs: its nodes, its values (each
// parent or descendant_of value is a lookup) and its text words (each a
// LIKE over every task).
type filterCost struct{ nodes, values, words int }

func (c *filterCost) add(f Filter, depth int) {
	if depth > maxFilterDepth {
		return // compile refuses it
	}
	c.nodes++
	if f.Field == FieldText {
		for _, v := range f.Values {
			c.words += len(strings.Fields(v))
		}
	} else {
		c.values += len(f.Values)
	}
	for _, ch := range f.Children {
		c.add(ch, depth+1)
	}
}

// checkBudget refuses a filter tree over the budget, before any lookup.
func checkBudget(f Filter) error {
	var c filterCost
	c.add(f, 0)
	switch {
	case c.nodes > maxFilterNodes:
		return fmt.Errorf("%w: a filter has at most %d parts", ErrInvalid, maxFilterNodes)
	case c.values > maxFilterTotalValues:
		return fmt.Errorf("%w: a filter has at most %d values", ErrInvalid, maxFilterTotalValues)
	case c.words > maxFilterWords:
		return refuse("search_words", "Max", maxFilterWords)
	}
	return nil
}

func (b *sqlBuilder) arg(v any) string {
	b.values = append(b.values, v)
	return "\x00"
}

func (b *sqlBuilder) args(vs []string) string {
	parts := make([]string, len(vs))
	for i, v := range vs {
		parts[i] = b.arg(v)
	}
	return strings.Join(parts, ", ")
}

func (b *sqlBuilder) number(query string) string {
	var out strings.Builder
	n := 0
	for _, r := range query {
		if r == 0 {
			n++
			fmt.Fprintf(&out, "$%d", n)
			continue
		}
		out.WriteRune(r)
	}
	return out.String()
}

func (b *sqlBuilder) compile(ctx context.Context, f Filter, depth int) (string, error) {
	if depth > maxFilterDepth {
		return "", fmt.Errorf("%w: filter nested too deep", ErrInvalid)
	}
	if depth == 0 {
		if err := checkBudget(f); err != nil {
			return "", err
		}
	}
	if f.Field == "" {
		var parts []string
		for _, c := range f.Children {
			p, err := b.compile(ctx, c, depth+1)
			if err != nil {
				return "", err
			}
			if p == "" {
				p = "1 = 1"
			}
			parts = append(parts, "("+p+")")
		}
		switch f.Op {
		case "", "and":
			return strings.Join(parts, " AND "), nil
		case "or":
			if len(parts) == 0 {
				return "1 = 0", nil
			}
			return strings.Join(parts, " OR "), nil
		case "not":
			if len(parts) != 1 {
				return "", fmt.Errorf("%w: not takes one child", ErrInvalid)
			}
			return "NOT " + parts[0], nil
		}
		return "", fmt.Errorf("%w: unknown op %q", ErrInvalid, f.Op)
	}
	if len(f.Values) == 0 || len(f.Values) > maxFilterValues {
		return "", fmt.Errorf("%w: %s needs 1-%d values", ErrInvalid, f.Field, maxFilterValues)
	}
	if id, ok := strings.CutPrefix(f.Field, fieldFilterPre); ok {
		return b.compileField(ctx, id, f.Values)
	}
	switch f.Field {
	case FieldProject:
		return `t.project_id IN (` + b.args(f.Values) + `)`, nil
	case FieldID:
		return `t.id IN (` + b.args(f.Values) + `)`, nil
	case FieldType:
		return `t.type_id IN (` + b.args(f.Values) + `)`, nil
	case FieldStatus:
		return `t.status_id IN (` + b.args(f.Values) + `)`, nil
	case FieldCategory:
		return `s.category IN (` + b.args(f.Values) + `)`, nil
	case FieldAssignee:
		return `t.assignee_id IN (` + b.args(f.Values) + `)`, nil
	case FieldPeriod:
		return `t.period_id IN (` + b.args(f.Values) + `)`, nil
	case FieldArchived:
		return `CASE WHEN t.archived_ms <> 0 THEN 'yes' ELSE 'no' END IN (` + b.args(f.Values) + `)`, nil
	case FieldReporter:
		return `t.reporter_id IN (` + b.args(f.Values) + `)`, nil
	case FieldLabel:
		return `EXISTS (SELECT 1 FROM tracker_labels lb WHERE lb.tenant_id = t.tenant_id AND lb.task_id = t.id AND lb.label IN (` + b.args(f.Values) + `))`, nil
	case FieldParent, FieldDescendantOf:
		ids, err := b.taskIDs(ctx, f.Values)
		if err != nil {
			return "", err
		}
		if f.Field == FieldParent {
			return `t.parent_id IN (` + b.args(ids) + `)`, nil
		}
		return `EXISTS (SELECT 1 FROM tracker_closure c WHERE c.tenant_id = t.tenant_id AND c.descendant_id = t.id AND c.depth > 0
AND c.ancestor_id IN (` + b.args(ids) + `))`, nil
	case FieldText:
		var parts []string
		for _, v := range f.Values {
			for word := range strings.FieldsSeq(strings.ToLower(v)) {
				parts = append(parts, `t.search_text LIKE `+b.arg("%"+escapeLike(word)+"%")+` ESCAPE '\'`)
			}
		}
		if len(parts) == 0 {
			return "1 = 1", nil
		}
		return strings.Join(parts, " AND "), nil
	}
	return "", fmt.Errorf("%w: unknown field %q", ErrInvalid, f.Field)
}

// taskIDs resolves ids or keys to ids. "" stays "" (top level); tasks the
// caller can't see resolve to nothing, so they match nothing.
func (b *sqlBuilder) taskIDs(ctx context.Context, values []string) ([]string, error) {
	ids := []string{}
	for _, v := range values {
		if v == "" {
			ids = append(ids, "")
			continue
		}
		r, err := b.t.visible(ctx, b.t.db, b.tenantID, v)
		if err == nil {
			ids = append(ids, r.ID)
		} else if !errors.Is(err, ErrNotFound) {
			return nil, err
		}
	}
	if len(ids) == 0 {
		ids = append(ids, "\x01none")
	}
	return ids, nil
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}
