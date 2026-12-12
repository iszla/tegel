// Package locales holds the texts of every language.
package locales

import "embed"

// FS has a file per language. English is used where a translation is missing.
//
//go:embed *.yaml
var FS embed.FS
