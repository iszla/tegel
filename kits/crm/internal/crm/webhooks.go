package crm

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/iszla/tegel/kits/crm/internal/workspace"
	"github.com/iszla/tegel/modules/webhooks"
)

// Hooks lists the addresses people added that are told about events, not
// those of apps, which belong to whatever installed the app. Needs
// workspace.PermAdmin, as the two below do.
func (c *CRM) Hooks(ctx context.Context) ([]webhooks.Subscription, error) {
	if err := c.may(ctx, workspace.PermAdmin); err != nil {
		return nil, err
	}
	all, err := c.hooks.Subscriptions(ctx, "")
	return slices.DeleteFunc(all, func(s webhooks.Subscription) bool { return !persons(s) }), err
}

func persons(s webhooks.Subscription) bool { return strings.HasPrefix(s.Owner, "user:") }

// AddHook tells an address about events ("deal.*", "deal.won") and returns
// the secret it can check them with, which is shown only now. Events are
// sent for as long as the caller is an owner of the company.
func (c *CRM) AddHook(ctx context.Context, url string, events []string) (secret string, err error) {
	if err := c.may(ctx, workspace.PermAdmin); err != nil {
		return "", err
	}
	_, secret, err = c.hooks.Subscribe(ctx, webhooks.NewSubscription{URL: url, Owner: "user:" + workspace.UserID(ctx), Events: events})
	if errors.Is(err, webhooks.ErrInvalid) {
		return "", refuse("crm.webhook")
	}
	return secret, err
}

// DeleteHook stops telling an address.
func (c *CRM) DeleteHook(ctx context.Context, id string) error {
	if err := c.may(ctx, workspace.PermAdmin); err != nil {
		return err
	}
	s, err := c.hooks.Get(ctx, id)
	if err == nil && !persons(s) {
		return workspace.ErrNotFound
	}
	if err == nil {
		err = c.hooks.Delete(ctx, id)
	}
	if errors.Is(err, webhooks.ErrNotFound) {
		return workspace.ErrNotFound
	}
	return err
}
