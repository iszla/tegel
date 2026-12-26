package live

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/tenant"
)

// stream is one open connection.
type stream struct {
	tenant, user, subject string
	guest                 bool // only "" and its own user scope (ADR-0029)
	topics                map[string]bool
	events                chan row
	stale                 atomic.Bool
	// floor is the sequence the client already has: events up to it are
	// skipped.
	floor     int64
	closeOnce sync.Once
	closed    chan struct{}

	scopes map[string]*scopeCache // by permission
}

type scopeCache struct {
	set     map[string]bool
	all     bool
	fetched time.Time
}

func (s *stream) overflow() { s.closeOnce.Do(func() { close(s.closed) }) }

func (l *Live) serve(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tenantID, ok := tenant.Lookup(ctx)
	if !ok {
		http.NotFound(w, r)
		return
	}
	p, ok := auth.From(ctx)
	if !ok {
		http.Error(w, "sign in", http.StatusUnauthorized)
		return
	}
	// Only the tenant's members get its streams, and guests of something
	// in it (ADR-0029); events with an empty scope go to every stream.
	guest := p.IsGuest()
	if guest {
		if p.Guest.Tenant != tenantID {
			http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
			return
		}
	} else {
		member, err := l.isMember(ctx, p)
		if err != nil {
			l.log.ErrorContext(ctx, "member check failed", "error", err)
			http.Error(w, "member check failed", http.StatusInternalServerError)
			return
		}
		if !member {
			http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
			return
		}
	}
	topics, status, err := l.allowedTopics(ctx, r.URL.Query().Get("topics"), guest)
	if err != nil {
		l.log.ErrorContext(ctx, "topic check failed", "error", err)
		http.Error(w, "topic check failed", http.StatusInternalServerError)
		return
	}
	if status != 0 {
		http.Error(w, http.StatusText(status), status)
		return
	}
	since, hasSince, err := sinceOf(r)
	if err != nil {
		http.Error(w, "bad Last-Event-ID or since", http.StatusBadRequest)
		return
	}
	rc := http.NewResponseController(w)
	if err := rc.SetWriteDeadline(time.Time{}); err != nil {
		// A response writer wrapper without Unwrap: the server's write
		// timeout would cut the stream, so fail loudly instead.
		l.log.ErrorContext(ctx, "can't clear the write deadline", "error", err)
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	s := &stream{
		tenant: tenantID, user: p.Subject, subject: authz.SubjectOf(p), guest: guest, topics: topics,
		events: make(chan row, bufferSize), closed: make(chan struct{}),
	}
	cursor, err := l.attach(ctx, s)
	if errors.Is(err, errTooMany) {
		http.Error(w, "too many streams", http.StatusTooManyRequests)
		return
	}
	if err != nil {
		l.log.ErrorContext(ctx, "attach failed", "error", err)
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	defer l.detach(s)
	if hasSince && since > cursor {
		// Views return Seq, which runs ahead of a busy hub by up to a poll:
		// the stream skips what the client has instead of resyncing. Only
		// an id beyond the tenant's sequence is invalid.
		latest, err := l.seq(ctx, s.tenant)
		if err != nil {
			l.log.ErrorContext(ctx, "reading the sequence failed", "error", err)
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		if since <= latest {
			s.floor, cursor, hasSince = since, since, false
		}
	}

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	send := func(format string, args ...any) bool {
		// A client that stops reading would block the write, and with it
		// the checks of the stream's lifetime and of shutdown.
		if rc.SetWriteDeadline(time.Now().Add(l.cfg.WriteTimeout)) != nil {
			return false
		}
		if _, err := fmt.Fprintf(w, format, args...); err != nil { //nolint:gosec // constant event-stream formats; args are integers and server-encoded JSON
			return false
		}
		if rc.Flush() != nil {
			return false
		}
		// HTTP/2 resets the stream when a deadline passes, even if nothing
		// is being written.
		return rc.SetWriteDeadline(time.Time{}) == nil
	}
	// What the server writes after the handler, to a client that may have
	// stalled.
	defer func() { _ = rc.SetWriteDeadline(time.Now().Add(l.cfg.WriteTimeout)) }()
	// The ready event carries the cursor as its id, so a reconnect without
	// since resumes from here.
	if !send("retry: 2000\nid: %d\nevent: ready\ndata: {}\n\n", cursor) {
		return
	}
	if hasSince {
		ok, err := l.replay(ctx, s, since, cursor, send)
		if err != nil {
			l.log.WarnContext(ctx, "replay failed", "error", err)
			return
		}
		if !ok && !send("event: resync\ndata: {}\n\n") {
			return
		}
	}

	stopping := l.app.Stopping()
	lifetime := time.NewTimer(l.cfg.MaxStream)
	defer lifetime.Stop()
	beat := time.NewTicker(l.cfg.Heartbeat)
	defer beat.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-lifetime.C:
			return
		case <-stopping:
			return
		case <-s.closed:
			return
		case <-beat.C:
			if !send(": ping\n\n") {
				return
			}
		case ev := <-s.events:
			if ev.seq <= s.floor {
				continue
			}
			if !l.deliver(ctx, s, ev, send) {
				return
			}
		}
	}
}

// allowedTopics parses topics and keeps those the topic check allows. A
// non-zero status refuses the stream.
func (l *Live) allowedTopics(ctx context.Context, list string, guest bool) (map[string]bool, int, error) {
	out := map[string]bool{}
	asked := 0
	for t := range strings.SplitSeq(list, ",") {
		if t = strings.TrimSpace(t); t == "" || out[t] {
			continue
		}
		if asked++; asked > maxTopics {
			return nil, http.StatusBadRequest, nil
		}
		f, found := l.family(t)
		if !found || (guest && !f.Guests) {
			continue
		}
		ok := true
		if f.Check != nil {
			var err error
			if ok, err = f.Check(ctx, t); err != nil {
				return nil, 0, err
			}
		}
		if ok {
			out[t] = true
		}
	}
	switch {
	case asked == 0:
		return nil, http.StatusBadRequest, nil
	case len(out) == 0:
		return nil, http.StatusForbidden, nil
	}
	return out, 0, nil
}

func sinceOf(r *http.Request) (int64, bool, error) {
	v := r.Header.Get("Last-Event-ID")
	if v == "" {
		v = r.URL.Query().Get("since")
	}
	if v == "" {
		return 0, false, nil
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 0 {
		return 0, false, errors.New("bad sequence")
	}
	return n, true, nil
}

// replay sends the stream's events in (since, cursor]. It reports false if
// any of them are gone (or since is ahead), so the client must resync.
func (l *Live) replay(ctx context.Context, s *stream, since, cursor int64, send func(string, ...any) bool) (bool, error) {
	if since > cursor {
		return false, nil
	}
	if since == cursor {
		return true, nil
	}
	rows, err := l.db.QueryContext(ctx, l.q(`SELECT tenant_id, seq, topic, scope, payload FROM tegel_live_events
WHERE tenant_id = $1 AND seq > $2 AND seq <= $3 ORDER BY seq`), s.tenant, since, cursor)
	if err != nil {
		return false, err
	}
	var got []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.tenant, &r.seq, &r.topic, &r.scope, &r.payload); err != nil {
			_ = rows.Close()
			return false, err
		}
		got = append(got, r)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return false, err
	}
	if int64(len(got)) != cursor-since {
		return false, nil // pruned: sequences are contiguous per tenant
	}
	for _, r := range got {
		if s.topics[r.topic] && !l.deliver(ctx, s, r, send) {
			return true, ctx.Err()
		}
	}
	return true, nil
}

