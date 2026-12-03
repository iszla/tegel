package postgres_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/db/postgres"
	"github.com/iszla/tegel/tegeltest"
)

func startErr(t *testing.T, env ...string) error {
	t.Helper()
	app := tegeltest.New(t, tegeltest.WithEnv(env...))
	postgres.New(app)
	return app.Start(context.Background())
}

func TestURLIsRequired(t *testing.T) {
	if err := startErr(t); err == nil || !strings.Contains(err.Error(), "url is required") {
		t.Fatalf("err = %v", err)
	}
}

func TestURLMustBePostgres(t *testing.T) {
	if err := startErr(t, "TEGEL_DB_URL=mysql://nope"); err == nil || !strings.Contains(err.Error(), "postgres://") {
		t.Fatalf("err = %v", err)
	}
}

func TestPasswordIsRedactedInConfigPrint(t *testing.T) {
	var out bytes.Buffer
	app := tegeltest.New(t,
		tegeltest.WithEnv("TEGEL_DB_URL=postgres://app:hunter2@db:5432/app"),
		tegeltest.WithCoreOptions(core.WithArgs([]string{"config", "print"}), core.WithStdout(&out)),
	)
	postgres.New(app)
	if err := app.RunContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "db.url") || strings.Contains(out.String(), "hunter2") {
		t.Fatalf("output:\n%s", out.String())
	}
}
