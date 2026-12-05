package tracker

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"

	"github.com/iszla/tegel/modules/tenant"
)

// View preferences belong to the app: which fields show on cards, which
// columns a list has. The tracker stores them per user and view as JSON
// it doesn't read.

var viewName = regexp.MustCompile(`^[a-z0-9][a-z0-9:_-]{0,79}$`)

const maxPrefs = 16 << 10

// ViewPrefs returns the caller's preferences for view, or "" if unset.
func (t *Tracker) ViewPrefs(ctx context.Context, view string) (string, error) {
	if !viewName.MatchString(view) {
		return "", fmt.Errorf("%w: bad view name", ErrInvalid)
	}
	var prefs string
	err := t.db.QueryRowContext(ctx, t.q(`SELECT prefs FROM tracker_view_prefs WHERE tenant_id = $1 AND user_id = $2 AND view = $3`),
		tenant.From(ctx), actor(ctx), view).Scan(&prefs)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return prefs, err
}

// SetViewPrefs stores the caller's preferences for view: a JSON document
// of at most 16 KiB.
func (t *Tracker) SetViewPrefs(ctx context.Context, view, prefs string) error {
	switch {
	case !viewName.MatchString(view):
		return fmt.Errorf("%w: bad view name", ErrInvalid)
	case len(prefs) > maxPrefs:
		return fmt.Errorf("%w: preferences over %d bytes", ErrInvalid, maxPrefs)
	case !json.Valid([]byte(prefs)):
		return fmt.Errorf("%w: preferences must be JSON", ErrInvalid)
	}
	_, err := t.db.ExecContext(ctx, t.q(`INSERT INTO tracker_view_prefs (tenant_id, user_id, view, prefs, updated_ms) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (tenant_id, user_id, view) DO UPDATE SET prefs = excluded.prefs, updated_ms = excluded.updated_ms`),
		tenant.From(ctx), actor(ctx), view, prefs, t.millis())
	return err
}
