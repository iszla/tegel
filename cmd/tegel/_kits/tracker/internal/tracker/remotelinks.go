package tracker

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/tenant"
)

// RemoteLink is something outside the tracker shown on a task, such as a
// pull request ("PR #42 · open"). Its owner, the subject that wrote it
// (usually an app), keeps it up to date.
type RemoteLink struct {
	ID, TaskID string
	URL, Title string
	// Status is a short state ("open", "checks passing"); Tone colours
	// it: "", "neutral", "good", "warning" or "bad".
	Status, Tone string
	// Owner is "app:<id>" or "user:<id>"; OwnerName is the app's or
	// person's name.
	Owner, OwnerName string
	Updated          time.Time
}

// subject is the caller's authz subject, or "" for none.
func subject(ctx context.Context) string {
	if p, ok := auth.From(ctx); ok {
		return authz.SubjectOf(p)
	}
	return ""
}

// SetRemoteLink adds a link to a task, or replaces the caller's link with
// the same URL. The caller needs edit rights on the task.
func (t *Tracker) SetRemoteLink(ctx context.Context, idOrKey string, l RemoteLink) (RemoteLink, error) {
	l.Title, l.Status = strings.TrimSpace(l.Title), strings.TrimSpace(l.Status)
	switch {
	case !webURL(l.URL) || len(l.URL) > 2000:
		return RemoteLink{}, fmt.Errorf("%w: a remote link needs an http(s) URL", ErrInvalid)
	case l.Title == "" || len(l.Title) > 200:
		return RemoteLink{}, fmt.Errorf("%w: a remote link needs a title of at most 200 characters", ErrInvalid)
	case len(l.Status) > 60:
		return RemoteLink{}, fmt.Errorf("%w: status is at most 60 characters", ErrInvalid)
	}
	if !slices.Contains([]string{"", "neutral", "good", "warning", "bad"}, l.Tone) {
		return RemoteLink{}, fmt.Errorf("%w: tone %q", ErrInvalid, l.Tone)
	}
	owner := subject(ctx)
	var id string
	err := t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		r, err := t.visible(ctx, tx, tenantID, idOrKey)
		if err != nil {
			return err
		}
		if err := t.can(ctx, tx, PermEdit, projectScope(r.ProjectID)); err != nil {
			return err
		}
		err = tx.QueryRowContext(ctx, t.q(`SELECT id FROM tracker_remote_links WHERE tenant_id = $1 AND task_id = $2 AND owner = $3 AND url = $4`),
			tenantID, r.ID, owner, l.URL).Scan(&id)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			id = newID("rl_")
			_, err = tx.ExecContext(ctx, t.q(`INSERT INTO tracker_remote_links (tenant_id, id, task_id, owner, url, title, status, tone, updated_ms) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`),
				tenantID, id, r.ID, owner, l.URL, l.Title, l.Status, l.Tone, t.millis())
		case err == nil:
			_, err = tx.ExecContext(ctx, t.q(`UPDATE tracker_remote_links SET title = $1, status = $2, tone = $3, updated_ms = $4 WHERE tenant_id = $5 AND id = $6`),
				l.Title, l.Status, l.Tone, t.millis(), tenantID, id)
		}
		if err != nil {
			return err
		}
		return t.announce(ctx, tx, tenantID, []string{r.ID}, nil)
	})
	if err != nil {
		return RemoteLink{}, err
	}
	links, err := t.RemoteLinks(ctx, idOrKey)
	if err != nil {
		return RemoteLink{}, err
	}
	for _, x := range links {
		if x.ID == id {
			return x, nil
		}
	}
	return RemoteLink{}, ErrNotFound
}

// RemoteLinks lists a task's remote links, newest first.
func (t *Tracker) RemoteLinks(ctx context.Context, idOrKey string) ([]RemoteLink, error) {
	if err := t.ensure(ctx); err != nil {
		return nil, err
	}
	tenantID := tenant.From(ctx)
	r, err := t.visible(ctx, t.db, tenantID, idOrKey)
	if err != nil {
		return nil, err
	}
	rows, err := t.db.QueryContext(ctx, t.q(`SELECT id, task_id, owner, url, title, status, tone, updated_ms FROM tracker_remote_links
WHERE tenant_id = $1 AND task_id = $2 ORDER BY updated_ms DESC, id`), tenantID, r.ID)
	if err != nil {
		return nil, err
	}
	out := []RemoteLink{}
	var users []string
	for rows.Next() {
		var l RemoteLink
		var updated int64
		if err := rows.Scan(&l.ID, &l.TaskID, &l.Owner, &l.URL, &l.Title, &l.Status, &l.Tone, &updated); err != nil {
			_ = rows.Close()
			return nil, err
		}
		l.Updated = time.UnixMilli(updated)
		if u, ok := strings.CutPrefix(l.Owner, "user:"); ok {
			users = append(users, u)
		}
		out = append(out, l)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	apps, err := t.appNames(ctx, t.db, tenantID)
	if err != nil {
		return nil, err
	}
	people, err := t.people.Get(ctx, users)
	if err != nil {
		return nil, err
	}
	for i, l := range out {
		out[i].OwnerName = apps[l.Owner]
		if p, ok := people[strings.TrimPrefix(l.Owner, "user:")]; ok && strings.HasPrefix(l.Owner, "user:") {
			out[i].OwnerName = p.Name
		}
	}
	return out, nil
}

// DeleteRemoteLink removes a link: its owner may, and so may the task
// project's leads.
func (t *Tracker) DeleteRemoteLink(ctx context.Context, id string) error {
	return t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		var taskID, owner string
		err := tx.QueryRowContext(ctx, t.q(`SELECT task_id, owner FROM tracker_remote_links WHERE tenant_id = $1 AND id = $2`), tenantID, id).Scan(&taskID, &owner)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		r, err := t.visible(ctx, tx, tenantID, taskID)
		if err != nil {
			return err
		}
		perm := PermManage
		if owner == subject(ctx) {
			perm = PermEdit
		}
		if err := t.can(ctx, tx, perm, projectScope(r.ProjectID)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, t.q(`DELETE FROM tracker_remote_links WHERE tenant_id = $1 AND id = $2`), tenantID, id); err != nil {
			return err
		}
		return t.announce(ctx, tx, tenantID, []string{r.ID}, nil)
	})
}
