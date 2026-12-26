package sse_test

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/iszla/tegel/modules/sse"
)

const soon = 5 * time.Second

// serve runs handle on a stream opened with o, and returns the server.
func serve(t *testing.T, o sse.Options, handle func(*sse.Stream)) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler(t, o, handle))
	t.Cleanup(srv.Close)
	return srv
}

func handler(t *testing.T, o sse.Options, handle func(*sse.Stream)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, err := sse.Open(w, r, o)
		if err != nil {
			t.Errorf("Open: %v", err)
			return
		}
		defer s.Close()
		handle(s)
	}
}

// reply is a response that the test closes at its end.
type reply struct {
	status int
	header http.Header
	body   io.ReadCloser
}

func get(t *testing.T, c *http.Client, url string) reply {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*soon)
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return reply{resp.StatusCode, resp.Header, resp.Body}
}

func body(t *testing.T, resp reply) string {
	t.Helper()
	b, err := io.ReadAll(resp.body)
	if err != nil {
		t.Fatalf("the stream broke: %v (after %q)", err, b)
	}
	return string(b)
}

func untilDone(s *sse.Stream) { <-s.Done() }

func TestSend(t *testing.T) {
	srv := serve(t, sse.Options{Retry: 3 * time.Second}, func(s *sse.Stream) {
		if err := s.Send("usage", map[string]int{"cpu": 12}); err != nil {
			t.Error(err)
		}
		if err := s.Send("", "two\nlines"); err != nil {
			t.Error(err)
		}
		if err := s.SendMessage(sse.Message{ID: "7", Event: "log", Data: "x"}); err != nil {
			t.Error(err)
		}
	})
	resp := get(t, srv.Client(), srv.URL)
	for k, want := range map[string]string{
		"Content-Type": "text/event-stream", "Cache-Control": "no-cache", "X-Accel-Buffering": "no", sse.HeartbeatHeader: "25000",
	} {
		if got := resp.header.Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	want := "retry: 3000\n\n" +
		"event: usage\ndata: {\"cpu\":12}\n\n" +
		"data: \"two\\nlines\"\n\n" +
		"id: 7\nevent: log\ndata: \"x\"\n\n"
	if got := body(t, resp); got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

func TestOpenReachesTheReaderBeforeAnythingIsSent(t *testing.T) {
	srv := serve(t, sse.Options{}, untilDone)
	resp := get(t, srv.Client(), srv.URL) // returns once the headers are here
	line, err := bufio.NewReader(resp.body).ReadString('\n')
	if err != nil || line != "retry: 2000\n" {
		t.Errorf("first line %q, %v", line, err)
	}
}

func TestSendRefusesWhatWouldBreakTheFormat(t *testing.T) {
	srv := serve(t, sse.Options{}, func(s *sse.Stream) {
		for name, m := range map[string]sse.Message{
			"newline in event":  {Event: "a\ndata: x"},
			"return in event":   {Event: "a\rb"},
			"newline in id":     {ID: "1\n2"},
			"null in id":        {ID: "1\x002"},
			"reserved for End":  {Event: "end"},
			"data without JSON": {Data: func() {}},
		} {
			if err := s.SendMessage(m); err == nil {
				t.Errorf("%s: sent", name)
			}
		}
		if err := s.Send("ok", 1); err != nil {
			t.Errorf("the stream should go on: %v", err)
		}
	})
	if got := body(t, get(t, srv.Client(), srv.URL)); got != "retry: 2000\n\nevent: ok\ndata: 1\n\n" {
		t.Errorf("got %q", got)
	}
}

func TestLastEventID(t *testing.T) {
	got := make(chan string, 1)
	srv := serve(t, sse.Options{}, func(s *sse.Stream) { got <- s.LastEventID() })
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL, nil)
	req.Header.Set("Last-Event-ID", "41")
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if id := <-got; id != "41" {
		t.Errorf("LastEventID = %q", id)
	}
}

func TestEnd(t *testing.T) {
	srv := serve(t, sse.Options{}, func(s *sse.Stream) {
		if err := s.End(); err != nil {
			t.Error(err)
		}
		select {
		case <-s.Done():
		default:
			t.Error("not done after End")
		}
		if err := s.Send("late", 1); !errors.Is(err, sse.ErrClosed) {
			t.Errorf("Send after End: %v", err)
		}
		if err := s.End(); !errors.Is(err, sse.ErrClosed) {
			t.Errorf("End after End: %v", err)
		}
	})
	if got := body(t, get(t, srv.Client(), srv.URL)); got != "retry: 2000\n\nevent: end\ndata: {}\n\n" {
		t.Errorf("got %q", got)
	}
}

func TestCloseTellsNothing(t *testing.T) {
	srv := serve(t, sse.Options{}, func(s *sse.Stream) {
		s.Close()
		s.Close()
		if err := s.Send("late", 1); !errors.Is(err, sse.ErrClosed) {
			t.Errorf("Send after Close: %v", err)
		}
	})
	if got := body(t, get(t, srv.Client(), srv.URL)); got != "retry: 2000\n\n" {
		t.Errorf("got %q", got)
	}
}

// Run with -race: writes, heartbeats and the close come from different
// goroutines, and some of them after the handler has returned.
func TestSendFromSeveralGoroutines(t *testing.T) {
	var wg sync.WaitGroup
	srv := serve(t, sse.Options{Heartbeat: time.Millisecond}, func(s *sse.Stream) {
		for range 8 {
			wg.Go(func() {
				for {
					if err := s.Send("n", "abc"); err != nil {
						return
					}
				}
			})
		}
		time.Sleep(50 * time.Millisecond)
	})
	got := body(t, get(t, srv.Client(), srv.URL))
	wg.Wait()
	for m := range strings.SplitSeq(strings.TrimSuffix(got, "\n\n"), "\n\n") {
		if m != "retry: 2000" && m != "event: n\ndata: \"abc\"" && m != ":" {
			t.Fatalf("mixed up message %q", m)
		}
	}
}

func TestHeartbeat(t *testing.T) {
	srv := serve(t, sse.Options{Heartbeat: 20 * time.Millisecond}, untilDone)
	resp := get(t, srv.Client(), srv.URL)
	if got := resp.header.Get(sse.HeartbeatHeader); got != "20" {
		t.Errorf("header %q", got)
	}
	r := bufio.NewReader(resp.body)
	for beats := 0; beats < 3; {
		line, err := r.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		if line == ":\n" {
			beats++
		}
	}
}

func TestEndsByItself(t *testing.T) {
	stopping := make(chan struct{})
	close(stopping)
	for name, o := range map[string]sse.Options{
		"lifetime": {Lifetime: 30 * time.Millisecond},
		"stopping": {Stopping: stopping},
		"recheck": {RecheckEvery: 10 * time.Millisecond, Recheck: func(context.Context) (bool, error) {
			return false, nil
		}},
	} {
		t.Run(name, func(t *testing.T) {
			srv := serve(t, o, untilDone)
			// Closed, not ended: the browser should connect again.
			if got := body(t, get(t, srv.Client(), srv.URL)); got != "retry: 2000\n\n" {
				t.Errorf("got %q", got)
			}
		})
	}
}

func TestRecheckThatFailsKeepsTheStream(t *testing.T) {
	var mu sync.Mutex
	var checks int
	var reported []error
	broken := errors.New("database is down")
	srv := serve(t, sse.Options{
		RecheckEvery: 10 * time.Millisecond,
		Recheck: func(context.Context) (bool, error) {
			mu.Lock()
			defer mu.Unlock()
			checks++
			if checks < 3 {
				return false, broken
			}
			return false, nil
		},
		RecheckFailed: func(err error) {
			mu.Lock()
			defer mu.Unlock()
			reported = append(reported, err)
		},
	}, untilDone)
	body(t, get(t, srv.Client(), srv.URL))
	mu.Lock()
	defer mu.Unlock()
	if checks != 3 || len(reported) != 2 || !errors.Is(reported[0], broken) {
		t.Errorf("%d checks, reported %v", checks, reported)
	}
}

func TestSlowRecheckDoesNotHoldHeartbeats(t *testing.T) {
	srv := serve(t, sse.Options{
		Heartbeat: 10 * time.Millisecond, RecheckEvery: 10 * time.Millisecond, Lifetime: 200 * time.Millisecond,
		Recheck: func(ctx context.Context) (bool, error) {
			time.Sleep(150 * time.Millisecond)
			return true, ctx.Err()
		},
	}, untilDone)
	if got := strings.Count(body(t, get(t, srv.Client(), srv.URL)), ":\n"); got < 5 {
		t.Errorf("%d heartbeats", got)
	}
}

func TestReaderThatLeaves(t *testing.T) {
	done := make(chan struct{})
	srv := serve(t, sse.Options{}, func(s *sse.Stream) { untilDone(s); close(done) })
	_ = get(t, srv.Client(), srv.URL).body.Close()
	select {
	case <-done:
	case <-time.After(soon):
		t.Fatal("the stream goes on without a reader")
	}
}

func TestReaderThatStalls(t *testing.T) {
	for _, h2 := range []bool{false, true} {
		t.Run(proto(h2), func(t *testing.T) {
			failed := make(chan error, 1)
			srv := protoServer(t, h2, handler(t, sse.Options{WriteTimeout: 100 * time.Millisecond}, func(s *sse.Stream) {
				big := strings.Repeat("x", 1<<20)
				for {
					if err := s.Send("big", big); err != nil {
						failed <- err
						<-s.Done()
						return
					}
				}
			}))
			get(t, srv.Client(), srv.URL) // never reads the body
			select {
			case err := <-failed:
				t.Log(err)
			case <-time.After(soon):
				t.Fatal("still writing to a reader that stalled")
			}
		})
	}
}

// On HTTP/2 a deadline that passes resets the stream, also when nothing is
// being written.
func TestQuietStreamOutlivesTheDeadlines(t *testing.T) {
	for _, h2 := range []bool{false, true} {
		t.Run(proto(h2), func(t *testing.T) {
			srv := protoServer(t, h2, handler(t, sse.Options{WriteTimeout: 50 * time.Millisecond}, func(s *sse.Stream) {
				time.Sleep(300 * time.Millisecond)
				if err := s.Send("late", 1); err != nil {
					t.Error(err)
				}
			}))
			if got := body(t, get(t, srv.Client(), srv.URL)); !strings.Contains(got, "event: late") {
				t.Errorf("got %q", got)
			}
		})
	}
}

func proto(h2 bool) string {
	if h2 {
		return "HTTP2"
	}
	return "HTTP1"
}

func protoServer(t *testing.T, h2 bool, h http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewUnstartedServer(h)
	srv.EnableHTTP2 = h2
	srv.Config.WriteTimeout = 150 * time.Millisecond // the service's own, which Open replaces
	if h2 {
		srv.StartTLS()
	} else {
		// Without TLS, as behind a proxy: with it, Go tries for five more
		// seconds to say goodbye to a reader that stalled.
		srv.Start()
	}
	t.Cleanup(srv.Close)
	return srv
}

// noDeadline is a middleware's wrapper that forgot Unwrap.
type noDeadline struct{ http.ResponseWriter }

func TestResponseThatCannotStream(t *testing.T) {
	rec := httptest.NewRecorder()
	s, err := sse.Open(noDeadline{rec}, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil), sse.Options{})
	if s != nil || !errors.Is(err, sse.ErrUnsupported) {
		t.Fatalf("Open = %v, %v", s, err)
	}
	if len(rec.Header()) != 0 || rec.Body.Len() != 0 {
		t.Error("the handler can't answer anymore: something was written")
	}
}

func TestBrowserFiles(t *testing.T) {
	srv := httptest.NewServer(http.FileServerFS(sse.Browser))
	defer srv.Close()
	resp := get(t, srv.Client(), srv.URL+"/browser/sse.js")
	if ct := resp.header.Get("Content-Type"); resp.status != http.StatusOK || !strings.HasPrefix(ct, "text/javascript") {
		t.Errorf("%d %s", resp.status, ct)
	}
	if resp := get(t, srv.Client(), srv.URL+"/browser/sse.d.ts"); resp.status != http.StatusOK {
		t.Errorf("types: %d", resp.status)
	}
}
