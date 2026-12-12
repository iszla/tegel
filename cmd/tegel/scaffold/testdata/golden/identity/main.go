// Command gate is a tegel service.
package main

import (
	"io/fs"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/audit"
	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/auth/local"
	"github.com/iszla/tegel/modules/auth/totp"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/i18n"
	"github.com/iszla/tegel/modules/images"
	"github.com/iszla/tegel/modules/jobs"
	"github.com/iszla/tegel/modules/keyring"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/openapi"
	"github.com/iszla/tegel/modules/session"
	"github.com/iszla/tegel/modules/spa"
	"github.com/iszla/tegel/modules/ssr"
	"github.com/iszla/tegel/modules/storage"
	"github.com/iszla/tegel/modules/tenant"

	"github.com/acme/gate/internal/hello"
	"github.com/acme/gate/locales"
	"github.com/acme/gate/migrations"
	"github.com/acme/gate/views"
	"github.com/acme/gate/web"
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
	imgs := images.New(app)
	_ = imgs // imgs.Process(upload), imgs.Variants(img)
	migrate.New(app, db, migrations.FS)
	keys := keyring.New(app)
	auditLog := audit.New(app, db)
	_ = auditLog // auditLog.Record(ctx, audit.Event{Action: "user.created", Target: id})
	store := storage.New(app)
	_ = store // uploads := store.Dir("uploads")
	tenants := tenant.New(app)
	_ = tenants // routes: r.With(tenant.Required); queries: tenant.From(ctx)
	sm := session.New(app, session.WithStore(session.NewSQLStore(db)))
	users := local.New(app, db, local.WithSessionRoutes())
	second := totp.New(app, db, keys)
	_, _ = users, second // after users.Verify: second.Verify(ctx, user.ID, code)
	authn := auth.New(app, auth.Session(sm))
	authn.CheckSubjects(users.Active) // disabled and deleted users lose their sessions and tokens
	_ = authn                         // r.With(authn.Require(auth.Roles("admin"))).Get(...)
	api := openapi.New(app)
	hello.Register(api)
	j := jobs.New(app, jobs.WithStore(jobs.NewSQLStore(db)), jobs.WithTenant(tenant.Lookup, tenant.With))
	_ = j // j.Every("cleanup", time.Hour, fn), j.Cron("report", "0 3 * * *", fn)
	pages := ssr.New(app, views.FS)
	views.Register(app, pages)
	tr := i18n.New(app, locales.FS)
	_ = tr // l := tr.For(ctx); l.T("hello", "Name", name), l.Date(t), l.Money(12500, "SEK")
	spa.New(app, frontend)
}
