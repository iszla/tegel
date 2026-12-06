package tracker

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/iszla/tegel/modules/authz"
)

// Member is a member of the tenant, with their name from People ("" when
// People doesn't know them).
type Member struct {
	ID, Name string
}

// Access is a role a subject ("user:<id>", "group:<id>" or
// authz.Everyone) holds on a project.
type Access struct {
	Subject, Role string
}

// Members lists the tenant's members. The caller needs PermAdmin.
func (t *Tracker) Members(ctx context.Context) ([]Member, error) {
	if err := t.can(ctx, t.db, PermAdmin, authz.All); err != nil {
		return nil, err
	}
	ids, err := t.az.Members(ctx)
	if err != nil {
		return nil, err
	}
	people, err := t.people.Get(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]Member, 0, len(ids))
	for _, id := range ids {
		out = append(out, Member{ID: id, Name: people[id].Name})
	}
	return out, nil
}

// AddMember adds a user to the tenant; public projects open up to them at
// once. The caller needs PermAdmin.
func (t *Tracker) AddMember(ctx context.Context, user string) error {
	if err := t.can(ctx, t.db, PermAdmin, authz.All); err != nil {
		return err
	}
	return authzError(t.az.AddMember(ctx, user))
}

// RemoveMember removes a user, with their grants and group memberships.
// The last owner can't be removed. The caller needs PermAdmin.
func (t *Tracker) RemoveMember(ctx context.Context, user string) error {
	if err := t.can(ctx, t.db, PermAdmin, authz.All); err != nil {
		return err
	}
	return authzError(t.az.RemoveMember(ctx, user))
}

// ProjectAccess lists the tracker roles held on a project. The caller
// needs PermManage on it.
func (t *Tracker) ProjectAccess(ctx context.Context, projectID string) ([]Access, error) {
	if err := t.can(ctx, t.db, PermManage, projectScope(projectID)); err != nil {
		return nil, err
	}
	return t.access(ctx, projectScope(projectID))
}

func (t *Tracker) access(ctx context.Context, scope string) ([]Access, error) {
	grants, err := t.az.Grants(ctx, authz.GrantFilter{Scope: scope})
	if err != nil {
		return nil, err
	}
	out := []Access{}
	for _, g := range grants {
		out = append(out, Access{Subject: g.Subject, Role: g.Role})
	}
	return out, nil
}

// SetProjectRole gives subject role on a project, replacing the roles it
// held there; role "" removes them. Only roles made of tracker
// permissions can be given, so a project lead can't hand out more than the
// tracker. The caller needs PermManage on the project.
func (t *Tracker) SetProjectRole(ctx context.Context, projectID, subject, role string) error {
	scope := projectScope(projectID)
	if err := t.can(ctx, t.db, PermManage, scope); err != nil {
		return err
	}
	return t.setRole(ctx, scope, subject, role)
}

// clearRoles removes every grant on scope.
func (t *Tracker) clearRoles(ctx context.Context, scope string) error {
	grants, err := t.az.Grants(ctx, authz.GrantFilter{Scope: scope})
	if err != nil {
		return err
	}
	for _, g := range grants {
		if err := t.az.Revoke(ctx, g.Subject, g.Role, scope); err != nil {
			return authzError(err)
		}
	}
	return nil
}

func (t *Tracker) setRole(ctx context.Context, scope, subject, role string) error {
	if role != "" {
		if _, err := t.trackerRole(ctx, role); err != nil {
			return err
		}
	}
	held, err := t.az.Grants(ctx, authz.GrantFilter{Subject: subject, Scope: scope})
	if err != nil {
		return err
	}
	for _, g := range held {
		if g.Role == role {
			continue
		}
		if err := t.az.Revoke(ctx, subject, g.Role, scope); err != nil {
			return authzError(err)
		}
	}
	if role == "" {
		return nil
	}
	return authzError(t.az.Grant(ctx, subject, role, scope))
}

// trackerRole returns the permissions of role id, refusing roles that
// grant more than the tracker's.
func (t *Tracker) trackerRole(ctx context.Context, id string) ([]string, error) {
	roles, err := t.az.Roles(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range roles {
		if r.ID != id {
			continue
		}
		for _, p := range r.Permissions {
			if !strings.HasPrefix(p, "tracker.") && p != PermWebhooks {
				return nil, fmt.Errorf("%w: role %s has permissions beyond the tracker", ErrInvalid, id)
			}
		}
		return r.Permissions, nil
	}
	return nil, fmt.Errorf("%w: no role %s", ErrInvalid, id)
}

// authzError turns authz's errors into the tracker's.
func authzError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, authz.ErrLastOwner):
		return fmt.Errorf("%w: %w", ErrConflict, err)
	case errors.Is(err, authz.ErrInvalid), errors.Is(err, authz.ErrUnknownRole), errors.Is(err, authz.ErrUnknownGroup), errors.Is(err, authz.ErrNotMember):
		return fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	return err
}

// Me is the caller, with what they may do across the tenant.
type Me struct {
	ID, Name                 string
	Admin, CanCreateProjects bool
}

// Me returns the caller.
func (t *Tracker) Me(ctx context.Context) (Me, error) {
	me := Me{ID: actor(ctx)}
	if err := t.ensure(ctx); err != nil {
		return me, err
	}
	people, err := t.people.Get(ctx, []string{me.ID})
	if err != nil {
		return me, err
	}
	me.Name = people[me.ID].Name
	if me.Admin, err = t.az.Can(ctx, PermAdmin, authz.All); err != nil {
		return me, err
	}
	me.CanCreateProjects, err = t.az.Can(ctx, PermCreateProject, authz.All)
	return me, err
}
