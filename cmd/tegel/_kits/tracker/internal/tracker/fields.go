package tracker

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/tenant"
)

// Field kinds.
const (
	KindText        = "text"
	KindNumber      = "number"
	KindSelect      = "select"
	KindMultiSelect = "multi_select"
	KindDate        = "date" // YYYY-MM-DD
	KindPerson      = "person"
	KindURL         = "url"
)

// FieldGroup groups fields for access. A restricted group's fields are
// seen only by those with PermFieldView on "fieldgroup:<id>"; the fields
// of an open group, or of no group, by everyone who sees the task.
type FieldGroup struct {
	ID, Name   string
	Restricted bool
}

// Field is a custom field of a project, optionally only for some types.
type Field struct {
	ID, ProjectID string
	// GroupID is "" for no group.
	GroupID, Name, Kind string
	// Options are a select's choices, in order.
	Options []string
	// TypeIDs limits the field to these types; empty is every type.
	TypeIDs  []string
	Position int
}

const (
	maxFields      = 100 // per project
	maxOptions     = 200
	maxFieldText   = 2000
	fieldGroupPref = "fieldgroup:"
	fieldFilterPre = "field:"
)

func fieldGroupScope(id string) string { return fieldGroupPref + id }

// fieldDef is a field as stored, with what access needs.
type fieldDef struct {
	Field
	archived, restricted bool
}

// fieldView is the tenant's fields as the caller may see them.
type fieldView struct {
	defs    map[string]fieldDef
	all     bool
	granted map[string]bool // restricted groups the caller may see
}

func (v *fieldView) sees(id string) (fieldDef, bool) {
	d, ok := v.defs[id]
	if !ok || d.archived {
		return d, false
	}
	return d, !d.restricted || v.all || v.granted[d.GroupID]
}

// fields loads the tenant's field definitions and the caller's access.
func (t *Tracker) fields(ctx context.Context, q querier, tenantID string) (*fieldView, error) {
	rows, err := q.QueryContext(ctx, t.q(`SELECT f.id, f.project_id, f.group_id, f.name, f.kind, f.options, f.type_ids, f.position, f.archived_ms,
	COALESCE(g.restricted, 0)
FROM tracker_fields f LEFT JOIN tracker_field_groups g ON g.tenant_id = f.tenant_id AND g.id = f.group_id
WHERE f.tenant_id = $1 ORDER BY f.position, f.id`), tenantID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	v := &fieldView{defs: map[string]fieldDef{}, granted: map[string]bool{}}
	anyRestricted := false
	for rows.Next() {
		var d fieldDef
		var options, types string
		var archived int64
		var restricted int
		if err := rows.Scan(&d.ID, &d.ProjectID, &d.GroupID, &d.Name, &d.Kind, &options, &types, &d.Position, &archived, &restricted); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(options), &d.Options); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(types), &d.TypeIDs); err != nil {
			return nil, err
		}
		d.archived, d.restricted = archived != 0, restricted != 0
		anyRestricted = anyRestricted || d.restricted
		v.defs[d.ID] = d
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !anyRestricted {
		return v, nil
	}
	scopes, all, err := t.checks(q).Scopes(ctx, PermFieldView)
	if err != nil {
		return nil, err
	}
	v.all = all
	for _, s := range scopes {
		if id, ok := strings.CutPrefix(s, fieldGroupPref); ok {
			v.granted[id] = true
		}
	}
	return v, nil
}

// decorate fills what a task carries beyond its row: the custom fields
// the caller may see and its open blockers.
func (t *Tracker) decorate(ctx context.Context, q querier, tenantID string, tasks []Task) error {
	if err := t.fillFields(ctx, q, tenantID, tasks); err != nil {
		return err
	}
	if err := t.fillBlockers(ctx, q, tenantID, tasks); err != nil {
		return err
	}
	return t.fillLabels(ctx, q, tenantID, tasks)
}

