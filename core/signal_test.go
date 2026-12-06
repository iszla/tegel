//go:build unix

package core_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/core"
)

// helperEnv makes TestHelperStuckService run a service instead of
// skipping. Not TEGEL_-prefixed: the service would reject it as unknown.
const helperEnv = "CORE_TEST_STUCK_SERVICE"

// stuckService runs a service whose /stuck handler ignores Stopping, so a
// graceful shutdown waits the whole shutdown_timeout.
func stuckService() {
	app := core.New(core.WithArgs(nil), core.WithEnviron(append(slices.Clone(testEnv),
		"TEGEL_LOG_FORMAT=json", "TEGEL_SERVER_SHUTDOWN_TIMEOUT=60s")))
	app.Routes(func(r chi.Router) {
		r.Get("/stuck", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_ = http.NewResponseController(w).Flush()
			<-r.Context().Done()
		})
	})
	app.Run()
}

func TestHelperStuckService(t *testing.T) {
	if os.Getenv(helperEnv) == "" {
		t.Skip("helper process for TestSecondSignalStopsWaitingForShutdown")
	}
	stuckService()
}

// The first SIGINT starts a graceful shutdown; a second one must end the
// process instead of waiting out shutdown_timeout.
func TestSecondSignalStopsWaitingForShutdown(t *testing.T) {
	cmd := exec.CommandContext(context.Background(), os.Args[0], "-test.run=^TestHelperStuckService$") //nolint:gosec // the test binary itself
	cmd.Env = append(os.Environ(), helperEnv+"=1")
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	logs := make(chan map[string]any, 100)
	go func() {
		sc := bufio.NewScanner(stderr)
		for sc.Scan() {
			var rec map[string]any
			if json.Unmarshal(sc.Bytes(), &rec) == nil {
				logs <- rec
			}
		}
		close(logs)
	}()
	waitFor := func(msg string) map[string]any {
		t.Helper()
		timeout := time.After(10 * time.Second)
		for {
			select {
			case rec, ok := <-logs:
				if !ok {
					t.Fatalf("service exited before logging %q", msg)
				}
				if rec["msg"] == msg {
					return rec
				}
			case <-timeout:
				t.Fatalf("no %q log", msg)
			}
		}
	}
	addr := fmt.Sprint(waitFor("started")["addr"])
	res, err := http.Get("http://" + addr + "/stuck") //nolint:noctx // test
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()

	if err := cmd.Process.Signal(syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	waitFor("shutting down")
	if err := cmd.Process.Signal(syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()
	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Fatal("second SIGINT did not end the process")
	}
}
