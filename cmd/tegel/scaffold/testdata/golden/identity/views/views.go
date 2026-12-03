// Package views holds the server-rendered pages: templates/ and static/
// are embedded in the binary.
package views

import (
	"embed"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/ssr"
)

// FS holds templates/ and static/.
//
//go:embed templates static
var FS embed.FS

// Register adds the page routes. Protect guards every form POST.
func Register(app *core.App, pages *ssr.Pages) {
	app.Routes(func(r chi.Router) {
		r.Group(func(r chi.Router) {
			r.Use(pages.Protect)
			r.Get("/welcome", func(w http.ResponseWriter, r *http.Request) {
				pages.Render(w, r, "welcome", "gate")
			})
		})
	})
}
