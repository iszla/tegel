package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type config struct {
	Addr, Tracker, Token, Secret string
	// PullHost is the only host whose pull request URLs are linked
	// ("github.com").
	PullHost string
}

// app receives webhook deliveries on /hook.
type app struct {
	cfg    config
	client *http.Client
	log    *slog.Logger
	now    func() time.Time
	pulls  *regexp.Regexp

	mu   sync.Mutex
	seen map[string]time.Time // delivery ids, for idempotency
}

func newApp(cfg config, client *http.Client, log *slog.Logger) http.Handler {
	a := &app{cfg: cfg, client: client, log: log, now: time.Now, pulls: pullURL(cfg.PullHost), seen: map[string]time.Time{}}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /hook", a.hook)
	return mux
}

// delivery is the envelope of every webhook.
type delivery struct {
	ID       string          `json:"id"`
	Type     string          `json:"type"`
	Sequence int64           `json:"sequence"`
	Data     json.RawMessage `json:"data"`
}

// commentCreated is the data of comment.created.
type commentCreated struct {
	Task struct {
		ID  string `json:"id"`
		Key string `json:"key"`
	} `json:"task"`
	Comment struct {
		Body string `json:"body"`
	} `json:"comment"`
}

const tolerance = 5 * time.Minute

func (a *app) hook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		http.Error(w, "reading the body", http.StatusBadRequest)
		return
	}
	if err := verify(a.cfg.Secret, r.Header, body, a.now()); err != nil {
		http.Error(w, err.Error(), http.StatusUnauthorized)
		return
	}
	var d delivery
	if err := json.Unmarshal(body, &d); err != nil {
		http.Error(w, "not JSON", http.StatusBadRequest)
		return
	}
	// Deliveries may come more than once (retries, redeliveries).
	if a.dup(r.Header.Get("Webhook-Id")) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if d.Type == "comment.created" {
		var c commentCreated
		if err := json.Unmarshal(d.Data, &c); err != nil {
			http.Error(w, "bad data", http.StatusBadRequest)
			return
		}
		if err := a.linkPulls(r.Context(), c); err != nil {
			a.log.ErrorContext(r.Context(), "linking pull requests", "task", c.Task.Key, "err", err)
			a.forget(r.Header.Get("Webhook-Id"))
			// A 5xx makes the tracker retry later.
			http.Error(w, "the tracker said no", http.StatusBadGateway)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *app) dup(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	for k, at := range a.seen {
		if now.Sub(at) > 2*tolerance {
			delete(a.seen, k)
		}
	}
	if _, ok := a.seen[id]; ok {
		return true
	}
	a.seen[id] = now
	return false
}

func (a *app) forget(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.seen, id)
}

// pullURL matches pull request URLs on host ("https://github.com/acme/api/pull/42").
// Comments are untrusted: an exact host and path shape keep a comment from
// turning any URL into a trusted-looking "PR #N" link.
func pullURL(host string) *regexp.Regexp {
	return regexp.MustCompile(`https://` + regexp.QuoteMeta(host) + `/[\w.-]+/[\w.-]+/pull/(\d+)\b`)
}

// linkPulls adds a remote link for every pull request in the comment.
// Setting the same URL again replaces the link, so retries are harmless.
func (a *app) linkPulls(ctx context.Context, c commentCreated) error {
	for _, m := range a.pulls.FindAllStringSubmatch(c.Comment.Body, 10) {
		link := map[string]string{"url": m[0], "title": "PR #" + m[1], "status": "open", "tone": "neutral"}
		if err := a.call(ctx, http.MethodPut, "/api/tracker/tasks/"+url.PathEscape(c.Task.ID)+"/remote-links", link); err != nil {
			return err
		}
	}
	return nil
}

func (a *app) call(ctx context.Context, method, path string, body any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(a.cfg.Tracker, "/")+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+a.cfg.Token)
	req.Header.Set("Content-Type", "application/json")
	res, err := a.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		return fmt.Errorf("%s %s: %d %s", method, path, res.StatusCode, msg)
	}
	return nil
}

var errSignature = errors.New("invalid signature")

// verify checks a delivery's signature (Standard Webhooks): "v1," and the
// base64 HMAC-SHA256 of "<id>.<timestamp>.<body>" under the secret's
// key, and a timestamp within tolerance of now.
func verify(secret string, h http.Header, body []byte, now time.Time) error {
	key, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, "whsec_"))
	if err != nil || len(key) == 0 {
		return errors.New("WEBHOOK_SECRET must be whsec_ and base64")
	}
	sec, err := strconv.ParseInt(h.Get("Webhook-Timestamp"), 10, 64)
	if err != nil {
		return errSignature
	}
	if d := now.Sub(time.Unix(sec, 0)); d > tolerance || d < -tolerance {
		return errSignature
	}
	mac := hmac.New(sha256.New, key)
	_, _ = fmt.Fprintf(mac, "%s.%d.", h.Get("Webhook-Id"), sec)
	_, _ = mac.Write(body)
	want := "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil))
	for sig := range strings.FieldsSeq(h.Get("Webhook-Signature")) {
		if hmac.Equal([]byte(sig), []byte(want)) {
			return nil
		}
	}
	return errSignature
}
