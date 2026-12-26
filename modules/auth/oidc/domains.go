package oidc

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"golang.org/x/oauth2"

	"github.com/iszla/tegel/modules/auth"
)

// The values of Config.Provider: how a provider tells which organisation's
// domain an account belongs to.
const (
	// ProviderStandard: email with email_verified, as in OpenID Connect
	// Core (Keycloak, grind, Zitadel, Auth0, …).
	ProviderStandard = "standard"
	// ProviderGoogle: hd, the account's Google Workspace domain. A personal
	// account can have a verified email address of any domain, also one from
	// a job its owner has left.
	ProviderGoogle = "google"
	// ProviderMicrosoft: email with xms_edov, an optional claim for "the
	// organisation of the account has proved that it owns the domain".
	// Without it, email is whatever an Entra admin wrote.
	ProviderMicrosoft = "microsoft"
)

func providers() []string { return []string{ProviderStandard, ProviderGoogle, ProviderMicrosoft} }

// providerOf recognises the providers whose email claim can't be trusted,
// so that nobody has to know that to be safe.
func providerOf(issuer string) string {
	u, err := url.Parse(issuer)
	if err != nil {
		return ProviderStandard
	}
	switch strings.ToLower(u.Hostname()) {
	case "accounts.google.com":
		return ProviderGoogle
	case "login.microsoftonline.com", "login.microsoftonline.us", "login.partner.microsoftonline.cn", "sts.windows.net":
		return ProviderMicrosoft
	}
	return ProviderStandard
}

// errDomain refuses an account outside AllowedDomains.
var errDomain = fmt.Errorf("%w: account not in allowed_domains", auth.ErrInvalidCredentials)

func (o *OIDC) validateDomains() error {
	var errs []error
	if !slices.Contains(providers(), o.cfg.Provider) {
		errs = append(errs, fmt.Errorf("provider: %q must be one of %s", o.cfg.Provider, strings.Join(providers(), ", ")))
	}
	if u, err := url.Parse(o.cfg.Issuer); err == nil && o.cfg.Provider == ProviderMicrosoft {
		if t, _, _ := strings.Cut(strings.TrimPrefix(u.Path, "/"), "/"); slices.Contains([]string{"common", "organizations", "consumers"}, t) {
			errs = append(errs, fmt.Errorf("issuer: %q is for accounts of any organisation, which isn't supported: use your tenant ID instead of %q", o.cfg.Issuer, t))
		}
	}
	for _, d := range o.cfg.AllowedDomains {
		if !strings.Contains(d, ".") || strings.ContainsAny(d, "*@:/ ") {
			errs = append(errs, fmt.Errorf("allowed_domains: %q must be a domain such as example.com", d))
		}
	}
	return errors.Join(errs...)
}

// checkDomain refuses accounts outside AllowedDomains, given the claims of
// a verified token.
func (o *OIDC) checkDomain(claims map[string]any) error {
	if len(o.cfg.AllowedDomains) == 0 {
		return nil
	}
	var domain string
	switch o.cfg.Provider {
	case ProviderGoogle:
		if domain, _ = claims["hd"].(string); domain == "" {
			return fmt.Errorf("%w: no hd claim (a personal account?)", errDomain)
		}
	default:
		proof := "email_verified"
		if o.cfg.Provider == ProviderMicrosoft {
			proof = "xms_edov"
		}
		if !isTrue(claims[proof]) {
			return fmt.Errorf("%w: %s is %v, not true", errDomain, proof, claims[proof])
		}
		email, _ := claims["email"].(string)
		domain = email[strings.LastIndex(email, "@")+1:]
		if domain == email {
			return fmt.Errorf("%w: no email address", errDomain)
		}
	}
	if !slices.ContainsFunc(o.cfg.AllowedDomains, func(d string) bool { return strings.EqualFold(d, domain) }) {
		return fmt.Errorf("%w: %q", errDomain, domain)
	}
	return nil
}

// isTrue reads a boolean claim. Some providers send it as text or a number.
func isTrue(v any) bool {
	switch v := v.(type) {
	case bool:
		return v
	case string:
		return v == "1" || strings.EqualFold(v, "true")
	case float64:
		return v == 1
	}
	return false
}

// domainHint asks Google to offer only accounts that may come in. Otherwise
// a browser with one, personal account is sent back with it every time.
// It is only a hint: the ID token decides.
func (o *OIDC) domainHint() []oauth2.AuthCodeOption {
	if o.cfg.Provider != ProviderGoogle || len(o.cfg.AllowedDomains) == 0 {
		return nil
	}
	hd := "*" // any organisation
	if len(o.cfg.AllowedDomains) == 1 {
		hd = o.cfg.AllowedDomains[0]
	}
	return []oauth2.AuthCodeOption{oauth2.SetAuthURLParam("hd", hd)}
}
