package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const secret = "whsec_c2VjcmV0LWtleS1mb3ItdGVzdHM="

// fakeTracker records the API calls the app makes.
type fakeTracker struct {
	*httptest.Server
	mu    sync.Mutex
	calls []string
}

func newFakeTracker(t *testing.T, status int) *fakeTracker {
	f := &fakeTracker{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.calls = append(f.calls, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization")+" "+string(body))
		f.mu.Unlock()
		w.WriteHeader(status)
	}))
	t.Cleanup(f.Close)
	return f
}

func sign(id string, ts time.Time, body []byte) string {
	key, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, "whsec_"))
	mac := hmac.New(sha256.New, key)
	_, _ = fmt.Fprintf(mac, "%s.%d.", id, ts.Unix())
	_, _ = mac.Write(body)
	return "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func deliver(t *testing.T, h http.Handler, signature func(body []byte) string, data any) int {
	t.Helper()
	d, _ := json.Marshal(data)
	const id = "msg_1"
	body, _ := json.Marshal(map[string]any{"id": id, "type": "comment.created", "sequence": 7, "data": json.RawMessage(d)})
	req := httptest.NewRequest(http.MethodPost, "/hook", strings.NewReader(string(body)))
	req.Header.Set("Webhook-Id", id)
	req.Header.Set("Webhook-Timestamp", strconv.FormatInt(time.Now().Unix(), 10))
	req.Header.Set("Webhook-Signature", signature(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code
}

var comment = map[string]any{
	"task":    map[string]string{"id": "tsk_1", "key": "BE-1"},
	"comment": map[string]string{"body": "Fixed in https://git.example/acme/api/pull/42 and https://git.example/acme/web/pull/7."},
}

func TestLinksPullRequests(t *testing.T) {
	tr := newFakeTracker(t, http.StatusOK)
	h := newApp(config{Tracker: tr.URL, Token: "tok_x", Secret: secret, PullHost: "git.example"}, tr.Client(), slog.New(slog.DiscardHandler))
	signed := func(body []byte) string { return sign("msg_1", time.Now(), body) }
	if code := deliver(t, h, signed, comment); code != http.StatusNoContent {
		t.Fatalf("delivery %d", code)
	}
	if len(tr.calls) != 2 || !strings.HasPrefix(tr.calls[0], "PUT /api/tracker/tasks/tsk_1/remote-links Bearer tok_x") ||
		!strings.Contains(tr.calls[0], `"title":"PR #42"`) || !strings.Contains(tr.calls[1], `"url":"https://git.example/acme/web/pull/7"`) {
		t.Fatalf("calls %q", tr.calls)
	}
	// The same delivery again is a no-op.
	if code := deliver(t, h, signed, comment); code != http.StatusNoContent || len(tr.calls) != 2 {
		t.Fatalf("redelivery %d %q", code, tr.calls)
	}
}

// Comments are untrusted: only https URLs of the configured host, shaped
// like a pull request, become links.
func TestLinksOnlyPullRequestsOnTheConfiguredHost(t *testing.T) {
	tr := newFakeTracker(t, http.StatusOK)
	h := newApp(config{Tracker: tr.URL, Token: "tok_x", Secret: secret, PullHost: "git.example"}, tr.Client(), slog.New(slog.DiscardHandler))
	signed := func(body []byte) string { return sign("msg_1", time.Now(), body) }
	body := "https://evil.example/login?x=/pull/1 https://git.example.evil.net/a/b/pull/2 " +
		"https://git.example@evil.net/a/b/pull/3 http://git.example/a/b/pull/4 https://git.example/a/b/c/pull/5 " +
		"https://git.example/acme/api/pull/9"
	c := map[string]any{"task": map[string]string{"id": "tsk_1"}, "comment": map[string]string{"body": body}}
	if code := deliver(t, h, signed, c); code != http.StatusNoContent {
		t.Fatalf("delivery %d", code)
	}
	if len(tr.calls) != 1 || !strings.Contains(tr.calls[0], `"url":"https://git.example/acme/api/pull/9"`) {
		t.Fatalf("calls %q", tr.calls)
	}
}

func TestRejectsBadSignatures(t *testing.T) {
	tr := newFakeTracker(t, http.StatusOK)
	h := newApp(config{Tracker: tr.URL, Token: "tok_x", Secret: secret, PullHost: "git.example"}, tr.Client(), slog.New(slog.DiscardHandler))
	for name, sig := range map[string]func([]byte) string{
		"unsigned":  func([]byte) string { return "" },
		"tampered":  func(b []byte) string { return sign("msg_1", time.Now(), append(b, ' ')) },
		"other id":  func(b []byte) string { return sign("msg_2", time.Now(), b) },
		"too old":   func(b []byte) string { return sign("msg_1", time.Now().Add(-time.Hour), b) },
		"wrong ver": func(b []byte) string { return strings.Replace(sign("msg_1", time.Now(), b), "v1,", "v2,", 1) },
	} {
		if code := deliver(t, h, sig, comment); code != http.StatusUnauthorized {
			t.Errorf("%s: %d", name, code)
		}
	}
	if len(tr.calls) != 0 {
		t.Fatalf("calls %q", tr.calls)
	}
}

func TestTrackerErrorsAreRetried(t *testing.T) {
	tr := newFakeTracker(t, http.StatusForbidden)
	h := newApp(config{Tracker: tr.URL, Token: "tok_x", Secret: secret, PullHost: "git.example"}, tr.Client(), slog.New(slog.DiscardHandler))
	signed := func(body []byte) string { return sign("msg_1", time.Now(), body) }
	if code := deliver(t, h, signed, comment); code != http.StatusBadGateway {
		t.Fatalf("delivery %d", code)
	}
	// Not remembered: the tracker's retry is handled again.
	if code := deliver(t, h, signed, comment); code != http.StatusBadGateway || len(tr.calls) != 2 {
		t.Fatalf("retry %d %q", code, tr.calls)
	}
}
