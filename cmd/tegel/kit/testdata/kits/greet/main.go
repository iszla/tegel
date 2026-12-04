// Command greetkit runs the greet kit on its own.
package main

import (
	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/ssr"

	"example.com/greetkit/internal/greet"
	"example.com/greetkit/migrations"
	"example.com/greetkit/views"
)

func main() {
	app := core.New()
	db := sqlite.New(app)
	migrate.New(app, db, migrations.FS)
	pages := ssr.New(app, views.FS)
	greet.New(app, db, pages)
	app.Run()
}
