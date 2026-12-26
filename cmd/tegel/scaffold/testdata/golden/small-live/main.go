// Command pulse is a tegel service.
package main

import (
	"io/fs"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/auth/local"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/live"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/session"
	"github.com/iszla/tegel/modules/spa"
	"github.com/iszla/tegel/modules/tenant"

	"github.com/acme/pulse/migrations"
	"github.com/acme/pulse/web"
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
	users := local.New(app, db, local.WithSessionRoutes())
	_ = users // users.Create(ctx, local.NewUser{...}), users.Verify(ctx, name, password)
	authn := auth.New(app, auth.Session(sm))
	authn.CheckSubjects(users.Active) // disabled and deleted users lose their sessions and tokens
	_ = authn                         // r.With(authn.Require(auth.Roles("admin"))).Get(...)
	lv := live.New(app, db, live.SignedIn(tenants))
	_ = lv // lv.Topics(live.Family{Prefix: "order:"}); in a write: lv.Publish(ctx, tx, topic, scope, event)
	spa.New(app, frontend)
}
