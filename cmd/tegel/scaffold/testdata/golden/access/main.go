// Command desk is a tegel service.
package main

import (
	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/audit"
	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/auth/local"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/automations"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/inbox"
	"github.com/iszla/tegel/modules/jobs"
	"github.com/iszla/tegel/modules/keyring"
	"github.com/iszla/tegel/modules/live"
	"github.com/iszla/tegel/modules/mail"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/openapi"
	"github.com/iszla/tegel/modules/session"
	"github.com/iszla/tegel/modules/tenant"
	"github.com/iszla/tegel/modules/webhooks"

	"github.com/acme/desk/internal/hello"
	"github.com/acme/desk/migrations"
)

func main() {
	app := core.New()
	wire(app)
	app.Run()
}

// wire registers the modules. Construction order is start order, and stop
// runs in reverse. Constructors never do I/O: they read config and register
// hooks, so a misconfiguration is reported for every module at once.
func wire(app *core.App) {
	db := sqlite.New(app)
	migrate.New(app, db, migrations.FS)
	keys := keyring.New(app)
	_ = keys // keys.Seal(secret, []byte("purpose:"+id)), keys.Open(...)
	auditLog := audit.New(app, db)
	_ = auditLog // auditLog.Record(ctx, audit.Event{Action: "user.created", Target: id})
	tenants := tenant.New(app)
	_ = tenants // routes: r.With(tenant.Required); queries: tenant.From(ctx)
	sm := session.New(app, session.WithStore(session.NewSQLStore(db)))
	users := local.New(app, db)
	_ = users // users.Create(ctx, local.NewUser{...}), users.Verify(ctx, name, password)
	authn := auth.New(app, auth.Session(sm))
	authn.CheckSubjects(users.Active) // disabled and deleted users lose their sessions and tokens
	_ = authn                         // r.With(authn.Require(auth.Roles("admin"))).Get(...)
	az := authz.New(app, db, authz.WithAudit(auditLog), authz.WithBootstrapRole("admin"), authz.WithTenants(tenants))
	_ = az // az.PutRole(ctx, authz.Role{...}); r.With(az.Require("task.edit", scopeFn)); az.Can(ctx, perm, scope)
	api := openapi.New(app)
	hello.Register(api)
	lv := live.New(app, db, live.Grants(az))
	az.OnChange(lv.Invalidate)
	_ = lv // lv.Topics(live.Family{Prefix: "order:"}); in a write: lv.Publish(ctx, tx, topic, scope, event)
	ib := inbox.New(app, db, az, inbox.WithLive(lv))
	_ = ib // ib.Kinds(...), ib.Source("thing:", resolve); in a write: ib.Notify(ctx, tx, inbox.Notification{...})
	j := jobs.New(app, jobs.WithStore(jobs.NewSQLStore(db)), jobs.WithTenant(tenant.Lookup, tenant.With))
	_ = j // j.Every("cleanup", time.Hour, fn), j.Cron("report", "0 3 * * *", fn)
	hooks := webhooks.New(app, db, j, keys, webhooks.AuthzAccess(az, "webhooks.receive"))
	_ = hooks // hooks.Subscribe(ctx, webhooks.NewSubscription{...}); in a write: hooks.Emit(ctx, tx, webhooks.Event{...}, build)
	mailer := mail.New(app, db, j)
	_ = mailer // in a write: mailer.Send(ctx, tx, mail.Message{To: ..., Subject: ..., Text: ...})
	rules := automations.New(app, db, j, az)
	_ = rules // rules.Register(automations.Kit{...}); in a write: rules.Raise(ctx, tx, automations.Event{...})
}
