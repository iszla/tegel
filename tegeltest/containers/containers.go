// Package containers starts real dependencies for integration tests with
// testcontainers. Containers are shared per test binary (started on first
// use, removed by testcontainers' reaper when the process exits). Tests
// using it should carry the `integration` build tag.
package containers

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib" // database/sql driver for admin statements
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
)

// Images used by the helpers.
const (
	PostgresImage = "postgres:18-alpine"
	NATSImage     = "nats:2-alpine"
	PubSubImage   = "gcr.io/google.com/cloudsdktool/google-cloud-cli:emulators"
	RedisImage    = "redis:8-alpine"
	MailpitImage  = "axllent/mailpit:v1.35.0"
	KafkaImage    = "apache/kafka:4.1.0"
	RabbitMQImage = "rabbitmq:4-alpine"
	// LocalStackImage emulates AWS services (SNS and SQS here).
	LocalStackImage = "localstack/localstack:4"
)

type shared struct {
	once sync.Once
	url  string
	err  error
}

//nolint:gochecknoglobals // one container per test binary is the point
var (
	sharedPostgres shared
	sharedNATS     shared
	sharedPubSub   shared
	sharedAWS      shared
	sharedRedis    shared
	sharedMailpit  shared
	sharedRabbit   shared
	redisDB        atomic.Int32
)

func (s *shared) get(tb testing.TB, name string, start func(context.Context) (string, error)) string {
	tb.Helper()
	s.once.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		s.url, s.err = start(ctx)
	})
	if s.err != nil {
		tb.Fatalf("containers: start %s: %v", name, s.err)
	}
	return s.url
}

