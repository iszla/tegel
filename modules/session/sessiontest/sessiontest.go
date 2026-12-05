// Package sessiontest checks that a session.Store behaves as the manager
// expects. Run it from every store's tests.
package sessiontest

import (
	"context"
	"testing"
	"time"

	"github.com/iszla/tegel/modules/session"
)

// Run checks s. If s implements session.OwnerStore, owner indexing is
// checked too.
func Run(t *testing.T, s session.Store) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().Truncate(time.Millisecond)

	if _, ok, err := s.Load(ctx, "missing"); ok || err != nil {
		t.Fatalf("missing: %v %v", ok, err)
	}
	rec := session.Record{Data: []byte(`{"user":"anna"}`), Created: now, Expires: now.Add(time.Hour), Owner: "usr_anna"}
	if err := s.Save(ctx, "a", rec); err != nil {
		t.Fatal(err)
	}
	got, ok, err := s.Load(ctx, "a")
	if err != nil || !ok || string(got.Data) != string(rec.Data) || !got.Created.Equal(rec.Created) || !got.Expires.Equal(rec.Expires) || got.Owner != "usr_anna" {
		t.Fatalf("load: %+v %v %v", got, ok, err)
	}

	rec.Data = []byte(`{"user":"bert"}`)
	if err := s.Save(ctx, "a", rec); err != nil {
		t.Fatal(err)
	}
	if found, err := s.Update(ctx, "gone", rec); found || err != nil {
		t.Fatalf("update of a missing record: %v %v", found, err)
	}
	if _, ok, _ := s.Load(ctx, "gone"); ok {
		t.Fatal("update created a record")
	}
	if got, _, _ := s.Load(ctx, "a"); string(got.Data) != `{"user":"bert"}` {
		t.Fatalf("overwrite: %s", got.Data)
	}
	rec.Data = []byte(`{"user":"cleo"}`)
	if found, err := s.Update(ctx, "a", rec); !found || err != nil {
		t.Fatalf("update: %v %v", found, err)
	}
	if got, _, _ := s.Load(ctx, "a"); string(got.Data) != `{"user":"cleo"}` || got.Owner != "usr_anna" {
		t.Fatalf("after update: %+v", got)
	}

	if err := s.Save(ctx, "old", session.Record{Data: []byte("{}"), Created: now.Add(-2 * time.Hour), Expires: now.Add(-time.Second)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeleteExpired(ctx, now); err != nil {
		t.Fatalf("delete expired: %v", err)
	}
	if got, ok, _ := s.Load(ctx, "old"); ok && got.Expires.After(now) {
		t.Fatal("expired record came back as valid")
	}

	if err := s.Delete(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, "a"); err != nil {
		t.Fatalf("deleting twice: %v", err)
	}
	if _, ok, _ := s.Load(ctx, "a"); ok {
		t.Fatal("deleted record survived")
	}

	os, ok := s.(session.OwnerStore)
	if !ok {
		return
	}
	for _, k := range []string{"p1", "p2", "p3"} {
		if err := s.Save(ctx, k, session.Record{Data: []byte("{}"), Created: now, Expires: now.Add(time.Hour), Owner: "usr_kim"}); err != nil {
			t.Fatal(err)
		}
	}
	_ = s.Save(ctx, "other", session.Record{Data: []byte("{}"), Created: now, Expires: now.Add(time.Hour), Owner: "usr_lee"})
	n, err := os.DeleteOwner(ctx, "usr_kim", "p2")
	if err != nil || n != 2 {
		t.Fatalf("delete owner: %d %v", n, err)
	}
	for k, want := range map[string]bool{"p1": false, "p2": true, "p3": false, "other": true} {
		if _, ok, _ := s.Load(ctx, k); ok != want {
			t.Errorf("%s present=%v, want %v", k, ok, want)
		}
	}
	// a session whose owner changes leaves the old owner's index
	_ = s.Save(ctx, "p2", session.Record{Data: []byte("{}"), Created: now, Expires: now.Add(time.Hour), Owner: "usr_lee"})
	if n, _ := os.DeleteOwner(ctx, "usr_kim", ""); n != 0 {
		t.Errorf("stale owner index: deleted %d", n)
	}
	if n, _ := os.DeleteOwner(ctx, "usr_lee", ""); n != 2 {
		t.Errorf("new owner: deleted %d", n)
	}
}
