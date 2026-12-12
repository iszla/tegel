// Package migrations embeds the SQL migrations (Flyway-style names).
package migrations

import "embed"

// FS holds the V*__*.sql and R__*.sql files.
//
//go:embed *.sql
var FS embed.FS
