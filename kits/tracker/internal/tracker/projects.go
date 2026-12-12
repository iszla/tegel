package tracker

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/tenant"
)

// Project groups tasks; every task belongs to one, and time is counted
// against it.
type Project struct {
	ID, Key, Name string
	// Private projects are visible only through grants; public ones to
	// every member of the tenant.
	Private  bool
	Archived bool
	Created  time.Time
	// Estimates is how its tasks are estimated: EstimatePoints (the
	// default), EstimateSizes or EstimateNone.
	Estimates string
	// Worklogs: members log time on its epics (see LogTime).
	Worklogs bool
}

// NewProject is what CreateProject needs.
type NewProject struct {
	// Key prefixes task keys: 2-10 characters, A-Z and 0-9, starting with
	// a letter. Keys are reserved forever, also after a rename.
	Key     string
	Name    string
	Private bool
}

var projectKey = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,9}$`)

// CreateProject creates a project. The caller needs PermCreateProject on
// the tenant and becomes its lead.
func (t *Tracker) CreateProject(ctx context.Context, np NewProject) (Project, error) {
	np.Key, np.Name = strings.ToUpper(strings.TrimSpace(np.Key)), strings.TrimSpace(np.Name)
	if !projectKey.MatchString(np.Key) {
		return Project{}, refuse("key")
	}
	if err := checkProjectName(np.Name); err != nil {
		return Project{}, err
	}
	if err := t.can(ctx, t.db, PermCreateProject, authz.All); err != nil {
		return Project{}, err
	}
	p := Project{ID: newID("prj_"), Key: np.Key, Name: np.Name, Private: np.Private, Created: time.UnixMilli(t.millis()).UTC(), Estimates: EstimatePoints}
	// Grant first, on the new id: grants can't join the tracker's
	// transaction, and grants on a project that never comes to be are
	// inert, while a project without them would be an orphan with a
	// key burnt forever.
	if err := t.ensure(ctx); err != nil { // the tenant's default roles
		return Project{}, err
	}
	var granted []authz.GrantEntry
	if user := actor(ctx); user != "" {
		granted = append(granted, authz.GrantEntry{Subject: "user:" + user, Role: creatorRole, Scope: projectScope(p.ID)})
	}
	if !p.Private {
		granted = append(granted, authz.GrantEntry{Subject: authz.Everyone, Role: publicRole, Scope: projectScope(p.ID)})
	}
	revoke := func() {
		for _, g := range granted {
			if err := t.az.Revoke(ctx, g.Subject, g.Role, g.Scope); err != nil {
				t.log.WarnContext(ctx, "revoking a grant on a project not created", "project", p.ID, "err", err)
			}
		}
	}
	for i, g := range granted {
		if err := t.az.Grant(ctx, g.Subject, g.Role, g.Scope); err != nil {
			granted = granted[:i]
			revoke()
			return Project{}, fmt.Errorf("granting %s: %w", g.Role, authzError(err))
		}
	}
	err := t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		if err := t.reserveKey(ctx, tx, tenantID, p.Key, p.ID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, t.q(`INSERT INTO tracker_projects (tenant_id, id, key, name, private, created_ms, estimate_scheme)
VALUES ($1, $2, $3, $4, $5, $6, $7)`),
			tenantID, p.ID, p.Key, p.Name, flag(p.Private), p.Created.UnixMilli(), p.Estimates); err != nil {
			return err
		}
		return t.defaultBoard(ctx, tx, tenantID, p)
	})
	if err != nil {
		revoke()
		return Project{}, err
	}
	return p, nil
}

func (t *Tracker) reserveKey(ctx context.Context, tx *sql.Tx, tenantID, key, projectID string) error {
	res, err := tx.ExecContext(ctx, t.q(`INSERT INTO tracker_project_keys (tenant_id, key, project_id) VALUES ($1, $2, $3)
