// Package views holds the server-rendered pages: templates/ and static/
// are embedded in the binary.
package views

import "embed"

// FS holds templates/ and static/.
//
//go:embed templates static
var FS embed.FS
