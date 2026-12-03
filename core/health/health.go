// Package health runs liveness and readiness checks registered by modules.
package health

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

// Kind decides which probe a check belongs to.
type Kind int

const (
	// Readiness checks decide whether the app should receive traffic
	// (database reachable, broker connected).
	Readiness Kind = iota
	// Liveness checks decide whether the process must be restarted.
	// They are also part of readiness. Keep them cheap and local.
	Liveness
)

// Status values.
const (
	Up   = "up"
	Down = "down"
)

// DefaultTimeout applies to checks without a Timeout.
const DefaultTimeout = 2 * time.Second

// Check is one health check.
type Check struct {
	Name    string
	Kind    Kind
	Timeout time.Duration
	Func    func(ctx context.Context) error
}

// Result is the outcome of one check.
type Result struct {
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

// Report is the outcome of a probe.
type Report struct {
	Status string            `json:"status"`
	Checks map[string]Result `json:"checks,omitempty"`
}

// Registry holds the checks and the app-level readiness gate.
type Registry struct {
	mu     sync.RWMutex
	checks []Check
	ready  atomic.Bool
}

// NewRegistry returns a registry that is not ready.
func NewRegistry() *Registry { return &Registry{} }

// Add registers a check.
func (r *Registry) Add(c Check) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.checks = append(r.checks, c)
}

// SetReady opens or closes the readiness gate. The app opens it once every
// module has started and closes it when shutdown begins.
func (r *Registry) SetReady(ready bool) { r.ready.Store(ready) }

// Live runs the liveness checks.
func (r *Registry) Live(ctx context.Context) Report {
	return r.run(ctx, func(c Check) bool { return c.Kind == Liveness }, nil)
}

// Ready runs all checks behind the readiness gate.
func (r *Registry) Ready(ctx context.Context) Report {
	var gate *Result
	if !r.ready.Load() {
		gate = &Result{Status: Down, Error: "not ready: starting or shutting down"}
	}
	return r.run(ctx, func(Check) bool { return true }, gate)
}

func (r *Registry) run(ctx context.Context, include func(Check) bool, gate *Result) Report {
	r.mu.RLock()
	var checks []Check
	for _, c := range r.checks {
		if include(c) {
			checks = append(checks, c)
		}
	}
	r.mu.RUnlock()

	rep := Report{Status: Up, Checks: map[string]Result{}}
	if gate != nil {
		rep.Status = Down
		rep.Checks["app"] = *gate
	}

	results := make([]Result, len(checks))
	var wg sync.WaitGroup
	for i, c := range checks {
		wg.Go(func() { results[i] = runOne(ctx, c) })
	}
	wg.Wait()
	for i, c := range checks {
		rep.Checks[c.Name] = results[i]
		if results[i].Status == Down {
			rep.Status = Down
		}
	}
	return rep
}

func runOne(ctx context.Context, c Check) Result {
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	done := make(chan error, 1)
	go func() { done <- c.Func(ctx) }()
	select {
	case err := <-done:
		if err != nil {
			return Result{Status: Down, Error: err.Error()}
		}
		return Result{Status: Up}
	case <-ctx.Done():
		return Result{Status: Down, Error: "timed out after " + timeout.String()}
	}
}

// LiveHandler serves the liveness report: 200 when up, 503 when down.
func (r *Registry) LiveHandler() http.Handler { return reportHandler(r.Live) }

// ReadyHandler serves the readiness report: 200 when up, 503 when down.
func (r *Registry) ReadyHandler() http.Handler { return reportHandler(r.Ready) }

func reportHandler(probe func(context.Context) Report) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		rep := probe(req.Context())
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if rep.Status != Up {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		_ = json.NewEncoder(w).Encode(rep)
	})
}
