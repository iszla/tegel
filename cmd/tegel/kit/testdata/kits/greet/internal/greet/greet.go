// Package greet counts greetings: a tiny kit for testing kit copies.
package greet

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/ssr"
)

// New serves GET /greet.
func New(app *core.App, d *db.DB, pages *ssr.Pages) {
	app.Routes(func(r chi.Router) {
		r.Get("/greet", func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			if _, err := d.ExecContext(ctx, `INSERT INTO greet_hellos (said_at) VALUES (CURRENT_TIMESTAMP)`); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			var n int
			if err := d.QueryRowContext(ctx, `SELECT COUNT(*) FROM greet_hellos`).Scan(&n); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			pages.Render(w, r, "greet/hi", n)
		})
	})
}
