package sse_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/iszla/tegel/modules/sse"
)

// TestBrowserModule runs browser/*.test.mjs in Node, which has the parts of
// a browser that the module needs, partly against the streams below.
func TestBrowserModule(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("node is needed to test the browser module")
		}
		t.Skip("node is needed to test the browser module")
	}
	mux := http.NewServeMux()
	fast := sse.Options{Retry: 20 * time.Millisecond}
	mux.HandleFunc("GET /finished", handler(t, fast, func(s *sse.Stream) {
		_ = s.Send("usage", map[string]string{"text": "två\nrader"})
		_ = s.End()
	}))
	// Three connections, each going on where the last one stopped.
	mux.HandleFunc("GET /resumes", handler(t, fast, func(s *sse.Stream) {
		last, _ := strconv.Atoi(s.LastEventID())
		if last == 3 {
			_ = s.End()
			return
		}
		_ = s.SendMessage(sse.Message{ID: strconv.Itoa(last + 1), Event: "log", Data: last + 1})
	}))
	mux.HandleFunc("GET /signed-out", func() http.HandlerFunc {
		var visits atomic.Int32
		stream := handler(t, sse.Options{
			Retry: 20 * time.Millisecond, RecheckEvery: 10 * time.Millisecond,
			Recheck: func(context.Context) (bool, error) { return false, nil },
		}, untilDone)
		return func(w http.ResponseWriter, r *http.Request) {
			if visits.Add(1) > 1 {
				http.Error(w, "sign in", http.StatusUnauthorized)
				return
			}
			stream(w, r)
		}
	}())
	srv := httptest.NewServer(mux)
	defer srv.Close()

	cmd := exec.CommandContext(t.Context(), node, "--test", "browser/*.test.mjs")
	cmd.Env = append(os.Environ(), "SSE_TEST_SERVER="+srv.URL)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
