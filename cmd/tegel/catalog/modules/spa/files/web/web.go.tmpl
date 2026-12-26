// Package web embeds the built frontend (web/dist, produced by `npm run build`).
package web

import (
	"embed"
	"io/fs"

	// Makes the components in src/tegel/ui part of the service: `tegel sync` updates them.
	_ "github.com/iszla/tegel/modules/ui"
)

//go:embed all:dist
var dist embed.FS

// Dist returns the built frontend rooted at index.html.
func Dist() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err) // "dist" is a constant, valid path
	}
	return sub
}
