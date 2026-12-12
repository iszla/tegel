//go:build integration

package workspace_test

import (
	"testing"

	"github.com/iszla/tegel/kits/workspace/internal/workspace"
	"github.com/iszla/tegel/modules/db/postgres"
	"github.com/iszla/tegel/modules/tenant/tenanttest"
	"github.com/iszla/tegel/tegeltest"
	"github.com/iszla/tegel/tegeltest/containers"
)

// TestPostgres runs every query on Postgres, the upserts twice.
func TestPostgres(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_URL="+containers.Postgres(t), "TEGEL_TENANT_MODE=path", "TEGEL_TENANT_TENANTS="+tenanttest.TenantA+","+tenanttest.TenantB))
	e := startOn(t, app, postgres.New(app), func(ws *workspace.Workspace) { ws.Allow(workspace.Staff, "a.view") })
	olle := as(tenanttest.TenantA, "olle")
	for _, lang := range []string{"en", "sv"} {
		must(t, e.ws.SetCompany(olle, "Acme", lang))
		must(t, e.ws.SetChoices(olle, workspace.Choices{Language: lang, Theme: "dark"}))
	}
	if c, err := e.ws.Company(olle); err != nil || c.Name != "Acme" || c.Language != "sv" {
		t.Fatalf("%+v %v", c, err)
	}
	if c, err := e.ws.Choices(olle); err != nil || c != (workspace.Choices{Language: "sv", Theme: "dark"}) {
		t.Fatalf("%+v %v", c, err)
	}
	tenanttest.Schema(t, e.db, "workspace_companies", "workspace_people", "workspace_role_permissions")
}

// TestAutomationsOnPostgres has a transaction open while rules are found.
func TestAutomationsOnPostgres(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_URL="+containers.Postgres(t), "TEGEL_TENANT_MODE=path", "TEGEL_TENANT_TENANTS="+tenanttest.TenantA+","+tenanttest.TenantB))
	openBakery(t, app, postgres.New(app)).everything()
}