// fillFields sets the fields of tasks that the caller may see.
func (t *Tracker) fillFields(ctx context.Context, q querier, tenantID string, tasks []Task) error {
	if len(tasks) == 0 {
		return nil
	}
	v, err := t.fields(ctx, q, tenantID)
	if err != nil {
		return err
	}
	index := map[string]*Task{}
	ids := make([]string, 0, len(tasks))
	for i := range tasks {
		tasks[i].Fields = map[string][]string{}
		index[tasks[i].ID] = &tasks[i]
		ids = append(ids, tasks[i].ID)
	}
	if len(v.defs) == 0 {
		return nil
	}
	b := &sqlBuilder{t: t}
	query := `SELECT task_id, field_id, value FROM tracker_field_values WHERE tenant_id = ` + b.arg(tenantID) + ` AND task_id IN (` + b.args(ids) + `)`
	rows, err := q.QueryContext(ctx, t.q(b.number(query)), b.values...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var task, field, value string
		if err := rows.Scan(&task, &field, &value); err != nil {
			return err
		}
		if _, ok := v.sees(field); ok {
			index[task].Fields[field] = append(index[task].Fields[field], value)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range tasks {
		for id, values := range tasks[i].Fields {
			sortValues(v.defs[id], values)
		}
	}
	return nil
}

// sortValues orders a select's values as its options, others as text.
func sortValues(d fieldDef, values []string) {
	slices.SortFunc(values, func(a, b string) int {
		if ia, ib := slices.Index(d.Options, a), slices.Index(d.Options, b); ia != ib {
			return ia - ib
		}
		return strings.Compare(a, b)
	})
}

// normalize checks values for d and returns them deduplicated and sorted.
func normalize(d fieldDef, values []string) ([]string, error) {
	var out []string
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	bad := func(format string, args ...any) ([]string, error) {
		return nil, fmt.Errorf("%w: %s: %s", ErrInvalid, d.Name, fmt.Sprintf(format, args...))
	}
	if d.Kind != KindMultiSelect && len(out) > 1 {
		return bad("takes one value")
	}
	for _, v := range out {
		switch d.Kind {
		case KindText:
			if len(v) > maxFieldText {
				return bad("longer than %d bytes", maxFieldText)
			}
		case KindNumber:
			if _, err := strconv.ParseFloat(v, 64); err != nil {
				return bad("%q isn't a number", v)
			}
		case KindSelect, KindMultiSelect:
			if !slices.Contains(d.Options, v) {
				return bad("%q isn't an option", v)
			}
		case KindDate:
			if _, err := time.Parse(time.DateOnly, v); err != nil {
				return bad("%q isn't a date (YYYY-MM-DD)", v)
			}
		case KindURL:
			if u, err := url.Parse(v); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				return bad("%q isn't an http(s) URL", v)
			}
		}
	}
	sortValues(d, out)
	return out, nil
}

// fieldWriter writes a task's field values, recording each change.
type fieldWriter struct {
	t        *Tracker
	tx       *sql.Tx
	tenantID string
	view     *fieldView
	// record is nil when the task is new.
	record func(ctx context.Context, field, oldValue, newValue string) error
}

func (w *fieldWriter) current(ctx context.Context, taskID string) (map[string][]string, error) {
	rows, err := w.tx.QueryContext(ctx, w.t.q(`SELECT field_id, value FROM tracker_field_values WHERE tenant_id = $1 AND task_id = $2`), w.tenantID, taskID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string][]string{}
	for rows.Next() {
		var f, v string
		if err := rows.Scan(&f, &v); err != nil {
			return nil, err
		}
		out[f] = append(out[f], v)
	}
	return out, rows.Err()
}

// set applies values (nil or empty clears a field) to a task in project
// with type. Fields the caller can't see don't exist for it.
func (w *fieldWriter) set(ctx context.Context, task row, values map[string][]string) error {
	if len(values) == 0 {
		return nil
	}
	cur, err := w.current(ctx, task.ID)
	if err != nil {
		return err
	}
	ids := make([]string, 0, len(values))
	for id := range values {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		d, ok := w.view.sees(id)
		if !ok || d.ProjectID != task.ProjectID {
			return fmt.Errorf("%w: no field %s in this project", ErrInvalid, id)
		}
		if len(d.TypeIDs) > 0 && !slices.Contains(d.TypeIDs, task.TypeID) {
			return fmt.Errorf("%w: %s isn't a field of a %s", ErrInvalid, d.Name, task.TypeID)
		}
		next, err := normalize(d, values[id])
		if err != nil {
			return err
		}
		old := cur[id]
		sortValues(d, old)
		if slices.Equal(old, next) {
			continue
		}
		if err := w.write(ctx, task.ID, id, old, next); err != nil {
			return err
		}
	}
	return nil
}

func (w *fieldWriter) write(ctx context.Context, taskID, fieldID string, old, next []string) error {
	if _, err := w.tx.ExecContext(ctx, w.t.q(`DELETE FROM tracker_field_values WHERE tenant_id = $1 AND task_id = $2 AND field_id = $3`),
		w.tenantID, taskID, fieldID); err != nil {
		return err
	}
	for _, v := range next {
		if _, err := w.tx.ExecContext(ctx, w.t.q(`INSERT INTO tracker_field_values (tenant_id, task_id, field_id, value) VALUES ($1, $2, $3, $4)`),
			w.tenantID, taskID, fieldID, v); err != nil {
			return err
		}
	}
	if w.record == nil {
		return nil
	}
	return w.record(ctx, fieldFilterPre+fieldID, strings.Join(old, ", "), strings.Join(next, ", "))
}

// prune drops values of fields the task no longer has after a move to
// another project or a type change, whether the caller sees them or not.
// History keeps them.
func (w *fieldWriter) prune(ctx context.Context, task row) error {
	cur, err := w.current(ctx, task.ID)
	if err != nil {
		return err
	}
	ids := make([]string, 0, len(cur))
	for id := range cur {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		d := w.view.defs[id]
		if d.ProjectID == task.ProjectID && (len(d.TypeIDs) == 0 || slices.Contains(d.TypeIDs, task.TypeID)) {
			continue
		}
		old := cur[id]
		sortValues(d, old)
		if err := w.write(ctx, task.ID, id, old, nil); err != nil {
			return err
		}
	}
	return nil
}

// compileField compiles a "field:<id>" filter leaf. "" matches tasks
// without a value. Fields the caller can't see are refused.
func (b *sqlBuilder) compileField(ctx context.Context, id string, values []string) (string, error) {
	if b.view == nil {
		v, err := b.t.fields(ctx, b.t.db, b.tenantID)
		if err != nil {
			return "", err
		}
		b.view = v
	}
	if _, ok := b.view.sees(id); !ok {
		return "", fmt.Errorf("%w: unknown field %s", ErrInvalid, id)
	}
	var some []string
	empty := false
	for _, v := range values {
		if v == "" {
			empty = true
		} else {
			some = append(some, v)
		}
	}
	var parts []string
	if len(some) > 0 {
		parts = append(parts, `EXISTS (SELECT 1 FROM tracker_field_values fv WHERE fv.tenant_id = t.tenant_id AND fv.task_id = t.id AND fv.field_id = `+
			b.arg(id)+` AND fv.value IN (`+b.args(some)+`))`)
	}
	if empty {
		parts = append(parts, `NOT EXISTS (SELECT 1 FROM tracker_field_values fv WHERE fv.tenant_id = t.tenant_id AND fv.task_id = t.id AND fv.field_id = `+
			b.arg(id)+`)`)
	}
	return strings.Join(parts, " OR "), nil
}

// FieldGroups lists the groups the caller may see the fields of.
func (t *Tracker) FieldGroups(ctx context.Context) ([]FieldGroup, error) {
	if err := t.ensure(ctx); err != nil {
		return nil, err
	}
	scopes, all, err := t.az.Scopes(ctx, PermFieldView)
	if err != nil {
		return nil, err
	}
	rows, err := t.db.QueryContext(ctx, t.q(`SELECT id, name, restricted FROM tracker_field_groups WHERE tenant_id = $1 ORDER BY name, id`), tenant.From(ctx))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []FieldGroup{}
	for rows.Next() {
		var g FieldGroup
		var restricted int
		if err := rows.Scan(&g.ID, &g.Name, &restricted); err != nil {
			return nil, err
		}
		g.Restricted = restricted != 0
		if !g.Restricted || all || slices.Contains(scopes, fieldGroupScope(g.ID)) {
			out = append(out, g)
		}
	}
	return out, rows.Err()
}

// PutFieldGroup creates (empty ID) or changes a field group. The caller
// needs PermAdmin.
func (t *Tracker) PutFieldGroup(ctx context.Context, g FieldGroup) (FieldGroup, error) {
	if err := t.can(ctx, t.db, PermAdmin, authz.All); err != nil {
		return g, err
	}
	if g.Name = strings.TrimSpace(g.Name); g.Name == "" {
		return g, fmt.Errorf("%w: empty name", ErrInvalid)
	}
	if g.ID == "" {
		g.ID = newID("fgr_")
	}
	err := t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		if _, err := tx.ExecContext(ctx, t.q(`INSERT INTO tracker_field_groups (tenant_id, id, name, restricted) VALUES ($1, $2, $3, $4)
ON CONFLICT (tenant_id, id) DO UPDATE SET name = excluded.name, restricted = excluded.restricted`), tenantID, g.ID, g.Name, flag(g.Restricted)); err != nil {
			return err
		}
		return t.announceFields(ctx, tx)
	})
	return g, err
}

