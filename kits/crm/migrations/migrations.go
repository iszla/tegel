// Package migrations holds the SQL migrations (Flyway-style names).
//
// In a service, migrations/ holds every migration: the modules' (copied by
// tegel) and the kit's. In the kit's own repo only the kit's files are
// here, so FS merges in the modules' migrations the way tegel numbers them.
package migrations

import (
	"embed"

	"github.com/iszla/tegel/modules/audit"
	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/auth/local"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/automations"
	"github.com/iszla/tegel/modules/inbox"
	"github.com/iszla/tegel/modules/jobs"
	"github.com/iszla/tegel/modules/live"
	"github.com/iszla/tegel/modules/mail"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/session"
	"github.com/iszla/tegel/modules/webhooks"
)

//go:embed *.sql required
var own embed.FS

// FS is the modules' migrations, then the kits'.
var FS = migrate.MustMerge( //nolint:gochecknoglobals // stands in for a service's embedded migrations.FS, which copied code refers to
	audit.Migrations,
	auth.Migrations,
	local.Migrations,
	authz.Migrations,
	session.Migrations,
	live.Migrations,
	inbox.Migrations,
	jobs.Migrations,
	automations.Migrations,
	mail.Migrations,
	webhooks.Migrations,
	own,
)
