package logging_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iszla/tegel/core/logging"
	"github.com/iszla/tegel/core/requestid"
)

func newLogging(t *testing.T, mutate func(*logging.Config)) (*logging.Logging, *bytes.Buffer) {
	t.Helper()
	cfg := logging.DefaultConfig()
	if mutate != nil {
		mutate(&cfg)
	}
	var out bytes.Buffer
	l, err := logging.New(cfg, &out, &out)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l, &out
}

func lines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for line := range strings.SplitSeq(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("not json: %q", line)
		}
		out = append(out, m)
	}
	return out
}

func TestDefaultIsJSONAtInfoWithLoggerName(t *testing.T) {
	l, buf := newLogging(t, nil)
	log := l.Logger("db")
	log.Debug("hidden")
	log.Info("shown", "k", 1)

	got := lines(t, buf)
	if len(got) != 1 {
		t.Fatalf("got %d lines: %v", len(got), got)
	}
	if got[0]["msg"] != "shown" || got[0]["logger"] != "db" || got[0]["k"] != float64(1) {
		t.Fatalf("got %v", got[0])
	}
}

func TestPerLoggerLevelsAreHierarchical(t *testing.T) {
	l, buf := newLogging(t, func(c *logging.Config) {
		c.Level = "warn"
		c.Levels = map[string]string{"messaging": "debug", "messaging.nats.noisy": "error"}
	})
	l.Logger("messaging.nats").Debug("nats debug")      // inherits messaging=debug
	l.Logger("messaging.nats.noisy").Warn("noisy warn") // error only
	l.Logger("messagingx").Info("other info")           // not a child of messaging: root=warn
	l.Logger("db").Warn("db warn")                      // root=warn

	var msgs []string
	for _, m := range lines(t, buf) {
		msgs = append(msgs, m["msg"].(string))
	}
	if strings.Join(msgs, "|") != "nats debug|db warn" {
		t.Fatalf("msgs = %v", msgs)
	}
}

func TestRuntimeLevelChangeAffectsExistingLoggers(t *testing.T) {
	l, buf := newLogging(t, nil)
	log := l.Logger("http.access")
	log.Debug("before")
	l.SetLevel("http", slog.LevelDebug)
	log.Debug("after")
	l.ResetLevel("http")
	log.Debug("reset")

	got := lines(t, buf)
	if len(got) != 1 || got[0]["msg"] != "after" {
		t.Fatalf("got %v", got)
	}
}

func TestLevelsReportsEffectiveConfiguration(t *testing.T) {
	l, _ := newLogging(t, func(c *logging.Config) { c.Levels = map[string]string{"db": "debug"} })
	l.SetLevel("", slog.LevelWarn)
	got := l.Levels()
	if got[""] != "WARN" || got["db"] != "DEBUG" || len(got) != 2 {
		t.Fatalf("got %v", got)
	}
}

func TestRequestIDAndCustomContextAttrs(t *testing.T) {
	l, buf := newLogging(t, nil)
	l.AddContextAttrs(func(ctx context.Context) []slog.Attr {
		if v, ok := ctx.Value("trace").(string); ok {
			return []slog.Attr{slog.String("trace_id", v)}
		}
		return nil
	})
	ctx := requestid.With(context.Background(), "req-9")
	ctx = context.WithValue(ctx, "trace", "t-1") //nolint:staticcheck // test-only key
	l.Logger("x").With("a", "b").InfoContext(ctx, "hello")

	got := lines(t, buf)[0]
	if got["request_id"] != "req-9" || got["trace_id"] != "t-1" || got["a"] != "b" {
		t.Fatalf("got %v", got)
	}
}

func TestTextAndPrettyFormats(t *testing.T) {
	for _, format := range []string{"text", "pretty"} {
		l, buf := newLogging(t, func(c *logging.Config) { c.Format = format })
		l.Logger("db").Info("hi")
		if !strings.Contains(buf.String(), "hi") || !strings.Contains(buf.String(), "db") {
			t.Errorf("%s output = %q", format, buf.String())
		}
		if json.Valid(bytes.TrimSpace(buf.Bytes())) {
			t.Errorf("%s output is json", format)
		}
	}
}

func TestOutputToFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.log")
	cfg := logging.DefaultConfig()
	cfg.Output = path
	l, err := logging.New(cfg, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	l.Logger("x").Info("to file")
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(b), "to file") {
		t.Fatalf("file = %q, err = %v", b, err)
	}
}

func TestValidate(t *testing.T) {
	bad := []func(*logging.Config){
		func(c *logging.Config) { c.Level = "loud" },
		func(c *logging.Config) { c.Format = "xml" },
		func(c *logging.Config) { c.Levels = map[string]string{"db": "verbose"} },
	}
	for i, m := range bad {
		cfg := logging.DefaultConfig()
		m(&cfg)
		if err := cfg.Validate(); err == nil {
			t.Errorf("case %d: expected error", i)
		}
	}
	if err := logging.DefaultConfig().Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestParseLevel(t *testing.T) {
	for s, want := range map[string]slog.Level{"debug": slog.LevelDebug, "INFO": slog.LevelInfo, "warn": slog.LevelWarn, "warning": slog.LevelWarn, "error": slog.LevelError} {
		got, err := logging.ParseLevel(s)
		if err != nil || got != want {
			t.Errorf("ParseLevel(%q) = %v, %v", s, got, err)
		}
	}
}

func TestGroupsKeepNameAndLevel(t *testing.T) {
	l, buf := newLogging(t, func(c *logging.Config) { c.Levels = map[string]string{"db": "error"} })
	l.Logger("db").WithGroup("pool").Warn("hidden")
	l.Logger("http").WithGroup("req").Info("shown", "id", 1)
	got := lines(t, buf)
	if len(got) != 1 || got[0]["req"].(map[string]any)["id"] != float64(1) {
		t.Fatalf("got %v", got)
	}
}