// DeleteFieldGroup deletes an unused field group. The caller needs
// PermAdmin.
func (t *Tracker) DeleteFieldGroup(ctx context.Context, id string) error {
	if err := t.can(ctx, t.db, PermAdmin, authz.All); err != nil {
		return err
	}
	err := t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		var used int
		if err := tx.QueryRowContext(ctx, t.q(`SELECT COUNT(*) FROM tracker_fields WHERE tenant_id = $1 AND group_id = $2`), tenantID, id).Scan(&used); err != nil {
			return err
		}
		if used > 0 {
			return fmt.Errorf("%w: %d fields are in this group", ErrConflict, used)
		}
		res, err := tx.ExecContext(ctx, t.q(`DELETE FROM tracker_field_groups WHERE tenant_id = $1 AND id = $2`), tenantID, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return t.announceFields(ctx, tx)
	})
	if err != nil {
		return err
	}
	return t.clearRoles(ctx, fieldGroupScope(id))
}

// FieldGroupAccess lists the roles held on a field group. The caller needs
// PermAdmin.
func (t *Tracker) FieldGroupAccess(ctx context.Context, id string) ([]Access, error) {
	if err := t.can(ctx, t.db, PermAdmin, authz.All); err != nil {
		return nil, err
	}
	return t.access(ctx, fieldGroupScope(id))
}

