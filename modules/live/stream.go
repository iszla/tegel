package live

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/sse"
	"github.com/iszla/tegel/modules/tenant"
)

// stream is one open connection.
type stream struct {
	conn         *sse.Stream
	tenant, user string
	principal    *auth.Principal
	topics       map[string]bool
	events       chan row // stored ones
	waiting      *waiting // ephemeral ones
	stale        atomic.Bool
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
	member, err := l.access.Member(ctx, p)
	if err != nil {
		l.log.ErrorContext(ctx, "member check failed", "error", err)
		http.Error(w, "member check failed", http.StatusInternalServerError)
		return
	}
	if !member {
		http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
		return
	}
	topics, status, err := l.allowedTopics(ctx, r.URL.Query().Get("topics"), p.IsGuest())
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
	s := &stream{
		tenant: tenantID, user: p.Subject, principal: p, topics: topics,
		events: make(chan row, bufferSize), waiting: newWaiting(), closed: make(chan struct{}),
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
	hasPosition := hasSince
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

	conn, err := sse.Open(w, r, sse.Options{
		Heartbeat: l.cfg.Heartbeat, WriteTimeout: l.cfg.WriteTimeout, Lifetime: l.cfg.MaxStream, Stopping: l.app.Stopping(),
		Recheck: auth.Recheck, RecheckEvery: l.cfg.Recheck,
		RecheckFailed: func(err error) { l.log.WarnContext(ctx, "rechecking the user failed", "error", err) },
	})
	if errors.Is(err, sse.ErrUnsupported) {
		// The server's write timeout would cut the stream, so fail loudly.
		l.log.ErrorContext(ctx, "can't stream", "error", err)
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	if err != nil {
		return // the client is gone
	}
	defer conn.Close()
	s.conn = conn
	// The ready event carries the cursor as its id, so a reconnect without
	// since resumes from here.
	if conn.SendMessage(sse.Message{ID: strconv.FormatInt(cursor, 10), Event: "ready", Data: struct{}{}}) != nil {
		return
	}
	if hasSince {
		ok, err := l.replay(ctx, s, since, cursor)
		if err != nil {
			l.log.WarnContext(ctx, "replay failed", "error", err)
			return
		}
		if !ok {
			if !s.resync(nil) {
				return
			}
			hasPosition = false // it fetches everything
		}
	}
	// Nobody knows what a client with a position missed of what isn't
	// stored.
	if topics := l.ephemeralTopics(s); hasPosition && len(topics) > 0 && !s.resync(topics) {
		return
	}
	var pause <-chan time.Time // while ephemeral events wait
	var sent time.Time
	for {
		select {
		case <-conn.Done():
			return
		case <-s.closed:
			return
		case ev := <-s.events:
			if ev.seq <= s.floor {
				continue
			}
			if !l.deliverRow(ctx, s, ev) {
				return
			}
		case <-s.waiting.some:
			if pause == nil {
				pause = time.After(ephemeralEvery - time.Since(sent))
			}
		case <-pause:
			pause, sent = nil, time.Now()
			if !l.sendWaiting(ctx, s) {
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
func (l *Live) replay(ctx context.Context, s *stream, since, cursor int64) (bool, error) {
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
		if s.topics[r.topic] && !l.deliverRow(ctx, s, r) {
			return true, ctx.Err()
		}
	}
	return true, nil
}

// resync tells the page to fetch its data again: that of topics, or
// everything if there are none. It reports whether the stream goes on.
func (s *stream) resync(topics []string) bool {
	return s.conn.Send("resync", struct {
		Topics []string `json:"topics,omitempty"`
	}{topics}) == nil
}

func (l *Live) deliverRow(ctx context.Context, s *stream, r row) bool {
	var e Event
	if err := json.Unmarshal([]byte(r.payload), &e); err != nil {
		return true
	}
	return l.deliver(ctx, s, strconv.FormatInt(r.seq, 10), r.topic, r.scope, e)
}

// deliver sends e if the stream's user may see its scope. Only stored
// events have an id. It reports false when the stream should end.
func (l *Live) deliver(ctx context.Context, s *stream, id, topic, scope string, e Event) bool {
	ok, err := l.inScope(ctx, s, topic, scope)
	if err != nil {
		l.log.WarnContext(ctx, "scope check failed", "error", err)
		return false
	}
	if !ok {
		return true
	}
	return s.conn.SendMessage(sse.Message{ID: id, Data: struct {
		Topic string `json:"topic"`
		Event
	}{topic, e}}) == nil
}

func (l *Live) inScope(ctx context.Context, s *stream, topic, scope string) (bool, error) {
	switch {
	case scope == "":
		return true, nil
	case strings.HasPrefix(scope, "user:"):
		return scope == "user:"+s.user, nil
	case s.principal.IsGuest(): // only "" and its own scope (ADR-0029)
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
		scopes, all, err := l.access.Scopes(ctx, s.principal, f.ViewPermission)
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
