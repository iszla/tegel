// Command blog runs the blog kit on its own: the test bed for the code
// `tegel add kit blog` copies into a service.
package main

import (
	"io/fs"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/auth/local"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/db/sqlite"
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

	"github.com/iszla/tegel/kits/blog/internal/blog"
	"github.com/iszla/tegel/kits/blog/migrations"
	"github.com/iszla/tegel/kits/blog/views"
	"github.com/iszla/tegel/kits/blog/web"
)

func main() {
	app := core.New()
	wire(app, web.Dist())
	app.Run()
}

// wire is what a generated service's wire() looks like with the kit.
func wire(app *core.App, frontend fs.FS) {
	db := sqlite.New(app)
	imgs := images.New(app)
	migrate.New(app, db, migrations.FS)
	keys := keyring.New(app)
	store := storage.New(app)
	tenants := tenant.New(app)
	sm := session.New(app, session.WithStore(session.NewSQLStore(db)))
	users := local.New(app, db, local.WithSessionRoutes())
	authn := auth.New(app, auth.Session(sm))
	authn.CheckSubjects(users.Active)
	az := authz.New(app, db, authz.WithBootstrapRole("admin"), authz.WithTenants(tenants))
	api := openapi.New(app)
	j := jobs.New(app, jobs.WithStore(jobs.NewSQLStore(db)))
	pages := ssr.New(app, views.FS)
	spa.New(app, frontend)
	blog.New(app, blog.Deps{DB: db, API: api, Pages: pages, Images: imgs, Storage: store, Jobs: j, Keys: keys, Tenants: tenants, Authors: blog.UserAuthors(users, tenants, az), SignInURL: users.SignInURL()})
}
