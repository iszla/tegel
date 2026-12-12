// Command tracker runs the tracker kit on its own: the test bed for the
// code `tegel add kit tracker` copies into a service.
package main

import (
	"io/fs"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/audit"
	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/auth/local"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/inbox"
	"github.com/iszla/tegel/modules/jobs"
	"github.com/iszla/tegel/modules/keyring"
	"github.com/iszla/tegel/modules/live"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/openapi"
	"github.com/iszla/tegel/modules/session"
	"github.com/iszla/tegel/modules/spa"
	"github.com/iszla/tegel/modules/storage"
	"github.com/iszla/tegel/modules/tenant"
	"github.com/iszla/tegel/modules/webhooks"

	"github.com/iszla/tegel/kits/tracker/internal/tracker"
	"github.com/iszla/tegel/kits/tracker/migrations"
	"github.com/iszla/tegel/kits/tracker/web"
)

func main() {
	app := core.New()
	wire(app, web.Dist())
	app.Run()
}

// wire is what a generated service's wire() looks like with the kit. The
// tenant resolver comes before auth, so API tokens can check their tenant.
func wire(app *core.App, frontend fs.FS) {
	db := sqlite.New(app)
	migrate.New(app, db, migrations.FS)
	tenants := tenant.New(app)
	sm := session.New(app, session.WithStore(session.NewSQLStore(db)))
	users := local.New(app, db, local.WithSessionRoutes())
	tokens := auth.NewTokens(app, db)
	authn := auth.New(app, auth.Session(sm), tokens)
	authn.CheckSubjects(users.Active)
	log := audit.New(app, db)
	az := authz.New(app, db, authz.WithAudit(log), authz.WithBootstrapRole("admin"), authz.WithTenants(tenants))
	lv := live.New(app, db, az)
	az.OnChange(lv.Invalidate)
	api := openapi.New(app)
	spa.New(app, frontend)
	j := jobs.New(app, jobs.WithStore(jobs.NewSQLStore(db)))
	ib := inbox.New(app, db, az, inbox.WithLive(lv))
	keys := keyring.New(app)
	hooks := webhooks.New(app, db, j, keys, webhooks.AuthzAccess(az, "webhooks.receive"))
	store := storage.New(app)
	tracker.New(app, tracker.Deps{DB: db, Authz: az, People: tracker.UserPeople(users), SignInURL: users.SignInURL(), API: api, Live: lv, Jobs: j, Inbox: ib, Attachments: store.Dir("attachments"), Tokens: tokens, Webhooks: hooks})
}
