// Command todo is the tegel example service: a todo API with SQLite,
// migrations, OpenAPI docs and an embedded React frontend.
package main

import (
	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/examples/todo/internal/server"
	"github.com/iszla/tegel/examples/todo/web"
)

func main() {
	app := core.New()
	server.Wire(app, web.Dist())
	app.Run()
}
