// Command portal is a tegel service.
package main

import (
	"io/fs"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/auth/oidc"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/openapi"
	"github.com/iszla/tegel/modules/session"
	"github.com/iszla/tegel/modules/spa"
	"github.com/iszla/tegel/modules/tenant"

	"github.com/acme/portal/internal/hello"
	"github.com/acme/portal/migrations"
	"github.com/acme/portal/web"
)

func main() {
	app := core.New()
	wire(app, web.Dist())
	app.Run()
}

// wire registers the modules. Construction order is start order, and stop
// runs in reverse. Constructors never do I/O: they read config and register
// hooks, so a misconfiguration is reported for every module at once.
func wire(app *core.App, frontend fs.FS) {
	db := sqlite.New(app)
	migrate.New(app, db, migrations.FS)
	tenants := tenant.New(app)
	_ = tenants // routes: r.With(tenant.Required); queries: tenant.From(ctx)
	sm := session.New(app, session.WithStore(session.NewSQLStore(db)))
	users := oidc.New(app, oidc.WithSession(sm), oidc.WithUserStore(db)) // JWTs for API clients: add users.Bearer() to auth.New
	_ = users                                                            // users.Get(ctx, id), users.SearchPeople(ctx, "anna", 10)
	authn := auth.New(app, auth.Session(sm))
	authn.CheckSubjects(users.Active) // roles gone at the latest sign-in also leave older sessions and tokens
	_ = authn                         // r.With(authn.Require(auth.Roles("admin"))).Get(...)
	az := authz.New(app, db, authz.WithBootstrapRole("admin"), authz.WithTenants(tenants))
	_ = az // az.PutRole(ctx, authz.Role{...}); r.With(az.Require("task.edit", scopeFn)); az.Can(ctx, perm, scope)
	api := openapi.New(app)
	hello.Register(api)
	spa.New(app, frontend)
}
