package tracker

import (
	"context"

	"github.com/iszla/tegel/modules/tenant"
)

// Category is what reports, rollups and boards spanning projects see of a
// status.
type Category string

// Categories.
const (
	ToDo       Category = "todo"
	InProgress Category = "in_progress"
	Blocked    Category = "blocked"
	Done       Category = "done"
)

// Valid reports whether c is one of the four categories.
func (c Category) Valid() bool {
	switch c {
	case ToDo, InProgress, Blocked, Done:
		return true
	}
	return false
}

// Type is a kind of task. A child's level is equal to or deeper (higher)
// than its parent's.
type Type struct {
	ID, Name, Icon, Color string
	Level                 int
	// Planning types show on the roadmap and in planning views.
	Planning bool
}

// Status is a tenant-wide status, mapped to a category.
type Status struct {
	ID, Name string
	Category Category
}

func defaultTypes() []Type {
	return []Type{
		{ID: "initiative", Name: "Initiative", Icon: "flag", Color: "#7c3aed", Level: 1, Planning: true},
		{ID: "epic", Name: "Epic", Icon: "bolt", Color: "#2563eb", Level: 2, Planning: true},
		{ID: "task", Name: "Task", Icon: "check", Color: "#16a34a", Level: 3},
		{ID: "bug", Name: "Bug", Icon: "bug", Color: "#dc2626", Level: 3},
		{ID: "subtask", Name: "Sub-task", Icon: "dot", Color: "#64748b", Level: 4},
	}
}

func defaultStatuses() []Status {
	return []Status{
		{ID: "todo", Name: "To do", Category: ToDo},
		{ID: "in-progress", Name: "In progress", Category: InProgress},
		{ID: "blocked", Name: "Blocked", Category: Blocked},
		{ID: "done", Name: "Done", Category: Done},
	}
}

// Types lists the tenant's types in order.
func (t *Tracker) Types(ctx context.Context) ([]Type, error) {
	if err := t.ensure(ctx); err != nil {
		return nil, err
	}
	rows, err := t.db.QueryContext(ctx, t.q(`SELECT id, name, icon, color, level, planning FROM tracker_types
WHERE tenant_id = $1 ORDER BY position, id`), tenant.From(ctx))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Type{}
	for rows.Next() {
		var ty Type
		var planning int
		if err := rows.Scan(&ty.ID, &ty.Name, &ty.Icon, &ty.Color, &ty.Level, &planning); err != nil {
			return nil, err
		}
		ty.Planning = planning != 0
		out = append(out, ty)
	}
	return out, rows.Err()
}

// Statuses lists the tenant's statuses in order.
func (t *Tracker) Statuses(ctx context.Context) ([]Status, error) {
	if err := t.ensure(ctx); err != nil {
		return nil, err
	}
	rows, err := t.db.QueryContext(ctx, t.q(`SELECT id, name, category FROM tracker_statuses
WHERE tenant_id = $1 ORDER BY position, id`), tenant.From(ctx))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Status{}
	for rows.Next() {
		var s Status
		if err := rows.Scan(&s.ID, &s.Name, &s.Category); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
