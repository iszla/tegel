package scaffold_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/iszla/tegel/cmd/tegel/catalog"
	"github.com/iszla/tegel/cmd/tegel/scaffold"
)

func cat(t *testing.T) *catalog.Catalog {
	t.Helper()
	c, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func ids(ms []catalog.Module) []string {
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = m.ID
	}
	return out
}

func TestCatalogListsModulesInWiringOrder(t *testing.T) {
	got := ids(cat(t).Modules)
	want := []string{"telemetry", "markdown", "ratelimit", "se", "sse", "sqlite", "postgres", "images", "migrate", "keyring", "audit", "storage", "tenant", "session", "auth-local", "auth-oidc", "auth-tokens", "auth-totp", "auth", "authz", "openapi", "live", "inbox", "jobs", "webhooks", "mail", "automations", "ssr", "i18n", "mcp", "spa"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	for _, m := range cat(t).Modules {
		if m.Title == "" || m.Description == "" || m.Path == "" {
			t.Errorf("%s: incomplete metadata %+v", m.ID, m)
		}
	}
}

func TestResolvePullsInDependenciesAndOrders(t *testing.T) {
	c := cat(t)
	for in, want := range map[string]string{
		"":                        "",
		"spa,openapi":             "openapi,spa",
		"migrate":                 "sqlite,migrate", // a database is required; sqlite is the default
		"migrate,postgres":        "postgres,migrate",
		"OpenAPI, SQLite , ":      "sqlite,migrate,openapi", //nolint:gocritic // the whitespace is what is tested
		"auth-totp":               "sqlite,migrate,keyring,session,auth-local,auth-totp,auth",
		"group:users":             "sqlite,migrate,session,auth-local,auth",
		"auth-oidc,group:users":   "sqlite,migrate,session,auth-oidc,auth",
		"group:database":          "sqlite,migrate",                           // a kit's requirement: the group's default; module tables need migrate
		"postgres,group:database": "postgres,migrate",                         // or the module already picked
		"authz":                   "sqlite,migrate,tenant,session,auth,authz", // authz needs a request tenant
		"live":                    "sqlite,migrate,tenant,session,auth,live",  // everybody signed in may listen
		"live,inbox":              "sqlite,migrate,tenant,session,auth,authz,live,inbox",
	} {
		got, err := c.Resolve(strings.Split(in, ","))
		if err != nil {
			t.Fatalf("%q: %v", in, err)
		}
		if strings.Join(ids(got), ",") != want {
			t.Errorf("%q: got %v want %s", in, ids(got), want)
		}
	}
}

func TestResolveRejectsUnknownAndConflicting(t *testing.T) {
	c := cat(t)
	if _, err := c.Resolve([]string{"kafka"}); err == nil || !strings.Contains(err.Error(), "kafka") || !strings.Contains(err.Error(), "openapi") {
		t.Fatalf("unknown: %v", err)
	}
	if _, err := c.Resolve([]string{"sqlite", "postgres"}); err == nil || !strings.Contains(err.Error(), "database") {
		t.Fatalf("conflict: %v", err)
	}
}

func TestOptionsValidation(t *testing.T) {
	for _, o := range []scaffold.Options{
		{Name: "", Module: "github.com/acme/shop"},
		{Name: "shop", Module: ""},
		{Name: "Shop!", Module: "github.com/acme/shop"},
		{Name: "shop", Module: "not a module path"},
	} {
		if err := o.Validate(); err == nil {
			t.Errorf("expected error for %+v", o)
		}
	}
	if err := (scaffold.Options{Name: "shop-api", Module: "github.com/acme/shop-api"}).Validate(); err != nil {
		t.Fatal(err)
	}
}
