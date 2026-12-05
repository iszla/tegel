//go:build integration

package inbox_test

import (
	"context"
	"testing"
	"time"

	"github.com/iszla/tegel/modules/db/postgres"
	"github.com/iszla/tegel/modules/inbox"
	"github.com/iszla/tegel/tegeltest"
	"github.com/iszla/tegel/tegeltest/containers"
)

func TestPostgres(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_URL="+containers.Postgres(t)))
	e := setupWith(t, app, postgres.New(app))
	for range 3 {
		e.now = e.now.Add(time.Minute)
		e.notify(in("acme"), inbox.Notification{Recipients: []string{"anna", "bert"}, Kind: "mention", Ref: "task:1", Group: "task:1"})
	}
	e.notify(in("acme"), inbox.Notification{Recipients: []string{"anna"}, Kind: "watched", Ref: "task:2"}) // off by default
	p := e.list("anna", inbox.ListOptions{Limit: 1})
	if len(p.Entries) != 1 || p.Entries[0].Count != 3 || p.Unread != 1 || p.Next != "" {
		t.Fatalf("grouped %+v", p)
	}
	if p := e.list("bert", inbox.ListOptions{}); len(p.Entries) != 0 {
		t.Fatalf("bert can't see %+v", p)
	}
	e.must(e.inbox.MarkRead(as("anna"), p.Entries[0].ID))
	e.notify(in("acme"), inbox.Notification{Recipients: []string{"anna"}, Kind: "mention", Ref: "task:1", Group: "task:1"})
	e.now = e.now.Add(time.Minute)
	e.notify(in("acme"), inbox.Notification{Recipients: []string{"anna"}, Kind: "mention", Ref: "task:3"})
	first := e.list("anna", inbox.ListOptions{Limit: 2})
	rest := e.list("anna", inbox.ListOptions{Limit: 2, After: first.Next})
	if len(first.Entries) != 2 || len(rest.Entries) != 1 || first.Unread != 2 {
		t.Fatalf("pages %+v %+v", first, rest)
	}
	e.must(e.inbox.SetPref(as("anna"), "watched", true))
	e.must(e.inbox.SetPref(as("anna"), "watched", false))
	e.must(e.inbox.MarkAllRead(as("anna")))
	e.now = e.now.Add(100 * 24 * time.Hour)
	if n, err := e.inbox.Prune(context.Background()); err != nil || n != 3 {
		t.Fatalf("prune %d %v", n, err)
	}
}