ON CONFLICT (tenant_id, key) DO NOTHING`), tenantID, key, projectID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return conflict("key_taken", "Key", key)
	}
	return nil
}

func checkProjectName(name string) error {
	const most = 100
	if name == "" || utf8.RuneCountInString(name) > most {
		return refuse("name", "Max", most)
	}
	return nil
}

// RenameProject changes what a project is called. The caller has to lead it.
func (t *Tracker) RenameProject(ctx context.Context, projectID, name string) error {
	name = strings.TrimSpace(name)
	if err := checkProjectName(name); err != nil {
		return err
	}
	if err := t.can(ctx, t.db, PermManage, projectScope(projectID)); err != nil {
		return err
	}
	return t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		res, err := tx.ExecContext(ctx, t.q(`UPDATE tracker_projects SET name = $1 WHERE tenant_id = $2 AND id = $3`), name, tenantID, projectID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// RenameProjectKey changes a project's key. The old key stays reserved and
// keeps resolving, so old task keys and links keep working.
func (t *Tracker) RenameProjectKey(ctx context.Context, projectID, key string) error {
	key = strings.ToUpper(strings.TrimSpace(key))
	if !projectKey.MatchString(key) {
		return refuse("key")
	}
	if err := t.can(ctx, t.db, PermManage, projectScope(projectID)); err != nil {
		return err
	}
	return t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		var owner string
		err := tx.QueryRowContext(ctx, t.q(`SELECT project_id FROM tracker_project_keys WHERE tenant_id = $1 AND key = $2`), tenantID, key).Scan(&owner)
		switch {
		case err == nil && owner == projectID:
			// its own earlier key: take it back
		case err == nil:
			return conflict("key_taken", "Key", key)
		case errors.Is(err, sql.ErrNoRows):
			if err := t.reserveKey(ctx, tx, tenantID, key, projectID); err != nil {
				return err
			}
		default:
			return err
		}
		res, err := tx.ExecContext(ctx, t.q(`UPDATE tracker_projects SET key = $1 WHERE tenant_id = $2 AND id = $3`), key, tenantID, projectID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// Projects lists the projects the caller can view, by key. Archived
// projects are left out unless archived is true.
func (t *Tracker) Projects(ctx context.Context, archived bool) ([]Project, error) {
	if err := t.ensure(ctx); err != nil {
		return nil, err
	}
	scopes, all, err := t.az.Scopes(ctx, PermView)
	if err != nil {
		return nil, err
	}
	query := `SELECT id, key, name, private, archived_ms, created_ms, estimate_scheme, worklogs FROM tracker_projects WHERE tenant_id = $1`
	args := []any{tenant.From(ctx)}
	if !archived {
		query += ` AND archived_ms = 0`
	}
	if !all {
		ids := projectIDs(scopes)
		if len(ids) == 0 {
			return []Project{}, nil
		}
		query += ` AND id IN (` + t.params(len(args)+1, len(ids)) + `)`
		for _, id := range ids {
			args = append(args, id)
		}
	}
	rows, err := t.db.QueryContext(ctx, t.q(query+` ORDER BY key`), args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Project{}
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Project returns a project the caller can view, by id or key (current or
// old).
func (t *Tracker) Project(ctx context.Context, idOrKey string) (Project, error) {
	if err := t.ensure(ctx); err != nil {
		return Project{}, err
	}
	row := t.db.QueryRowContext(ctx, t.q(`SELECT p.id, p.key, p.name, p.private, p.archived_ms, p.created_ms, p.estimate_scheme, p.worklogs FROM tracker_projects p
WHERE p.tenant_id = $1 AND (p.id = $2 OR p.id = (SELECT project_id FROM tracker_project_keys WHERE tenant_id = $3 AND key = $4))`),
		tenant.From(ctx), idOrKey, tenant.From(ctx), strings.ToUpper(idOrKey))
	p, err := scanProject(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Project{}, ErrNotFound
	}
	if err != nil {
		return Project{}, err
	}
	if err := t.can(ctx, t.db, PermView, projectScope(p.ID)); err != nil {
		return Project{}, ErrNotFound // hidden projects don't exist for the caller
	}
	return p, nil
}

type scanner interface{ Scan(dest ...any) error }

func scanProject(s scanner) (Project, error) {
	var p Project
	var private, worklogs int
	var archived, created int64
	if err := s.Scan(&p.ID, &p.Key, &p.Name, &private, &archived, &created, &p.Estimates, &worklogs); err != nil {
		return p, err
	}
	p.Private, p.Archived, p.Created, p.Worklogs = private != 0, archived != 0, time.UnixMilli(created).UTC(), worklogs != 0
	return p, nil
}

func projectIDs(scopes []string) []string {
	var ids []string
	for _, s := range scopes {
		if id, ok := strings.CutPrefix(s, "project:"); ok {
			ids = append(ids, id)
		}
	}
	return ids
}

// params returns n placeholders starting at $from: "$3, $4, $5".
func (t *Tracker) params(from, n int) string {
	var b strings.Builder
	for i := range n {
		if i > 0 {
			b.WriteString(", ")
		}
		fmt.Fprintf(&b, "$%d", from+i)
	}
	return b.String()
}
