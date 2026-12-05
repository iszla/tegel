// Command tracker runs the tracker kit on its own: the test bed for the
// code `tegel add kit tracker` copies into a service.
package main

import (
	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/audit"
	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/auth/local"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/jobs"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/openapi"
	"github.com/iszla/tegel/modules/session"
	"github.com/iszla/tegel/modules/tenant"

	"github.com/iszla/tegel/kits/tracker/internal/tracker"
	"github.com/iszla/tegel/kits/tracker/migrations"
)

func main() {
	app := core.New()
	wire(app)
	app.Run()
}

// wire is what a generated service's wire() looks like with the kit. The
// tenant resolver comes before auth, so API tokens can check their tenant.
func wire(app *core.App) {
	db := sqlite.New(app)
	migrate.New(app, db, migrations.FS)
	tenant.New(app)
	sm := session.New(app, session.WithStore(session.NewSQLStore(db)))
	users := local.New(app, db, local.WithSessionRoutes())
	auth.New(app, auth.Session(sm))
	log := audit.New(app, db)
	az := authz.New(app, db, authz.WithAudit(log))
	api := openapi.New(app)
	j := jobs.New(app, jobs.WithStore(jobs.NewSQLStore(db)))
	tracker.New(app, tracker.Deps{DB: db, Authz: az, People: tracker.LocalPeople(users), API: api, Jobs: j})
}
