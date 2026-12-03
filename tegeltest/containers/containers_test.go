//go:build integration

package containers_test

import (
	"bufio"
	"context"
	"database/sql"
	"net"
	"net/url"
	"strings"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/iszla/tegel/tegeltest/containers"
)

func open(t *testing.T, dsn string) *sql.DB {
	t.Helper()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.PingContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestPostgresGivesEachTestAnIsolatedDatabase(t *testing.T) {
	a, b := containers.Postgres(t), containers.Postgres(t)
	ua, _ := url.Parse(a)
	ub, _ := url.Parse(b)
	if ua.Host != ub.Host || ua.Path == ub.Path {
		t.Fatalf("expected same server, different databases: %s vs %s", a, b)
	}
	ctx := context.Background()
	if _, err := open(t, a).ExecContext(ctx, "CREATE TABLE only_in_a (id int)"); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := open(t, b).QueryRowContext(ctx, "SELECT count(*) FROM information_schema.tables WHERE table_name = 'only_in_a'").Scan(&n); err != nil || n != 0 {
		t.Fatalf("n = %d, err = %v", n, err)
	}
}

func TestNATSIsReachableWithJetStream(t *testing.T) {
	u, err := url.Parse(containers.NATS(t))
	if err != nil || u.Scheme != "nats" {
		t.Fatalf("url %v err %v", u, err)
	}
	var d net.Dialer
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := d.DialContext(ctx, "tcp", u.Host)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "INFO ") || !strings.Contains(line, `"jetstream":true`) {
		t.Fatalf("banner %q err %v", line, err)
	}
}
