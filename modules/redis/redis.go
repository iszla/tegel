// Package redis provides the app's shared Redis (or Valkey, Dragonfly…)
// client, used by the Redis backends of cache, ratelimit and session.
package redis

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/core/health"
)

// Config is the redis config section.
type Config struct {
	// URL is redis://[user:pass@]host:port/db or rediss:// for TLS.
	URL string `config:"url"`
	// Prefix is put in front of every key tegel modules write, so several
	// apps can share one server.
	Prefix       string        `config:"prefix"`
	DialTimeout  time.Duration `config:"dial_timeout"`
	ReadTimeout  time.Duration `config:"read_timeout"`
	WriteTimeout time.Duration `config:"write_timeout"`
	PoolSize     int           `config:"pool_size"`
}

// Validate checks the config.
func (c Config) Validate() error {
	if c.URL == "" {
		return errors.New("url is required (e.g. TEGEL_REDIS_URL=redis://localhost:6379/0)")
	}
	if _, err := goredis.ParseURL(c.URL); err != nil {
		if _, ok := errors.AsType[*url.Error](err); ok {
			// url.Parse quotes the whole URL, password included.
			return fmt.Errorf("url %s doesn't parse (percent-encode special characters in the user and password)", redactUserinfo(c.URL))
		}
		return fmt.Errorf("url: %w", err)
	}
	return nil
}

// redactUserinfo hides user and password in a URL that may not parse.
func redactUserinfo(raw string) string {
	scheme, rest, ok := strings.Cut(raw, "://")
	if !ok {
		return "(not shown)"
	}
	if i := strings.LastIndex(rest, "@"); i >= 0 {
		rest = "xxxxx" + rest[i:]
	}
	return scheme + "://" + rest
}

// Redis owns the client.
type Redis struct {
	cfg    Config
	client *goredis.Client
}

// New configures the client from the redis section. The connection is
// checked at start; the client reconnects on its own afterwards.
func New(app *core.App) *Redis {
	r := &Redis{cfg: Config{DialTimeout: 5 * time.Second, ReadTimeout: 3 * time.Second, WriteTimeout: 3 * time.Second}}
	if err := app.Bind("redis", &r.cfg); err != nil {
		return r
	}
	if r.cfg.Prefix == "" {
		r.cfg.Prefix = app.Name() + ":"
	}
	opts, _ := goredis.ParseURL(r.cfg.URL) // validated by Bind
	opts.DialTimeout, opts.ReadTimeout, opts.WriteTimeout = r.cfg.DialTimeout, r.cfg.ReadTimeout, r.cfg.WriteTimeout
	if r.cfg.PoolSize > 0 {
		opts.PoolSize = r.cfg.PoolSize
	}
	r.client = goredis.NewClient(opts)
	app.Hook(core.Hook{
		Name: "redis",
		Start: func(ctx context.Context) error {
			if err := r.client.Ping(ctx).Err(); err != nil {
				return fmt.Errorf("redis: %w", err)
			}
			return nil
		},
		Stop: func(context.Context) error { return r.client.Close() },
	})
	app.Health().Add(health.Check{Name: "redis", Func: func(ctx context.Context) error { return r.client.Ping(ctx).Err() }})
	return r
}

// Client returns the go-redis client, nil if the config was invalid.
func (r *Redis) Client() *goredis.Client { return r.client }

// Key prefixes parts with the configured prefix ("app:" by default).
func (r *Redis) Key(parts ...string) string {
	return r.cfg.Prefix + strings.Join(parts, ":")
}