// Postgres returns a DSN for a new, empty database on a shared Postgres
// server. The database is dropped when the test ends.
func Postgres(tb testing.TB) string {
	tb.Helper()
	admin := sharedPostgres.get(tb, "postgres", func(ctx context.Context) (string, error) {
		c, err := postgres.Run(ctx, PostgresImage,
			postgres.WithDatabase("tegel"),
			postgres.WithUsername("tegel"),
			postgres.WithPassword("tegel"),
			postgres.BasicWaitStrategies(),
		)
		if err != nil {
			return "", err
		}
		return c.ConnectionString(ctx, "sslmode=disable")
	})

	name := "t_" + randomHex()
	exec(tb, admin, "CREATE DATABASE "+name)
	tb.Cleanup(func() { exec(tb, admin, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)") })

	u, err := url.Parse(admin)
	if err != nil {
		tb.Fatalf("containers: parse dsn: %v", err)
	}
	u.Path = "/" + name
	return u.String()
}

func exec(tb testing.TB, dsn, stmt string) {
	tb.Helper()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		tb.Fatalf("containers: %v", err)
	}
	defer db.Close()
	if _, err := db.ExecContext(context.Background(), stmt); err != nil {
		tb.Fatalf("containers: %s: %v", stmt, err)
	}
}

func randomHex() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// NATS returns the nats:// URL of a shared NATS server with JetStream.
// Tests share the server, so use unique subjects and stream names.
func NATS(tb testing.TB) string {
	tb.Helper()
	return sharedNATS.get(tb, "nats", func(ctx context.Context) (string, error) {
		c, err := testcontainers.Run(ctx, NATSImage,
			testcontainers.WithCmd("-js"),
			testcontainers.WithExposedPorts("4222/tcp"),
			testcontainers.WithWaitStrategy(wait.ForLog("Server is ready")),
		)
		if err != nil {
			return "", err
		}
		endpoint, err := c.PortEndpoint(ctx, "4222/tcp", "nats")
		if err != nil {
			return "", fmt.Errorf("nats endpoint: %w", err)
		}
		return endpoint, nil
	})
}

// PubSub returns the host:port of a shared Google Pub/Sub emulator. Use a
// unique project ID per test to keep tests apart.
func PubSub(tb testing.TB) string {
	tb.Helper()
	return sharedPubSub.get(tb, "pubsub", func(ctx context.Context) (string, error) {
		c, err := testcontainers.Run(ctx, PubSubImage,
			testcontainers.WithCmd("gcloud", "beta", "emulators", "pubsub", "start", "--host-port=0.0.0.0:8085"),
			testcontainers.WithExposedPorts("8085/tcp"),
			testcontainers.WithWaitStrategy(wait.ForLog("Server started").WithStartupTimeout(2*time.Minute)),
		)
		if err != nil {
			return "", err
		}
		return c.PortEndpoint(ctx, "8085/tcp", "")
	})
}

// AWS returns the endpoint URL of a shared LocalStack running SNS, SQS and
// S3.
// Any credentials and region work against it.
func AWS(tb testing.TB) string {
	tb.Helper()
	return sharedAWS.get(tb, "localstack", func(ctx context.Context) (string, error) {
		c, err := testcontainers.Run(ctx, LocalStackImage,
			testcontainers.WithEnv(map[string]string{"SERVICES": "sns,sqs,s3"}),
			testcontainers.WithExposedPorts("4566/tcp"),
			testcontainers.WithWaitStrategy(wait.ForHTTP("/_localstack/health").WithPort("4566/tcp").WithStartupTimeout(2*time.Minute)),
		)
		if err != nil {
			return "", err
		}
		return c.PortEndpoint(ctx, "4566/tcp", "http")
	})
}

// Redis returns a redis:// URL for a shared Redis server. Each call gets
// its own logical database (1-15, then wrapping), so tests don't see each
// other's keys; tests in one binary that need more isolation should use
// key prefixes.
func Redis(tb testing.TB) string {
	tb.Helper()
	addr := sharedRedis.get(tb, "redis", func(ctx context.Context) (string, error) {
		c, err := testcontainers.Run(ctx, RedisImage,
			testcontainers.WithExposedPorts("6379/tcp"),
			testcontainers.WithWaitStrategy(wait.ForLog("Ready to accept connections")),
		)
		if err != nil {
			return "", err
		}
		return c.PortEndpoint(ctx, "6379/tcp", "")
	})
	return fmt.Sprintf("redis://%s/%d", addr, redisDB.Add(1)%15+1)
}

// Mailpit returns the SMTP address (host:port) and API base URL of a shared
// Mailpit, which captures every mail it receives.
func Mailpit(tb testing.TB) (smtpAddr, apiURL string) {
	tb.Helper()
	both := sharedMailpit.get(tb, "mailpit", func(ctx context.Context) (string, error) {
		c, err := testcontainers.Run(ctx, MailpitImage,
			testcontainers.WithExposedPorts("1025/tcp", "8025/tcp"),
			testcontainers.WithWaitStrategy(wait.ForHTTP("/livez").WithPort("8025/tcp")),
		)
		if err != nil {
			return "", err
		}
		smtp, err := c.PortEndpoint(ctx, "1025/tcp", "")
		if err != nil {
			return "", err
		}
		api, err := c.PortEndpoint(ctx, "8025/tcp", "http")
		return smtp + " " + api, err
	})
	smtpAddr, apiURL, _ = strings.Cut(both, " ")
	return smtpAddr, apiURL
}

// RabbitMQ returns an amqp:// URL for a shared RabbitMQ.
func RabbitMQ(tb testing.TB) string {
	tb.Helper()
	return sharedRabbit.get(tb, "rabbitmq", func(ctx context.Context) (string, error) {
		c, err := testcontainers.Run(ctx, RabbitMQImage,
			testcontainers.WithExposedPorts("5672/tcp"),
			testcontainers.WithWaitStrategy(wait.ForLog("Server startup complete").WithStartupTimeout(2*time.Minute)),
		)
		if err != nil {
			return "", err
		}
		addr, err := c.PortEndpoint(ctx, "5672/tcp", "")
		return "amqp://guest:guest@" + addr + "/", err
	})
}
