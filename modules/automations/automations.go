// Package automations runs rules that people make in a form: when something
// happens, if conditions match, after a while, do things (ADR-0025). Kits
// register what can happen and what can be done; the module checks rules,
// runs them from the durable jobs queue and logs every run.
package automations

import (
	"context"
	"crypto/rand"
	"database/sql"
	"embed"
	"errors"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/jobs"
	"github.com/iszla/tegel/modules/tenant"
)

// Config is the "automations" section.
type Config struct {
	// MaxPerHour is how often one rule may run; one that wants to run more
	// is paused.
	MaxPerHour int `config:"max_per_hour"`
	// Retention is how long finished runs are kept.
	Retention time.Duration `config:"retention"`
	// Concurrency is how many runs work at once on each instance.
	Concurrency int `config:"concurrency"`
}

// Validate checks the configuration.
func (c Config) Validate() error {
	if c.MaxPerHour < 1 || c.Retention <= 0 || c.Concurrency < 1 {
		return errors.New("automations: max_per_hour, retention and concurrency must be positive")
	}
	return nil
}

// Limits of a rule.
const (
	MaxRules      = 100 // per tenant
	MaxConditions = 20
	MaxActions    = 10
	MaxWait       = 366 * 24 * time.Hour
	// maxChain is how many rules may set each other off in a row.
	maxChain = 5
	// maxAttempts is how often an action is tried.
	maxAttempts = 8
)

// Migrations are the module's SQL. The service applies them through its
// migrations/ folder; see modules/migrate.
//
//go:embed migrations/*.sql
var Migrations embed.FS

// QueueName is the jobs queue runs work on.
const QueueName = "automations.run"

// Option configures New.
type Option func(*Automations)

// WithQueueOptions adds options to the queue, after the module's own.
func WithQueueOptions(opts ...jobs.QueueOption) Option {
	return func(a *Automations) { a.queueOpts = append(a.queueOpts, opts...) }
}

// Automations stores rules and runs them.
type Automations struct {
	app       *core.App
	db        *db.DB
	az        *authz.Authz
	queue     *jobs.Queue[runArgs]
	queueOpts []jobs.QueueOption
	cfg       Config
	log       *slog.Logger
	now       func() time.Time
	catalog   Kit

	mu        sync.RWMutex
	onProblem []func(context.Context, *sql.Tx, Problem) error
}

type runArgs struct {
	Tenant string `json:"tenant"`
	ID     string `json:"id"`
}

// New sets up automations. Construct it after database, j and az, and
// before the kits that register with it.
func New(app *core.App, database *db.DB, j *jobs.Jobs, az *authz.Authz, opts ...Option) *Automations {
	a := &Automations{
		app: app, db: database, az: az, log: app.Logger("automations"), now: time.Now,
		cfg: Config{MaxPerHour: 500, Retention: 90 * 24 * time.Hour, Concurrency: 2},
	}
	for _, o := range opts {
		o(a)
	}
	if app.Bind("automations", &a.cfg) != nil {
		return a // app.Run reports it
	}
	app.Hook(core.Hook{Name: "automations", Start: func(ctx context.Context) error {
		return a.db.CheckTables(ctx, "automations", map[string][]string{
			"tegel_automation_rules": {"tenant_id", "id", "name", "event", "conditions", "wait_ms", "actions", "owner_id", "enabled", "paused", "version", "created_ms", "updated_ms"},
			"tegel_automation_runs":  {"tenant_id", "id", "rule_id", "rule_name", "event", "record_id", "scope", "chain", "status", "reason", "message", "step", "did", "action", "created_ms", "run_at_ms", "started_ms", "finished_ms"},
		})
	}})
	a.queue = jobs.NewQueue(j, database, QueueName, a.work, append([]jobs.QueueOption{
		// work gives up itself, so the run log says so. The queue must allow
		// the attempts on which the database can't record that.
		jobs.Concurrency(a.cfg.Concurrency), jobs.MaxAttempts(maxAttempts + 50), jobs.Backoff(30*time.Second, time.Hour),
	}, a.queueOpts...)...)
	j.Every("automations.prune", time.Hour, func(ctx context.Context) error {
		_, err := a.Prune(ctx)
		return err
	})
	return a
}

// Problem is something a rule's owner should know.
type Problem struct {
	Rule Rule
	// Run is the one that went wrong.
	Run Run
}

// OnProblem registers fn to be told when a run has failed for good, or when
// a rule was paused because it ran too often. It runs in the transaction
// that records it, with the tenant in ctx.
func (a *Automations) OnProblem(fn func(ctx context.Context, tx *sql.Tx, p Problem) error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.onProblem = append(a.onProblem, fn)
}

func (a *Automations) problem(ctx context.Context, tx *sql.Tx, p Problem) error {
	a.mu.RLock()
	fns := a.onProblem
	a.mu.RUnlock()
	for _, fn := range fns {
		if err := fn(ctx, tx, p); err != nil {
			return err
		}
	}
	return nil
}

var numbered = regexp.MustCompile(`\$(\d+)`)

// q adapts $n placeholders: SQLite takes ?n, which keeps the numbering.
func (a *Automations) q(query string) string {
	if a.db.Dialect() == db.Postgres {
		return query
	}
	return numbered.ReplaceAllString(query, "?$1")
}

func newID(prefix string) string { return prefix + strings.ToLower(rand.Text()) }

func tenantOf(ctx context.Context) string { return tenant.From(ctx) }

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}
