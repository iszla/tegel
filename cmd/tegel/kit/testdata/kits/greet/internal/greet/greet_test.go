package greet_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/ssr"
	"github.com/iszla/tegel/tegeltest"

	"example.com/greetkit/internal/greet"
	"example.com/greetkit/migrations"
	"example.com/greetkit/views"
)

func TestGreetCounts(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_PATH="+filepath.Join(t.TempDir(), "t.db")))
	db := sqlite.New(app)
	migrate.New(app, db, migrations.FS)
	greet.New(app, db, ssr.New(app, views.FS))
	srv := tegeltest.Start(t, app)
	srv.Get("/greet")
	if r := srv.Get("/greet"); !strings.Contains(r.Body, "said 2 times") {
		t.Fatalf("got %d %s", r.Status, r.Body)
	}
}
