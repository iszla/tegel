package workspace

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/authz"
)

// Member is somebody who belongs to the company.
type Member struct {
	ID string
	// Name is empty when the service's users no longer have them.
	Name string
	// Role is Owner, Staff, Accountant, or "" for none of them.
	Role string
}

// Members lists the company's members by name. Every member may see them:
// they are who a customer or a follow-up can be given to.
func (w *Workspace) Members(ctx context.Context) ([]Member, error) {
	ids, err := w.Authz.Members(ctx)
	if err != nil {
		return nil, err
	}
	people, err := w.People.People(ctx, ids)
	if err != nil {
		return nil, err
	}
	grants, err := w.Authz.Grants(ctx, authz.GrantFilter{Scope: authz.All})
	if err != nil {
		return nil, err
	}
	out := make([]Member, len(ids))
	for i, id := range ids {
		out[i] = Member{ID: id, Name: people[id].Name, Role: roleIn(grants, id)}
	}
	slices.SortStableFunc(out, func(a, b Member) int {
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out, nil
}

// roleIn is the first of the workspace's roles that user holds, the one
// with the most rights first.
func roleIn(grants []authz.GrantEntry, user string) string {
	for _, role := range []string{Owner, Staff, Accountant} {
		if slices.Contains(grants, authz.GrantEntry{Subject: "user:" + user, Role: role, Scope: authz.All}) {
			return role
		}
	}
	return ""
}

// SetMember makes user a member with role, or changes a member's role. The
// last owner stays owner. The caller needs PermAdmin.
func (w *Workspace) SetMember(ctx context.Context, user, role string) error {
	if err := w.Can(ctx, PermAdmin); err != nil {
		return err
	}
	if !slices.Contains([]string{Owner, Staff, Accountant}, role) {
		return fmt.Errorf("%w: role must be %s, %s or %s", ErrInvalid, Owner, Staff, Accountant)
	}
	people, err := w.People.People(ctx, []string{user})
	if err != nil {
		return err
	}
	if _, ok := people[user]; !ok {
		return Refuse(ErrInvalid, "workspace.no_such_user")
	}
	if err := w.Authz.AddMember(ctx, user); err != nil {
		return authzError(err)
	}
	subject := "user:" + user
	held, err := w.Authz.Grants(ctx, authz.GrantFilter{Subject: subject, Scope: authz.All})
	if err != nil {
		return err
	}
	has := func(r string) bool {
		return slices.ContainsFunc(held, func(g authz.GrantEntry) bool { return g.Role == r })
	}
	// The new role first, so a failure half-way doesn't leave them without.
	if !has(role) {
		if err := w.Authz.Grant(ctx, subject, role, authz.All); err != nil {
			return authzError(err)
		}
	}
	for _, old := range []string{Owner, Staff, Accountant} {
		if old == role || !has(old) {
			continue
		}
		if err := w.Authz.Revoke(ctx, subject, old, authz.All); err != nil {
			if !has(role) {
				err = errors.Join(err, w.Authz.Revoke(ctx, subject, role, authz.All))
			}
			return authzError(err)
		}
	}
	return nil
}

// RemoveMember takes user out of the company, with their roles. The last
// owner can't be removed. The caller needs PermAdmin.
func (w *Workspace) RemoveMember(ctx context.Context, user string) error {
	if err := w.Can(ctx, PermAdmin); err != nil {
		return err
	}
	return authzError(w.Authz.RemoveMember(ctx, user))
}

const maxFound = 20

// FindUsers finds users of the service to add as members. Where the
// service has several companies, only a whole name finds somebody: one
// company must not be able to list another's people. The caller needs
// PermAdmin.
func (w *Workspace) FindUsers(ctx context.Context, q string) ([]auth.Person, error) {
	if err := w.Can(ctx, PermAdmin); err != nil {
		return nil, err
	}
	q = strings.TrimSpace(q)
	if q == "" {
		return nil, nil
	}
	alone := len(w.Tenants.All()) == 1
	found, err := w.People.SearchPeople(ctx, q, 1000)
	if err != nil {
		return nil, err
	}
	members, err := w.Authz.Members(ctx)
	if err != nil {
		return nil, err
	}
	var out []auth.Person
	for _, p := range found {
		if len(out) < maxFound && (alone || strings.EqualFold(p.Name, q)) && !slices.Contains(members, p.ID) {
			out = append(out, p)
		}
	}
	return out, nil
}

// authzError turns authz's errors into the workspace's.
func authzError(err error) error {
	switch {
	case errors.Is(err, authz.ErrLastOwner):
		return Refuse(ErrConflict, "workspace.last_owner")
	case errors.Is(err, authz.ErrInvalid), errors.Is(err, authz.ErrUnknownRole), errors.Is(err, authz.ErrNotMember):
		return fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	return err
}
