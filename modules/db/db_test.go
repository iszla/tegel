package db_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/tegeltest"
)

func register(t *testing.T, fc *fakeConnector, env ...string) (*db.DB, *tegeltest.Server) {
	t.Helper()
	app := tegeltest.New(t, tegeltest.WithEnv(env...))
	cfg := db.DefaultConfig()
	if err := app.Bind("db", &cfg); err != nil {
		t.Fatal(err)
	}
	d := db.Register(app, "db", db.SQLite, cfg, func(context.Context) (*sql.DB, error) {
		return sql.OpenDB(fc), nil
	})
	return d, tegeltest.Start(t, app)
}

func TestRegisterConnectsOnStartAndAddsHealthCheck(t *testing.T) {
	fc := &fakeConnector{}
	d, srv := register(t, fc)
	if d.SQL() == nil || d.Dialect() != db.SQLite || d.Name() != "db" {
		t.Fatalf("db %+v", d)
	}
	res := srv.GetManagement("/health/ready")
	if res.Status != http.StatusOK || !strings.Contains(res.Body, `"db":{"status":"up"}`) {
		t.Fatalf("health %+v", res)
	}
	if _, err := d.ExecContext(context.Background(), "UPDATE x"); err != nil {
		t.Fatal(err)
	}
}

func TestConnectRetriesUntilTheDatabaseIsUp(t *testing.T) {
	fc := &fakeConnector{pingFails: 2}
	register(t, fc, "TEGEL_DB_CONNECT_TIMEOUT=5s")
	if pings, _, _ := fc.stats(); pings < 3 {
		t.Fatalf("pings = %d", pings)
	}
}

func TestConnectTimeoutFailsStart(t *testing.T) {
	fc := &fakeConnector{pingFails: 1 << 30}
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_CONNECT_TIMEOUT=300ms"))
	cfg := db.DefaultConfig()
	_ = app.Bind("db", &cfg)
	db.Register(app, "db", db.Postgres, cfg, func(context.Context) (*sql.DB, error) { return sql.OpenDB(fc), nil })
	start := time.Now()
	err := app.Start(context.Background())
	if err == nil || !strings.Contains(err.Error(), "db") || time.Since(start) > 3*time.Second {
		t.Fatalf("err %v after %v", err, time.Since(start))
	}
}

func TestOpenErrorFailsStart(t *testing.T) {
	app := tegeltest.New(t)
	db.Register(app, "db", db.Postgres, db.DefaultConfig(), func(context.Context) (*sql.DB, error) {
		return nil, errors.New("bad dsn")
	})
	if err := app.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "bad dsn") {
		t.Fatalf("err = %v", err)
	}
}

func TestTxCommitsRollsBackAndRepanics(t *testing.T) {
	fc := &fakeConnector{}
	d, _ := register(t, fc)
	ctx := context.Background()

	if err := d.Tx(ctx, func(*sql.Tx) error { return nil }); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("boom")
	if err := d.Tx(ctx, func(*sql.Tx) error { return boom }); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	func() {
		defer func() {
			if v := recover(); fmt.Sprint(v) != "kaboom" {
				t.Fatalf("recovered %v", v)
			}
		}()
		_ = d.Tx(ctx, func(*sql.Tx) error { panic("kaboom") })
	}()
	if _, commits, rollbacks := fc.stats(); commits != 1 || rollbacks != 2 {
		t.Fatalf("commits %d rollbacks %d", commits, rollbacks)
	}
}

func TestUseBeforeStartPanicsClearly(t *testing.T) {
	app := tegeltest.New(t)
	d := db.Register(app, "reports", db.Postgres, db.DefaultConfig(), func(context.Context) (*sql.DB, error) { return nil, nil })
	defer func() {
		if v := recover(); !strings.Contains(fmt.Sprint(v), "reports") || !strings.Contains(fmt.Sprint(v), "before the app started") {
			t.Fatalf("recovered %v", v)
		}
	}()
	d.SQL()
}

func TestPlaceholders(t *testing.T) {
	if db.Postgres.Placeholder(2) != "$2" || db.SQLite.Placeholder(2) != "?" {
		t.Fatal("placeholders")
	}
}

func TestPoolConfigValidation(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_POOL_MAX_OPEN_CONNS=-1"))
	cfg := db.DefaultConfig()
	if err := app.Bind("db", &cfg); err == nil {
		t.Fatal("expected validation error")
	}
}