// deliver sends ev if the stream's user may see its scope. It reports
// false when the stream should end.
func (l *Live) deliver(ctx context.Context, s *stream, ev row, send func(string, ...any) bool) bool {
	ok, err := l.inScope(ctx, s, ev.topic, ev.scope)
	if err != nil {
		l.log.WarnContext(ctx, "scope check failed", "error", err)
		return false
	}
	if !ok {
		return true
	}
	var e Event
	if err := json.Unmarshal([]byte(ev.payload), &e); err != nil {
		return true
	}
	data, _ := json.Marshal(struct {
		Topic string `json:"topic"`
		Event
	}{ev.topic, e})
	return send("id: %d\ndata: %s\n\n", ev.seq, data)
}

func (l *Live) inScope(ctx context.Context, s *stream, topic, scope string) (bool, error) {
	switch {
	case scope == "":
		return true, nil
	case strings.HasPrefix(scope, "user:"):
		return scope == "user:"+s.user, nil
	case s.guest:
		return false, nil
	}
	f, _ := l.family(topic)
	if f.ViewPermission == "" {
		return false, nil
	}
	stale := s.stale.Swap(false)
	if stale {
		s.scopes = nil
	}
	c := s.scopes[f.ViewPermission]
	if c == nil || l.now().Sub(c.fetched) > l.cfg.ScopeTTL {
		scopes, all, err := l.az.For(s.tenant, s.subject).Scopes(ctx, f.ViewPermission)
		if err != nil {
			return false, err
		}
		c = &scopeCache{set: map[string]bool{}, all: all, fetched: l.now()}
		for _, sc := range scopes {
			c.set[sc] = true
		}
		if s.scopes == nil {
			s.scopes = map[string]*scopeCache{}
		}
		s.scopes[f.ViewPermission] = c
	}
	return c.all || c.set[scope], nil
}

func (l *Live) isMember(ctx context.Context, p *auth.Principal) (bool, error) {
	user, ok := strings.CutPrefix(authz.SubjectOf(p), "user:")
	if !ok {
		return false, nil
	}
	return l.az.IsMember(ctx, user)
}