// SetFieldGroupRole gives subject a tracker role on a field group (as
// SetProjectRole does on a project). The caller needs PermAdmin.
func (t *Tracker) SetFieldGroupRole(ctx context.Context, id, subject, role string) error {
	if err := t.can(ctx, t.db, PermAdmin, authz.All); err != nil {
		return err
	}
	return t.setRole(ctx, fieldGroupScope(id), subject, role)
}

// Fields lists a visible project's fields that the caller may see, in
// order.
func (t *Tracker) Fields(ctx context.Context, projectID string) ([]Field, error) {
	if err := t.ensure(ctx); err != nil {
		return nil, err
	}
	tenantID := tenant.From(ctx)
	if err := t.visibleProject(ctx, t.db, tenantID, projectID); err != nil {
		return nil, err
	}
	v, err := t.fields(ctx, t.db, tenantID)
	if err != nil {
		return nil, err
	}
	out := []Field{}
	for id, d := range v.defs {
		if _, ok := v.sees(id); ok && d.ProjectID == projectID {
			out = append(out, d.Field)
		}
	}
	slices.SortFunc(out, func(a, b Field) int {
		if a.Position != b.Position {
			return a.Position - b.Position
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

// CreateField adds a field to a project. The caller needs PermManage on
// it.
func (t *Tracker) CreateField(ctx context.Context, f Field) (Field, error) {
	if err := t.can(ctx, t.db, PermManage, projectScope(f.ProjectID)); err != nil {
		return f, err
	}
	f.ID = newID("fld_")
	err := t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		if err := t.validField(ctx, tx, tenantID, &f); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRowContext(ctx, t.q(`SELECT COUNT(*), COALESCE(MAX(position), -1) + 1 FROM tracker_fields WHERE tenant_id = $1 AND project_id = $2`),
			tenantID, f.ProjectID).Scan(&n, &f.Position); err != nil {
			return err
		}
		if n >= maxFields {
			return fmt.Errorf("%w: at most %d fields per project", ErrInvalid, maxFields)
		}
		options, types := jsonList(f.Options), jsonList(f.TypeIDs)
		if _, err := tx.ExecContext(ctx, t.q(`INSERT INTO tracker_fields (tenant_id, id, project_id, group_id, name, kind, options, type_ids, position)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`), tenantID, f.ID, f.ProjectID, f.GroupID, f.Name, f.Kind, options, types, f.Position); err != nil {
			return err
		}
		return t.announceFields(ctx, tx)
	})
	return f, err
}

// UpdateField changes a field's name, group, options, types and position.
// Its project and kind stay. The caller needs PermManage on its project.
func (t *Tracker) UpdateField(ctx context.Context, f Field) error {
	return t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		v, err := t.fields(ctx, tx, tenantID)
		if err != nil {
			return err
		}
		cur, ok := v.sees(f.ID)
		if !ok {
			return ErrNotFound
		}
		if err := t.can(ctx, tx, PermManage, projectScope(cur.ProjectID)); err != nil {
			return err
		}
		if f.Kind != "" && f.Kind != cur.Kind {
			return fmt.Errorf("%w: a field's kind can't change", ErrInvalid)
		}
		f.ProjectID, f.Kind = cur.ProjectID, cur.Kind
		if err := t.validField(ctx, tx, tenantID, &f); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, t.q(`UPDATE tracker_fields SET group_id = $1, name = $2, options = $3, type_ids = $4, position = $5
WHERE tenant_id = $6 AND id = $7`), f.GroupID, f.Name, jsonList(f.Options), jsonList(f.TypeIDs), f.Position, tenantID, f.ID); err != nil {
			return err
		}
		return t.announceFields(ctx, tx)
	})
}

