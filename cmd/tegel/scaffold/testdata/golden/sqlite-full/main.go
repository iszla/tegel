// Command shop is a tegel service.
package main

import (
	"io/fs"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/openapi"
	"github.com/iszla/tegel/modules/spa"
	"github.com/iszla/tegel/modules/telemetry"

	"github.com/acme/shop/internal/hello"
	"github.com/acme/shop/migrations"
	"github.com/acme/shop/web"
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
	telemetry.New(app)
	db := sqlite.New(app)
	migrate.New(app, db, migrations.FS)
	api := openapi.New(app)
	hello.Register(api)
	spa.New(app, frontend)
}
