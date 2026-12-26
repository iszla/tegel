// Package tenant tells which tenant a request belongs to, so code that
// stores data per tenant (kits) can filter every query by it.
package tenant

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/core/problem"
)

// Modes.
const (
	Single = "single"
	Host   = "host"
	Path   = "path"
)

// Config is the tenant section.
type Config struct {
	// Mode is single (every request is Default), host or path.
	Mode string `config:"mode"`
	// Default is the tenant in single mode.
	Default string `config:"default"`
	// Hosts maps a host name to a tenant (host mode).
	Hosts map[string]string `config:"hosts"`
	// Tenants are the tenants of path mode, the first path segment.
	Tenants []string `config:"tenants"`
}

var validID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

func checkID(what, id string) error {
	if !validID.MatchString(id) {
		return fmt.Errorf("%s %q must be 1-63 lowercase letters, digits and -", what, id)
	}
	return nil
}

// CheckID reports whether id is a valid tenant ID, for commands and
// provisioning code that take one from a person.
func CheckID(id string) error { return checkID("tenant", id) }

// Validate checks the config.
func (c Config) Validate() error {
	var errs []error
	switch c.Mode {
	case Single:
		errs = append(errs, checkID("default", c.Default))
	case Host:
		if len(c.Hosts) == 0 {
			errs = append(errs, errors.New("host mode needs hosts"))
		}
		for h, id := range c.Hosts {
			errs = append(errs, checkID("tenant of host "+h, id))
		}
	case Path:
		if len(c.Tenants) == 0 {
			errs = append(errs, errors.New("path mode needs tenants"))
		}
		for _, id := range c.Tenants {
			errs = append(errs, checkID("tenant", id))
		}
	default:
		errs = append(errs, fmt.Errorf("mode %q must be single, host or path", c.Mode))
	}
	return errors.Join(errs...)
}

// Resolver attaches the tenant to each request.
type Resolver struct {
	cfg   Config
	hosts map[string]string
}

// New registers the resolver as middleware on the main router. Routes that
// need a tenant use Required.
func New(app *core.App) *Resolver {
	r := &Resolver{cfg: Config{Mode: Single, Default: "default"}}
	if app.Bind("tenant", &r.cfg) != nil {
		return r
	}
	r.hosts = make(map[string]string, len(r.cfg.Hosts))
	for h, id := range r.cfg.Hosts {
		r.hosts[strings.ToLower(h)] = id
	}
	app.Use(r.Middleware)
	return r
}

// Mode is how tenants are told apart: Single, Host or Path.
func (r *Resolver) Mode() string { return r.cfg.Mode }

// All lists the configured tenants, sorted, for work that runs outside a
// request (jobs iterate over them).
func (r *Resolver) All() []string {
	var ids []string
	switch r.cfg.Mode {
	case Single:
		ids = []string{r.cfg.Default}
	case Host:
		for _, id := range r.cfg.Hosts {
			ids = append(ids, id)
		}
	case Path:
		ids = slices.Clone(r.cfg.Tenants)
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

// Base is where tenant id's pages start, for a link from one tenant to
// another: "/acme" in path mode, "//acme.example" in host mode (the first
// of its hosts, without a port) and "" in single mode.
func (r *Resolver) Base(id string) string {
	switch r.cfg.Mode {
	case Path:
		return "/" + id
	case Host:
		var hosts []string
		for h, t := range r.hosts {
			if t == id {
				hosts = append(hosts, h)
			}
		}
		if len(hosts) > 0 {
			return "//" + slices.Min(hosts)
		}
	}
	return ""
}

// Middleware attaches the request's tenant, when it has one. In path mode
// it removes the /<tenant> prefix before routing, so routes are the same in
// every mode.
func (r *Resolver) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		ctx := req.Context()
		switch r.cfg.Mode {
		case Single:
			ctx = With(ctx, r.cfg.Default)
		case Host:
			host := req.Host
			if h, _, err := net.SplitHostPort(host); err == nil {
				host = h
			}
			if id, ok := r.hosts[strings.ToLower(host)]; ok {
				ctx = With(ctx, id)
			}
		case Path:
			first, rest, _ := strings.Cut(strings.TrimPrefix(routePath(req), "/"), "/")
			if slices.Contains(r.cfg.Tenants, first) {
				ctx = context.WithValue(With(ctx, first), prefixKey{}, "/"+first)
				if rc := chi.RouteContext(ctx); rc != nil {
					rc.RoutePath = "/" + rest
				}
			}
		}
		next.ServeHTTP(w, req.WithContext(ctx))
	})
}

func routePath(req *http.Request) string {
	if rc := chi.RouteContext(req.Context()); rc != nil && rc.RoutePath != "" {
		return rc.RoutePath
	}
	if req.URL.RawPath != "" {
		return req.URL.RawPath
	}
	return req.URL.Path
}

// Required answers 404 to requests without a tenant (an unknown host or
// path). Wrap every route that reads or writes tenant data with it.
func Required(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if _, ok := Lookup(req.Context()); !ok {
			problem.Write(w, req, problem.New(http.StatusNotFound, ""))
			return
		}
		next.ServeHTTP(w, req)
	})
}

type (
	idKey     struct{}
	prefixKey struct{}
)

// With returns ctx carrying tenant id, for jobs and tests.
func With(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, idKey{}, id)
}

// Lookup returns the tenant of ctx.
func Lookup(ctx context.Context) (string, bool) {
	id, ok := ctx.Value(idKey{}).(string)
	return id, ok && id != ""
}

// From returns the tenant of ctx. It panics when there is none: a query
// without a tenant could read every tenant's rows, so that is a bug, not a
// case to handle.
func From(ctx context.Context) string {
	id, ok := Lookup(ctx)
	if !ok {
		panic("tenant: no tenant in context (missing tenant.Required or tenant.With)")
	}
	return id
}

// Prefix is the path prefix of the request's tenant in path mode
// ("/acme"), and "" otherwise. Prepend it to links.
func Prefix(ctx context.Context) string {
	p, _ := ctx.Value(prefixKey{}).(string)
	return p
}
