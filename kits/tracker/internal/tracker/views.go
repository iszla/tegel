package tracker

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/iszla/tegel/modules/tenant"
)

// Who sees a saved view.
const (
	ViewPersonal = "personal" // its owner
	ViewProject  = "project"  // the project's viewers; leads save and delete
	ViewTenant   = "tenant"   // every member; admins save and delete
)

// SavedView is a named list view: the list's query string, which the app
// owns and reads back.
type SavedView struct {
	ID, Name, Scope, Owner, ProjectID string
	Query                             string
	Created                           time.Time
}

const maxViewQuery = 4 << 10

// SaveView saves a view for the caller, their project (PermManage) or the
// tenant (PermAdmin).
func (t *Tracker) SaveView(ctx context.Context, v SavedView) (SavedView, error) {
	v.Name = strings.TrimSpace(v.Name)
	switch {
	case v.Name == "" || len(v.Name) > 80:
		return v, fmt.Errorf("%w: a view needs a name of 1-80 bytes", ErrInvalid)
	case len(v.Query) > maxViewQuery:
		return v, fmt.Errorf("%w: query over %d bytes", ErrInvalid, maxViewQuery)
	}
	if err := t.ensure(ctx); err != nil {
		return v, err
	}
	tenantID := tenant.From(ctx)
	if err := t.mayManageView(ctx, tenantID, v); err != nil {
		return v, err
	}
	if v.Scope != ViewProject {
		v.ProjectID = ""
	}
	v.ID, v.Owner, v.Created = newID("view_"), actor(ctx), time.UnixMilli(t.millis())
	_, err := t.db.ExecContext(ctx, t.q(`INSERT INTO tracker_saved_views (tenant_id, id, name, scope, owner, project_id, query, created_ms) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`),
		tenantID, v.ID, v.Name, v.Scope, v.Owner, v.ProjectID, v.Query, v.Created.UnixMilli())
	return v, err
}

// mayManageView checks the caller may save or delete a view of v's scope.
func (t *Tracker) mayManageView(ctx context.Context, tenantID string, v SavedView) error {
	switch v.Scope {
	case ViewPersonal:
		return nil
	case ViewProject:
		if err := t.visibleProject(ctx, t.db, tenantID, v.ProjectID); err != nil {
			return err
		}
		return t.can(ctx, t.db, PermManage, projectScope(v.ProjectID))
	case ViewTenant:
		return t.can(ctx, t.db, PermAdmin, "*")
	}
	return fmt.Errorf("%w: scope is personal, project or tenant", ErrInvalid)
}

// SavedViews are the views the caller sees: their own, then their
// projects', then the tenant's, each by name.
func (t *Tracker) SavedViews(ctx context.Context) ([]SavedView, error) {
	if err := t.ensure(ctx); err != nil {
		return nil, err
	}
	tenantID := tenant.From(ctx)
	scopes, all, err := t.az.Scopes(ctx, PermView)
	if err != nil {
		return nil, err
	}
	rows, err := t.db.QueryContext(ctx, t.q(`SELECT id, name, scope, owner, project_id, query, created_ms FROM tracker_saved_views
WHERE tenant_id = $1 AND (scope <> 'personal' OR owner = $2) ORDER BY name, id`), tenantID, actor(ctx))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []SavedView{}
	for rows.Next() {
		var v SavedView
		var created int64
		if err := rows.Scan(&v.ID, &v.Name, &v.Scope, &v.Owner, &v.ProjectID, &v.Query, &created); err != nil {
			return nil, err
		}
		if v.Scope == ViewProject && !all && !slices.Contains(scopes, projectScope(v.ProjectID)) {
			continue
		}
		v.Created = time.UnixMilli(created)
		out = append(out, v)
	}
	order := map[string]int{ViewPersonal: 0, ViewProject: 1, ViewTenant: 2}
	slices.SortStableFunc(out, func(a, b SavedView) int { return order[a.Scope] - order[b.Scope] })
	return out, rows.Err()
}

// DeleteView deletes a view: the caller's own personal one, or a shared
// one they may manage.
func (t *Tracker) DeleteView(ctx context.Context, id string) error {
	if err := t.ensure(ctx); err != nil {
		return err
	}
	tenantID := tenant.From(ctx)
	var v SavedView
	err := t.db.QueryRowContext(ctx, t.q(`SELECT scope, owner, project_id FROM tracker_saved_views WHERE tenant_id = $1 AND id = $2`), tenantID, id).Scan(&v.Scope, &v.Owner, &v.ProjectID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && v.Scope == ViewPersonal && v.Owner != actor(ctx)) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if err := t.mayManageView(ctx, tenantID, v); err != nil {
		return err
	}
	_, err = t.db.ExecContext(ctx, t.q(`DELETE FROM tracker_saved_views WHERE tenant_id = $1 AND id = $2`), tenantID, id)
	return err
}
