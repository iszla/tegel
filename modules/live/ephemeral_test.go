package live_test

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/iszla/tegel/modules/live"
)

// progress sets up a family whose events needn't be stored.
func progress(t *testing.T, extraEnv ...string) *env {
	t.Helper()
	e := setup(t, extraEnv...)
	e.live.Topics(live.Family{Prefix: "progress:", ViewPermission: "task.view", AllowEphemeral: true})
	return e
}

func (e *env) ephemeral(topic, scope, id string, version int64) {
	e.t.Helper()
	e.must(e.live.PublishEphemeral(in("acme"), topic, scope, live.Event{Type: "progress", ID: id, Version: version}))
}

func TestEphemeralEventsReachWhoeverListens(t *testing.T) {
	e := progress(t)
	e.ephemeral("progress:7", "", "before", 1) // nobody listens: gone
	anna := e.open("acme", "anna", "topics=progress:7")
	anna.ready(t)
	bert := e.open("acme", "bert", "topics=progress:7")
	bert.ready(t)
	e.ephemeral("progress:8", "", "another", 1)
	e.ephemeral("progress:7", "project:b", "hidden", 1)
	e.ephemeral("progress:7", "project:a", "hers", 1)
	e.must(e.live.PublishEphemeral(in("globex"), "progress:7", "", live.Event{ID: "globex"}))
	m := anna.next(t)
	if m.Data["id"] != "hers" || m.Data["type"] != "progress" || m.Data["topic"] != "progress:7" || m.Data["version"] != 1.0 {
		t.Fatalf("%+v", m)
	}
	if m.ID != "" || m.Event != "" {
		t.Errorf("an id would move the browser's position: %+v", m)
	}
	anna.quiet(t)
	bert.quiet(t)
	if seq, err := e.live.Seq(in("acme")); err != nil || seq != 0 {
		t.Errorf("something was stored: %d %v", seq, err)
	}
}

func TestEphemeralEventsAreMerged(t *testing.T) {
	e := progress(t)
	s := e.open("acme", "anna", "topics=progress:7")
	s.ready(t)
	started := time.Now()
	for i := range int64(100) {
		e.ephemeral("progress:7", "", "job", i+1)
		time.Sleep(5 * time.Millisecond)
	}
	var got []message
	for len(got) == 0 || got[len(got)-1].Data["version"] != 100.0 {
		got = append(got, s.next(t))
	}
	// At most one each 250 ms, the first at once.
	if limit := int(time.Since(started)/(250*time.Millisecond)) + 1; len(got) < 2 || len(got) > limit {
		t.Errorf("%d messages for 100 events, want 2 to %d", len(got), limit)
	}
	s.quiet(t)
}

func TestOnlyFamiliesThatAllowItHaveEphemeralEvents(t *testing.T) {
	e := progress(t)
	for topic, want := range map[string]string{"board:1": "AllowEphemeral", "nobody:1": "family", "": "empty"} {
		err := e.live.PublishEphemeral(in("acme"), topic, "", live.Event{Type: "x"})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", topic, err)
		}
	}
	app, small := signedIn(t)
	small.live.Topics(live.Family{Prefix: "progress:", AllowEphemeral: true})
	small.start(app)
	if err := small.live.PublishEphemeral(in("default"), "progress:1", "project:a", live.Event{}); err == nil {
		t.Error("a scope that nobody has")
	}
}

// Both kinds on one topic: the progress may be lost, the end may not.
func TestATopicCanHaveBothKinds(t *testing.T) {
	e := progress(t)
	s := e.open("acme", "anna", "topics=progress:7")
	last := s.ready(t)
	e.ephemeral("progress:7", "", "job", 41)
	if m := s.next(t); m.Data["version"] != 41.0 {
		t.Fatalf("%+v", m)
	}
	s.cancel()
	<-s.done
	e.ephemeral("progress:7", "", "job", 99)
	e.publish("acme", "progress:7", "", "done", "job")
	r := e.open("acme", "anna", "topics=progress:7,board:1", "Last-Event-ID", last)
	if m := r.next(t); m.Data["type"] != "done" || m.ID == "" {
		t.Fatalf("the stored event isn't replayed: %+v", m)
	}
	m := r.next(t)
	if want := (map[string]any{"topics": []any{"progress:7"}}); m.Event != "resync" || !reflect.DeepEqual(m.Data, want) {
		t.Fatalf("not told to fetch progress again: %+v", m)
	}
	r.quiet(t)
}

