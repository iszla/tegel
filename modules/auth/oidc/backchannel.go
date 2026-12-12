package oidc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/iszla/tegel/core/problem"
	"github.com/iszla/tegel/modules/auth"
)

// OpenID Connect Back-Channel Logout 1.0: the provider posts a signed
// logout token when a user's sessions must end. A provider can add what
// happened as further events, with the names of OpenID's RISC and CAEP
// profiles; one that doesn't only ends sessions.
const (
	eventLogout   = "http://schemas.openid.net/event/backchannel-logout"
	eventDisabled = "https://schemas.openid.net/secevent/risc/event-type/account-disabled"
	eventEnabled  = "https://schemas.openid.net/secevent/risc/event-type/account-enabled"
	eventPurged   = "https://schemas.openid.net/secevent/risc/event-type/account-purged"
	eventClaims   = "https://schemas.openid.net/secevent/caep/event-type/token-claims-change"
)

// Status is whether a user may use the service, as far as the provider
// has told it.
type Status string

// Statuses.
const (
	StatusActive Status = "active"
	// StatusDisabled blocks the user's API tokens until the provider
	// enables the user again, or they sign in.
	StatusDisabled Status = "disabled"
	StatusDeleted  Status = "deleted"
)

// OnDelete runs fn with the user's ID when the provider says the user was
// deleted, e.g. to revoke their API tokens. An error makes the provider
// try again, so fn must be safe to repeat. Call it before the app starts.
func (o *OIDC) OnDelete(fn func(ctx context.Context, id string) error) {
	o.onDelete = append(o.onDelete, fn)
}

type logoutToken struct {
	subject string
	issued  time.Time
	events  map[string]json.RawMessage
}

// isLogoutToken reports whether claims have the back-channel logout event.
func isLogoutToken(events map[string]json.RawMessage) bool {
	_, ok := events[eventLogout]
	return ok
}

func (o *OIDC) verifyLogoutToken(ctx context.Context, raw string) (*logoutToken, error) {
	if _, err := o.discover(ctx); err != nil {
		return nil, err
	}
	var fetchErr error
	tok, err := o.verifier(o.cfg.ClientID).Verify(withFetchErr(ctx, &fetchErr), raw)
	if fetchErr != nil {
		return nil, fmt.Errorf("%w: %w", auth.ErrUnavailable, fetchErr)
	}
	if err != nil {
		return nil, err
	}
	var c struct {
		Nonce  *string                    `json:"nonce"`
		Events map[string]json.RawMessage `json:"events"`
	}
	if err := tok.Claims(&c); err != nil {
		return nil, err
	}
	switch {
	case !isLogoutToken(c.Events):
		return nil, errors.New("not a logout token")
	case c.Nonce != nil:
		return nil, errors.New("a logout token must not have a nonce")
	case tok.Subject == "":
		return nil, errors.New("a logout token without sub (sid alone isn't supported)")
	}
	return &logoutToken{subject: tok.Subject, issued: tok.IssuedAt, events: c.Events}, nil
}

func (o *OIDC) backchannelLogout(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	w.Header().Set("Cache-Control", "no-store")
	tok, err := o.verifyLogoutToken(ctx, r.PostFormValue("logout_token"))
	switch {
	case errors.Is(err, auth.ErrUnavailable):
		o.log.WarnContext(ctx, "back-channel logout", "err", err)
		problem.Write(w, r, problem.New(http.StatusServiceUnavailable, ""))
		return
	case err != nil:
		o.log.WarnContext(ctx, "back-channel logout refused", "err", err)
		problem.Write(w, r, problem.New(http.StatusBadRequest, "invalid logout token"))
		return
	}
	if err := o.endAccess(ctx, tok); err != nil {
		o.log.ErrorContext(ctx, "back-channel logout", "user", tok.subject, "err", err)
		problem.Write(w, r, problem.New(http.StatusInternalServerError, ""))
		return
	}
	w.WriteHeader(http.StatusOK)
}

// endAccess does what tok says. Blocking comes before ending the sessions:
// if a later step fails the provider retries, and meanwhile the user is out.
func (o *OIDC) endAccess(ctx context.Context, tok *logoutToken) error {
	if err := o.applyEvents(ctx, tok); err != nil {
		return err
	}
	if _, ok := tok.events[eventPurged]; ok {
		for _, fn := range o.onDelete {
			if err := fn(ctx, tok.subject); err != nil {
				return err
			}
		}
	}
	n, err := o.sessions.DestroyOwner(ctx, tok.subject, nil)
	if err != nil {
		return err
	}
	o.log.InfoContext(ctx, "signed out by the provider", "user", tok.subject, "sessions", n)
	return nil
}

// applyEvents stores the user's status and roles from tok, unless a newer
// message already did.
func (o *OIDC) applyEvents(ctx context.Context, tok *logoutToken) error {
	if o.db == nil {
		return nil
	}
	issued := tok.issued.UnixMilli()
	has := func(event string) bool { _, ok := tok.events[event]; return ok }
	var status Status
	switch {
	case has(eventPurged):
		status = StatusDeleted
	case has(eventDisabled):
		status = StatusDisabled
	case has(eventEnabled):
		status = StatusActive
	}
	if status != "" {
		// Deleted is final here; only a new sign-in shows otherwise.
		if _, err := o.db.ExecContext(ctx, o.q(`UPDATE tegel_oidc_users SET status = $1, status_ms = $2 WHERE id = $3 AND status_ms <= $4 AND status <> 'deleted'`),
			string(status), issued, tok.subject, issued); err != nil {
			return fmt.Errorf("storing the user's status: %w", err)
		}
	}
	roles, ok, err := o.changedRoles(tok.events[eventClaims])
	if err != nil || !ok {
		return err
	}
	if _, err := o.db.ExecContext(ctx, o.q(`UPDATE tegel_oidc_users SET roles = $1, status_ms = $2 WHERE id = $3 AND status_ms <= $4`),
		roles, issued, tok.subject, issued); err != nil {
		return fmt.Errorf("storing the user's roles: %w", err)
	}
	return nil
}

// changedRoles returns the roles in a token-claims-change event as stored,
// and false when the event doesn't have the roles claim.
func (o *OIDC) changedRoles(event json.RawMessage) (string, bool, error) {
	if event == nil {
		return "", false, nil
	}
	var e struct {
		Claims map[string]any `json:"claims"`
	}
	if err := json.Unmarshal(event, &e); err != nil {
		return "", false, fmt.Errorf("token-claims-change event: %w", err)
	}
	root, _, _ := strings.Cut(o.cfg.RolesClaim, ".")
	if _, ok := e.Claims[root]; !ok {
		return "", false, nil
	}
	roles, err := json.Marshal(stringsAt(e.Claims, o.cfg.RolesClaim))
	return string(roles), true, err
}
