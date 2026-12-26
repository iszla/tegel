package main

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestLogKeepsTheLatestLines(t *testing.T) {
	l := newLog(3)
	for i := range 5 {
		l.add("line " + strconv.Itoa(i+1))
	}
	lines, _, over := l.after(0)
	if over || len(lines) != 3 || lines[0] != (line{3, "line 3"}) || lines[2] != (line{5, "line 5"}) {
		t.Errorf("after 0: %v, over %v", lines, over)
	}
	if lines, _, _ := l.after(4); len(lines) != 1 || lines[0].N != 5 {
		t.Errorf("after 4: %v", lines)
	}
	if lines, _, _ := l.after(99); len(lines) != 3 {
		t.Errorf("a number from before a restart gives everything, not %v", lines)
	}
	_, more, _ := l.after(5)
	select {
	case <-more:
		t.Fatal("nothing has happened")
	default:
	}
	l.end()
	<-more
	if _, _, over := l.after(5); !over {
		t.Error("not over")
	}
}

type client struct {
	t *testing.T
	*http.Client
	url string
}

// start serves the page for a shell script. Without a password, the client
// isn't signed in.
func start(t *testing.T, script, password string, o options) client {
	t.Helper()
	p, err := watch(exec.CommandContext(t.Context(), "sh", "-c", script), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	o.Password = "secret"
	srv := httptest.NewServer(newServer(p, o))
	t.Cleanup(srv.Close)
	c := client{t, srv.Client(), srv.URL}
	jar := &cookies{}
	c.Jar = jar
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if password != "" {
		if status := c.post("/login", url.Values{"password": {password}}); status != http.StatusSeeOther {
			t.Fatalf("login: %d", status)
		}
	}
	return c
}

// cookies sends back what it got, also to a test server without TLS.
type cookies struct{ c []*http.Cookie }

func (j *cookies) SetCookies(_ *url.URL, c []*http.Cookie) { j.c = c }
func (j *cookies) Cookies(*url.URL) []*http.Cookie         { return j.c }

func (c client) post(path string, form url.Values) int {
	c.t.Helper()
	req, _ := http.NewRequestWithContext(c.t.Context(), http.MethodPost, c.url+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

func (c client) get(path, lastID string) (int, io.Reader) {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(c.t.Context(), 10*time.Second)
	c.t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, c.url+path, nil)
	if lastID != "" {
		req.Header.Set("Last-Event-ID", lastID)
	}
	resp, err := c.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	c.t.Cleanup(func() { _ = resp.Body.Close() })
	return resp.StatusCode, resp.Body
}

// all reads the stream to its end.
func (c client) all(lastID string) string {
	c.t.Helper()
	status, body := c.get("/stream", lastID)
	b, err := io.ReadAll(body)
	if status != http.StatusOK || err != nil {
		c.t.Fatalf("stream: %d %v", status, err)
	}
	return string(b)
}

func TestStreamOfAProcessThatEnds(t *testing.T) {
	c := start(t, "echo one; echo two >&2; exit 3", "secret", options{})
	got := c.all("")
	for _, want := range []string{`"text":"one"`, `"text":"two"`, "event: usage\n", "event: exit\ndata: \"exit status 3\"\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	if !strings.HasSuffix(got, "event: end\ndata: {}\n\n") {
		t.Errorf("the browser isn't told that it is over:\n%s", got)
	}
}

func TestGoesOnAfterTheLastLine(t *testing.T) {
	c := start(t, "echo one; echo two; echo three", "secret", options{})
	c.all("") // until all three are there: a number the log hasn't reached starts it over
	got := c.all("2")
	if strings.Contains(got, `"one"`) || strings.Contains(got, `"two"`) || !strings.Contains(got, "id: 3\nevent: log\n") {
		t.Errorf("got\n%s", got)
	}
}

func TestUsageComesAtAnInterval(t *testing.T) {
	c := start(t, "sleep 30", "secret", options{Every: 10 * time.Millisecond})
	_, body := c.get("/stream", "")
	r := bufio.NewReader(body)
	for n := 0; n < 3; {
		l, err := r.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		if l == "event: usage\n" {
			n++
		}
	}
}

func TestOnlyForThoseSignedIn(t *testing.T) {
	c := start(t, "sleep 30", "", options{})
	if status, _ := c.get("/stream", ""); status != http.StatusUnauthorized {
		t.Errorf("stream: %d", status)
	}
	if status := c.post("/login", url.Values{"password": {"wrong"}}); status != http.StatusUnauthorized {
		t.Errorf("wrong password: %d", status)
	}
	if status, body := c.get("/", ""); status != http.StatusOK || !contains(body, "password") {
		t.Errorf("no sign-in form: %d", status)
	}
}

func TestSignOutEndsTheStream(t *testing.T) {
	c := start(t, "sleep 30", "secret", options{RecheckEvery: 10 * time.Millisecond})
	_, body := c.get("/stream", "")
	if status := c.post("/logout", nil); status != http.StatusSeeOther {
		t.Fatalf("logout: %d", status)
	}
	b, err := io.ReadAll(body)
	if err != nil || strings.Contains(string(b), "event: end") {
		t.Errorf("should close without an end: %v\n%s", err, b)
	}
}

func TestShutdownEndsTheStream(t *testing.T) {
	stopping := make(chan struct{})
	c := start(t, "sleep 30", "secret", options{Stopping: stopping})
	_, body := c.get("/stream", "")
	close(stopping)
	if _, err := io.ReadAll(body); err != nil {
		t.Error(err)
	}
}

func TestPages(t *testing.T) {
	c := start(t, "true", "secret", options{})
	for path, want := range map[string]string{"/": "/browser/sse.js", "/browser/sse.js": "export function open"} {
		if status, body := c.get(path, ""); status != http.StatusOK || !contains(body, want) {
			t.Errorf("%s: %d", path, status)
		}
	}
}

func contains(r io.Reader, text string) bool {
	b, _ := io.ReadAll(r)
	return slices.ContainsFunc(strings.Split(string(b), "\n"), func(l string) bool { return strings.Contains(l, text) })
}
