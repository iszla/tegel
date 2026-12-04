package main

import (
	"embed"
	"io/fs"
)

// embeddedKits are the kits of this release, exported from the repo's
// kits/ by `task kits:sync` (a directory with a go.mod can't be embedded).
//
//go:embed all:_kits
var embeddedKits embed.FS

func kitsFS() fs.FS {
	s, err := fs.Sub(embeddedKits, "_kits")
	if err != nil {
		panic(err) // constant path
	}
	return s
}
