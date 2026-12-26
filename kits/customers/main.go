// Command customers runs the customers kit on its own: the test bed for the
// code `tegel add kit customers` copies into a service.
package main

import (
	"io/fs"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/audit"
	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/auth/local"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/automations"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/i18n"
	"github.com/iszla/tegel/modules/inbox"
	"github.com/iszla/tegel/modules/jobs"
	"github.com/iszla/tegel/modules/live"
	"github.com/iszla/tegel/modules/mcp"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/openapi"
	"github.com/iszla/tegel/modules/session"
	"github.com/iszla/tegel/modules/spa"
	"github.com/iszla/tegel/modules/tenant"

	"github.com/iszla/tegel/kits/customers/internal/customers"
	"github.com/iszla/tegel/kits/customers/internal/workspace"
	"github.com/iszla/tegel/kits/customers/locales"
	"github.com/iszla/tegel/kits/customers/migrations"
	"github.com/iszla/tegel/kits/customers/web"
)

func main() {
	app := core.New()
	wire(app, web.Dist())
	app.Run()
}

// wire is what a generated service's wire() looks like with the kit.
func wire(app *core.App, frontend fs.FS) {
	db := sqlite.New(app)
	migrate.New(app, db, migrations.FS)
	tenants := tenant.New(app)
	sm := session.New(app, session.WithStore(session.NewSQLStore(db)))
	users := local.New(app, db, local.WithSessionRoutes())
	tokens := auth.NewTokens(app, db)
	authn := auth.New(app, auth.Session(sm), tokens)
	authn.CheckSubjects(users.Active)
	auditLog := audit.New(app, db)
	az := authz.New(app, db, authz.WithAudit(auditLog), authz.WithBootstrapRole("admin"), authz.WithTenants(tenants))
	lv := live.New(app, db, live.Grants(az))
	az.OnChange(lv.Invalidate)
	api := openapi.New(app)
	ib := inbox.New(app, db, az, inbox.WithLive(lv))
	spa.New(app, frontend)
	j := jobs.New(app, jobs.WithStore(jobs.NewSQLStore(db)), jobs.WithTenant(tenant.Lookup, tenant.With))
	rules := automations.New(app, db, j, az)
	tr := i18n.New(app, locales.FS)
	assistants := mcp.New(app, tokens)
	ws := workspace.New(app, workspace.Deps{DB: db, Authz: az, People: users, Tenants: tenants, Texts: tr, API: api, Inbox: ib, Live: lv, Rules: rules, MCP: assistants, Audit: auditLog})
	customers.New(app, ws)
}
