// Command orders is a tegel service.
package main

import (
	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/db/postgres"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/openapi"
	"github.com/iszla/tegel/modules/session"

	"github.com/acme/orders/internal/hello"
	"github.com/acme/orders/migrations"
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
	db := postgres.New(app)
	migrate.New(app, db, migrations.FS)
	session.New(app, session.WithStore(session.NewSQLStore(db)))
	api := openapi.New(app)
	hello.Register(api)
}