// ArchiveField hides a field and its values; history keeps them. The
// caller needs PermManage on its project.
func (t *Tracker) ArchiveField(ctx context.Context, id string) error {
	return t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		v, err := t.fields(ctx, tx, tenantID)
		if err != nil {
			return err
		}
		cur, ok := v.sees(id)
		if !ok {
			return ErrNotFound
		}
		if err := t.can(ctx, tx, PermManage, projectScope(cur.ProjectID)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, t.q(`UPDATE tracker_fields SET archived_ms = $1 WHERE tenant_id = $2 AND id = $3`), t.millis(), tenantID, id); err != nil {
			return err
		}
		return t.announceFields(ctx, tx)
	})
}

func (t *Tracker) validField(ctx context.Context, tx *sql.Tx, tenantID string, f *Field) error {
	var errs []error
	if f.Name = strings.TrimSpace(f.Name); f.Name == "" || len(f.Name) > 100 {
		errs = append(errs, errors.New("a name of 1-100 bytes"))
	}
	switch f.Kind {
	case KindText, KindNumber, KindDate, KindPerson, KindURL:
		f.Options = nil
	case KindSelect, KindMultiSelect:
		if len(f.Options) == 0 || len(f.Options) > maxOptions {
			errs = append(errs, fmt.Errorf("a select needs 1-%d options", maxOptions))
		}
		seen := map[string]bool{}
		for i, o := range f.Options {
			o = strings.TrimSpace(o)
			if o == "" || seen[o] {
				errs = append(errs, fmt.Errorf("option %q is empty or repeated", o))
			}
			seen[o], f.Options[i] = true, o
		}
	default:
		errs = append(errs, fmt.Errorf("unknown kind %q", f.Kind))
	}
	for _, ty := range f.TypeIDs {
		if _, err := t.level(ctx, tx, tenantID, ty); err != nil {
			errs = append(errs, fmt.Errorf("no type %s", ty))
		}
	}
	if f.GroupID != "" {
		var one int
		if err := tx.QueryRowContext(ctx, t.q(`SELECT 1 FROM tracker_field_groups WHERE tenant_id = $1 AND id = $2`), tenantID, f.GroupID).Scan(&one); errors.Is(err, sql.ErrNoRows) {
			errs = append(errs, fmt.Errorf("no field group %s", f.GroupID))
		} else if err != nil {
			return err
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("%w: %w", ErrInvalid, errors.Join(errs...))
	}
	return nil
}

func jsonList(list []string) string {
	if list == nil {
		list = []string{}
	}
	b, _ := json.Marshal(list)
	return string(b)
}