func TestWhoIsToldToFetchAgain(t *testing.T) {
	e := progress(t)
	e.publish("acme", "board:1", "project:a", "x", "one")
	// Without a position nothing was missed, as far as anyone knows.
	s := e.open("acme", "anna", "topics=progress:7")
	s.ready(t)
	s.quiet(t)
	// Every event of a board is stored.
	b := e.open("acme", "anna", "topics=board:1&since=1")
	b.ready(t)
	b.quiet(t)
	// Up to date with what is stored, but maybe not with the rest.
	p := e.open("acme", "anna", "topics=progress:7&since=1")
	if m := p.next(t); m.Event != "resync" || m.Data["topics"] == nil {
		t.Fatalf("%+v", m)
	}
	// When everything has to be fetched again, once is enough.
	all := e.open("acme", "anna", "topics=progress:7&since=99")
	if m := all.next(t); m.Event != "resync" || m.Data["topics"] != nil {
		t.Fatalf("%+v", m)
	}
	all.quiet(t)
}

// The position is ahead of what this instance has polled: no replay, but
// ephemeral events may still have been missed.
func TestPositionAheadOfTheHubStillFetchesProgress(t *testing.T) {
	e := progress(t, "TEGEL_LIVE_POLL=500ms")
	e.open("acme", "anna", "topics=board:1").ready(t)
	e.publish("acme", "board:1", "project:a", "x", "one")
	s := e.open("acme", "anna", "topics=progress:7&since=1")
	if m := s.next(t); m.Event != "resync" || m.Data["topics"] == nil {
		t.Fatalf("%+v", m)
	}
}

func TestTooManyWaitingAreDroppedWithAWord(t *testing.T) {
	e := progress(t)
	s := e.open("acme", "anna", "topics=progress:7,progress:8,board:1")
	s.ready(t)
	e.ephemeral("progress:8", "", "first", 1) // sent at once; the rest waits
	if m := s.next(t); m.Data["id"] != "first" {
		t.Fatalf("%+v", m)
	}
	for i := range 257 {
		e.ephemeral("progress:7", "", fmt.Sprint("job", i), 1)
	}
	if m := s.next(t); m.Event != "resync" || !reflect.DeepEqual(m.Data["topics"], []any{"progress:7"}) {
		t.Fatalf("%+v", m)
	}
	e.publish("acme", "board:1", "project:a", "x", "stored")
	e.ephemeral("progress:7", "", "after", 1)
	got := map[any]bool{}
	for !got["stored"] || !got["after"] {
		got[s.next(t).Data["id"]] = true
	}
}

// However many there are, the stored events come through.
func TestFrequentProgressDoesNotPushOutStoredEvents(t *testing.T) {
	e := progress(t)
	s := e.open("acme", "anna", "topics=progress:7,board:1")
	if s.status != http.StatusOK {
		t.Fatal(s.status)
	}
	started := time.Now()
	for i := range int64(20_000) {
		e.ephemeral("progress:7", "", "job", i)
	}
	if d := time.Since(started); d > 5*time.Second {
		t.Errorf("took %v", d)
	}
	e.publish("acme", "board:1", "project:a", "x", "stored")
	for s.next(t).Data["id"] != "stored" {
		continue // progress may come first
	}
}

func TestEphemeralWithoutATenantIsABug(t *testing.T) {
	e := progress(t)
	defer func() {
		if recover() == nil {
			t.Error("should panic, as Publish does")
		}
	}()
	_ = e.live.PublishEphemeral(context.Background(), "progress:7", "", live.Event{})
}
