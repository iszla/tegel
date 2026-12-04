// Package views holds the server-rendered pages.
package views

import "embed"

// FS holds templates/ and static/.
//
//go:embed templates static
var FS embed.FS
