// Package logging is tegel's central slog setup: one place for output,
// format and levels, with per-logger levels resolved hierarchically by name
// ("messaging" covers "messaging.nats") and changeable at runtime.
package logging

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/lmittmann/tint"

	"github.com/iszla/tegel/core/requestid"
)

// Config is the "log" config section.
type Config struct {
	// Level is the root level: debug, info, warn or error.
	Level string `config:"level"`
	// Format is json, text or pretty (colored, for development).
	Format string `config:"format"`
	// Output is stdout, stderr or a file path (appended to).
	Output string `config:"output"`
	// AddSource adds the source file and line to every record.
	AddSource bool `config:"add_source"`
	// Levels overrides the level per logger name, e.g. {"db": "debug"}.
	Levels map[string]string `config:"levels"`
}

// DefaultConfig is JSON at info level on stdout.
func DefaultConfig() Config {
	return Config{Level: "info", Format: "json", Output: "stdout", Levels: map[string]string{}}
}

// Validate checks levels and format.
func (c Config) Validate() error {
	var errs []error
	if _, err := ParseLevel(c.Level); err != nil {
		errs = append(errs, fmt.Errorf("level: %w", err))
	}
	switch c.Format {
	case "json", "text", "pretty":
	default:
		errs = append(errs, fmt.Errorf("format: %q is not json, text or pretty", c.Format))
	}
	for name, lvl := range c.Levels {
		if _, err := ParseLevel(lvl); err != nil {
			errs = append(errs, fmt.Errorf("levels.%s: %w", name, err))
		}
	}
	return errors.Join(errs...)
}

// ParseLevel parses debug, info, warn/warning or error, case-insensitively.
func ParseLevel(s string) (slog.Level, error) {
	switch strings.ToLower(s) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("unknown log level %q", s)
	}
}

// ContextAttrs extracts attributes to add to every record from its context.
type ContextAttrs func(ctx context.Context) []slog.Attr

// Logging owns the output and level table for all loggers of an app.
type Logging struct {
	base   slog.Handler
	closer io.Closer

	mu     sync.Mutex // serializes writers of levels and extras
	levels atomic.Pointer[map[string]slog.Level]
	extras atomic.Pointer[[]ContextAttrs]
}

// New builds the logging setup. stdout and stderr are used for the
// "stdout" and "stderr" outputs.
func New(cfg Config, stdout, stderr io.Writer) (*Logging, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	l := &Logging{}

	var w io.Writer
	switch cfg.Output {
	case "", "stdout":
		w = stdout
	case "stderr":
		w = stderr
	default:
		f, err := os.OpenFile(cfg.Output, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return nil, fmt.Errorf("log output: %w", err)
		}
		w, l.closer = f, f
	}

	const all = slog.Level(-1 << 10) // filtering happens in Enabled
	switch cfg.Format {
	case "text":
		l.base = slog.NewTextHandler(w, &slog.HandlerOptions{Level: all, AddSource: cfg.AddSource})
	case "pretty":
		l.base = tint.NewTextHandler(w, &tint.Options{Level: all, AddSource: cfg.AddSource})
	default:
		l.base = slog.NewJSONHandler(w, &slog.HandlerOptions{Level: all, AddSource: cfg.AddSource})
	}

	root, _ := ParseLevel(cfg.Level)
	table := map[string]slog.Level{"": root}
	for name, s := range cfg.Levels {
		table[name], _ = ParseLevel(s)
	}
	l.levels.Store(&table)
	l.extras.Store(&[]ContextAttrs{requestIDAttrs})
	return l, nil
}

func requestIDAttrs(ctx context.Context) []slog.Attr {
	if id := requestid.From(ctx); id != "" {
		return []slog.Attr{slog.String("request_id", id)}
	}
	return nil
}

// Close closes the log file, if output is a file.
func (l *Logging) Close() error {
	if l.closer != nil {
		return l.closer.Close()
	}
	return nil
}

// Logger returns the logger for name. The root logger has name "".
func (l *Logging) Logger(name string) *slog.Logger {
	log := slog.New(&handler{l: l, base: l.base, name: name})
	if name != "" {
		log = log.With("logger", name)
	}
	return log
}

// SetLevel sets the level for name and its children; "" is the root.
func (l *Logging) SetLevel(name string, level slog.Level) {
	l.update(func(m map[string]slog.Level) { m[name] = level })
}

// ResetLevel removes the override for name so it inherits again.
// The root level cannot be removed.
func (l *Logging) ResetLevel(name string) {
	if name == "" {
		return
	}
	l.update(func(m map[string]slog.Level) { delete(m, name) })
}

func (l *Logging) update(f func(map[string]slog.Level)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	next := maps.Clone(*l.levels.Load())
	f(next)
	l.levels.Store(&next)
}

// Levels returns the root level ("") and all overrides.
func (l *Logging) Levels() map[string]string {
	out := map[string]string{}
	for name, lvl := range *l.levels.Load() {
		out[name] = lvl.String()
	}
	return out
}

// LevelFor returns the effective level of name.
func (l *Logging) LevelFor(name string) slog.Level {
	table := *l.levels.Load()
	for {
		if lvl, ok := table[name]; ok {
			return lvl
		}
		i := strings.LastIndexByte(name, '.')
		if i < 0 {
			return table[""]
		}
		name = name[:i]
	}
}

// AddContextAttrs registers an extractor run for every record, e.g. to add
// trace IDs. The request ID is always added.
func (l *Logging) AddContextAttrs(f ContextAttrs) {
	l.mu.Lock()
	defer l.mu.Unlock()
	next := append(append([]ContextAttrs{}, *l.extras.Load()...), f)
	l.extras.Store(&next)
}

type handler struct {
	l    *Logging
	base slog.Handler
	name string
}

func (h *handler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= h.l.LevelFor(h.name)
}

func (h *handler) Handle(ctx context.Context, r slog.Record) error {
	if ctx != nil {
		for _, f := range *h.l.extras.Load() {
			if attrs := f(ctx); len(attrs) > 0 {
				r = r.Clone()
				r.AddAttrs(attrs...)
			}
		}
	}
	return h.base.Handle(ctx, r)
}

func (h *handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &handler{l: h.l, base: h.base.WithAttrs(attrs), name: h.name}
}

func (h *handler) WithGroup(name string) slog.Handler {
	return &handler{l: h.l, base: h.base.WithGroup(name), name: h.name}
}
