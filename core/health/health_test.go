package health_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/iszla/tegel/core/health"
)

func ok(context.Context) error { return nil }

func TestReadyIsDownUntilMarkedReady(t *testing.T) {
	r := health.NewRegistry()
	rep := r.Ready(context.Background())
	if rep.Status != health.Down || rep.Checks["app"].Error == "" {
		t.Fatalf("got %+v", rep)
	}
	r.SetReady(true)
	if rep := r.Ready(context.Background()); rep.Status != health.Up {
		t.Fatalf("got %+v", rep)
	}
}

func TestLiveIgnoresReadinessGateAndReadinessChecks(t *testing.T) {
	r := health.NewRegistry()
	r.Add(health.Check{Name: "db", Kind: health.Readiness, Func: func(context.Context) error { return errors.New("down") }})
	r.Add(health.Check{Name: "deadlock", Kind: health.Liveness, Func: ok})
	rep := r.Live(context.Background())
	if rep.Status != health.Up || len(rep.Checks) != 1 || rep.Checks["deadlock"].Status != health.Up {
		t.Fatalf("got %+v", rep)
	}
}

func TestReadyRunsReadinessAndLivenessChecks(t *testing.T) {
	r := health.NewRegistry()
	r.SetReady(true)
	r.Add(health.Check{Name: "db", Kind: health.Readiness, Func: func(context.Context) error { return errors.New("connection refused") }})
	r.Add(health.Check{Name: "loop", Kind: health.Liveness, Func: ok})
	rep := r.Ready(context.Background())
	if rep.Status != health.Down || rep.Checks["db"].Error != "connection refused" || rep.Checks["loop"].Status != health.Up {
		t.Fatalf("got %+v", rep)
	}
}

func TestCheckTimeout(t *testing.T) {
	r := health.NewRegistry()
	r.SetReady(true)
	r.Add(health.Check{Name: "slow", Kind: health.Readiness, Timeout: 20 * time.Millisecond, Func: func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}})
	start := time.Now()
	rep := r.Ready(context.Background())
	if rep.Status != health.Down || time.Since(start) > time.Second {
		t.Fatalf("got %+v after %v", rep, time.Since(start))
	}
}

func TestChecksRunConcurrently(t *testing.T) {
	r := health.NewRegistry()
	r.SetReady(true)
	for _, n := range []string{"a", "b", "c"} {
		r.Add(health.Check{Name: n, Kind: health.Readiness, Func: func(context.Context) error {
			time.Sleep(100 * time.Millisecond)
			return nil
		}})
	}
	start := time.Now()
	r.Ready(context.Background())
	if d := time.Since(start); d > 250*time.Millisecond {
		t.Fatalf("took %v", d)
	}
}

func TestHandlersReturnJSONWithStatusCodes(t *testing.T) {
	r := health.NewRegistry()
	for _, tc := range []struct {
		h    http.Handler
		code int
	}{{r.ReadyHandler(), 503}, {r.LiveHandler(), 200}} {
		w := httptest.NewRecorder()
		tc.h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
		if w.Code != tc.code || w.Header().Get("Content-Type") != "application/json" {
			t.Fatalf("code = %d, ct = %q", w.Code, w.Header().Get("Content-Type"))
		}
		var rep health.Report
		if err := json.Unmarshal(w.Body.Bytes(), &rep); err != nil {
			t.Fatal(err)
		}
	}
}
