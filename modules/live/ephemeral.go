package live

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/iszla/tegel/modules/tenant"
)

const (
	// ephemeralEvery is how often a stream sends its waiting ephemeral
	// events.
	ephemeralEvery = 250 * time.Millisecond
	// maxWaiting is how many different ones wait per stream.
	maxWaiting = 256
)

// PublishEphemeral sends event on topic to the streams that are open right
// now, in the tenant in ctx, and then forgets it. It is for what changes
// often and is soon stale, such as progress, on families with
// AllowEphemeral. Who receives it is decided as for Publish.
//
// Only streams of this instance get it, and a page that was disconnected
// never does: what a page must not miss goes through Publish. There is no
// transaction, so call it after the commit. An event that waits is replaced
// by the next with the same topic, scope, type and ID.
func (l *Live) PublishEphemeral(ctx context.Context, topic, scope string, e Event) error {
	if err := l.checkEvent(topic, scope); err != nil {
		return err
	}
	switch f, ok := l.family(topic); {
	case !ok:
		return fmt.Errorf("live: no topic family for %q", topic)
	case !f.AllowEphemeral:
		return fmt.Errorf("live: the topic family %q doesn't have AllowEphemeral, so its pages wouldn't know that they may miss %q", f.Prefix, topic)
	}
	tenantID := tenant.From(ctx)
	l.mu.Lock()
	defer l.mu.Unlock()
	h := l.hubs[tenantID]
	if h == nil {
		return nil
	}
	for s := range h.streams {
		if s.topics[topic] {
			s.waiting.add(topic, scope, e)
		}
	}
	return nil
}

// ephemeralTopics lists the topics on which s may have missed something
// that wasn't stored.
func (l *Live) ephemeralTopics(s *stream) []string {
	var out []string
	for t := range s.topics {
		if f, _ := l.family(t); f.AllowEphemeral {
			out = append(out, t)
		}
	}
	slices.Sort(out)
	return out
}

type waitingKey struct{ topic, scope, kind, id string }

// waiting has a stream's ephemeral events until they are sent.
type waiting struct {
	// some holds a value when there is something to take.
	some chan struct{}

	mu      sync.Mutex
	order   []waitingKey
	events  map[waitingKey]Event
	dropped map[string]bool // topics
}

func newWaiting() *waiting {
	return &waiting{some: make(chan struct{}, 1), events: map[waitingKey]Event{}, dropped: map[string]bool{}}
}

func (w *waiting) add(topic, scope string, e Event) {
	k := waitingKey{topic, scope, e.Type, e.ID}
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, ok := w.events[k]; !ok {
		if len(w.order) >= maxWaiting {
			for _, old := range w.order {
				w.dropped[old.topic] = true
			}
			w.dropped[topic] = true
			w.order = nil
			clear(w.events)
		}
		if w.dropped[topic] {
			return // the page fetches the topic again anyway
		}
		w.order = append(w.order, k)
	}
	w.events[k] = e
	select {
	case w.some <- struct{}{}:
	default:
	}
}

// take empties w: the topics to fetch again, and the events.
func (w *waiting) take() (dropped []string, order []waitingKey, events map[waitingKey]Event) {
	w.mu.Lock()
	defer w.mu.Unlock()
	dropped, order, events = slices.Sorted(maps.Keys(w.dropped)), w.order, w.events
	w.order, w.events, w.dropped = nil, map[waitingKey]Event{}, map[string]bool{}
	return dropped, order, events
}

// sendWaiting sends the stream's ephemeral events. It reports false when
// the stream should end.
func (l *Live) sendWaiting(ctx context.Context, s *stream) bool {
	dropped, order, events := s.waiting.take()
	if len(dropped) > 0 && !s.resync(dropped) {
		return false
	}
	for _, k := range order {
		if !l.deliver(ctx, s, "", k.topic, k.scope, events[k]) {
			return false
		}
	}
	return true
}
