// Command minimal is a tegel service.
package main

import (
	"github.com/iszla/tegel/core"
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
	// Add modules here, e.g. db := sqlite.New(app); openapi.New(app).
	_ = app
}
