// Package server wires the todo service from tegel modules. main and the
// e2e tests both use it, so tests exercise exactly what ships.
package server

import (
	"io/fs"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/examples/todo/internal/store"
	"github.com/iszla/tegel/examples/todo/internal/todo"
	"github.com/iszla/tegel/examples/todo/migrations"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/openapi"
	"github.com/iszla/tegel/modules/spa"
)

// Wire registers every module on app; web is the built frontend.
func Wire(app *core.App, web fs.FS) {
	db := sqlite.New(app)
	migrate.New(app, db, migrations.FS)

	api := openapi.New(app, openapi.WithTitle("Todo API"), openapi.WithVersion("1.0.0"))
	todo.Register(api, store.New(db))

	spa.New(app, web)
}
