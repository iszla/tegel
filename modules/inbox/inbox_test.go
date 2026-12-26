package inbox_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/inbox"
	"github.com/iszla/tegel/modules/live"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/tenant"
	"github.com/iszla/tegel/modules/tenant/tenanttest"
	"github.com/iszla/tegel/tegeltest"
)

type env struct {
	t     testing.TB
	db    *db.DB
	az    *authz.Authz
	inbox *inbox.Inbox
	now   time.Time
	// resolved records the batches the resolver was called with.
	resolved [][]string
}

func in(id string) context.Context { return tenant.With(context.Background(), id) }

func as(user string) context.Context {
	return auth.WithPrincipal(in("acme"), &auth.Principal{Subject: user})
}

func setup(t testing.TB) *env {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_PATH="+filepath.Join(t.TempDir(), "inbox.db")))
	return setupWith(t, app, sqlite.New(app))
}

func setupWith(t testing.TB, app *core.App, d *db.DB) *env {
	t.Helper()
	e := &env{t: t, db: d, now: time.UnixMilli(1_000_000_000_000).UTC()}
	migrate.New(app, d, migrate.MustMerge(authz.Migrations, live.Migrations, inbox.Migrations))
	e.az = authz.New(app, d)
	l := live.New(app, d, live.Grants(e.az))
	e.inbox = inbox.New(app, d, e.az, inbox.WithLive(l))
	inbox.SetClock(e.inbox, func() time.Time { return e.now })
	e.inbox.Kinds(
		inbox.Kind{ID: "mention", Name: "Mentions"},
		inbox.Kind{ID: "assigned", Name: "Assigned to you"},
		inbox.Kind{ID: "watched", Name: "Changes to watched tasks", Off: true},
	)
	e.inbox.Source("task:", func(ctx context.Context, refs []string) (map[string]inbox.Item, error) {
		e.resolved = append(e.resolved, slices.Clone(refs))
		out := map[string]inbox.Item{}
		for _, r := range refs {
			if r != "task:gone" {
				out[r] = inbox.Item{Title: "Title of " + r, Link: "/tasks/" + strings.TrimPrefix(r, "task:")}
			}
		}
		return out, nil
	})
	tegeltest.Start(t, app)
	for _, ctx := range []context.Context{in("acme"), in("globex")} {
		e.must(e.az.PutRole(ctx, authz.Role{ID: "viewer", Name: "Viewer", Permissions: []string{"task.view"}}))
		for _, u := range []string{"anna", "bert", "olle"} {
			e.must(e.az.AddMember(ctx, u))
		}
		for _, u := range []string{"anna", "olle"} {
			e.must(e.az.Grant(ctx, "user:"+u, "viewer", "project:be"))
		}
	}
	return e
}

func (e *env) must(err error) {
	e.t.Helper()
	if err != nil {
		e.t.Fatal(err)
	}
}

// notify sends n in its own transaction, as olle unless Actor is set.
func (e *env) notify(ctx context.Context, n inbox.Notification) {
	e.t.Helper()
	if n.Perm == "" {
		n.Perm, n.Scope = "task.view", "project:be"
	}
	e.must(e.db.Tx(ctx, func(tx *sql.Tx) error { return e.inbox.Notify(ctx, tx, n) }))
}

func (e *env) list(user string, o inbox.ListOptions) inbox.Page {
	e.t.Helper()
	p, err := e.inbox.List(as(user), o)
	e.must(err)
	return p
}

func TestNotifyOnlyWhoMaySee(t *testing.T) {
	e := setup(t)
	e.notify(in("acme"), inbox.Notification{Recipients: []string{"anna", "bert", "nobody"}, Kind: "mention", Ref: "task:1", Actor: "olle"})
	if p := e.list("anna", inbox.ListOptions{}); len(p.Entries) != 1 || p.Unread != 1 {
		t.Fatalf("anna %+v", p)
	}
	for _, u := range []string{"bert", "nobody"} {
		if p := e.list(u, inbox.ListOptions{}); len(p.Entries) != 0 || p.Unread != 0 {
			t.Fatalf("%s without access got %+v", u, p)
		}
	}
	got := e.list("anna", inbox.ListOptions{}).Entries[0]
	if got.Kind != "mention" || got.Ref != "task:1" || got.Actor != "olle" || got.Count != 1 || got.Read || !got.Available ||
		got.Item.Title != "Title of task:1" || !got.Created.Equal(e.now) {
		t.Fatalf("entry %+v", got)
	}
}

// Notify checks permissions inside the caller's transaction. Through the
// pool, each caller would hold one connection and wait for a second, so
// more concurrent callers than connections would stall until their
// deadline.
func TestNotifyNeedsNoSecondConnection(t *testing.T) {
	const pool, callers = 2, 8
	app := tegeltest.New(t, tegeltest.WithEnv(
		"TEGEL_DB_PATH="+filepath.Join(t.TempDir(), "inbox.db"),
		fmt.Sprintf("TEGEL_DB_POOL_MAX_OPEN_CONNS=%d", pool),
	))
	e := setupWith(t, app, sqlite.New(app))
	ctx, cancel := context.WithTimeout(in("acme"), 3*time.Second)
	defer cancel()
	errs := make(chan error, callers)
	var wg sync.WaitGroup
	for range callers {
		wg.Go(func() {
			errs <- e.db.Tx(ctx, func(tx *sql.Tx) error {
				return e.inbox.Notify(ctx, tx, inbox.Notification{
					Recipients: []string{"anna", "bert"}, Kind: "mention", Ref: "task:1", Perm: "task.view", Scope: "project:be",
				})
			})
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if p := e.list("anna", inbox.ListOptions{}); len(p.Entries) != callers {
		t.Fatalf("anna got %d entries, want %d", len(p.Entries), callers)
	}
}

func TestNotifyRefusesWhatItCantCheck(t *testing.T) {
	e := setup(t)
	for name, n := range map[string]inbox.Notification{
		"unknown kind": {Recipients: []string{"anna"}, Kind: "nope", Ref: "task:1", Perm: "task.view", Scope: "project:be"},
		"no ref":       {Recipients: []string{"anna"}, Kind: "mention", Perm: "task.view", Scope: "project:be"},
		"no perm":      {Recipients: []string{"anna"}, Kind: "mention", Ref: "task:1", Scope: "project:be"},
		"no scope":     {Recipients: []string{"anna"}, Kind: "mention", Ref: "task:1", Perm: "task.view"},
	} {
		err := e.db.Tx(in("acme"), func(tx *sql.Tx) error { return e.inbox.Notify(in("acme"), tx, n) })
		if !errors.Is(err, inbox.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestUnreadWithTheSameGroupCollapse(t *testing.T) {
	e := setup(t)
	for i, kind := range []string{"assigned", "mention", "mention"} {
		e.now = e.now.Add(time.Minute)
		e.notify(in("acme"), inbox.Notification{Recipients: []string{"anna"}, Kind: kind, Ref: "task:1", Group: "task:1", Actor: []string{"olle", "bert", "olle"}[i]})
	}
	p := e.list("anna", inbox.ListOptions{})
	if len(p.Entries) != 1 || p.Unread != 1 {
		t.Fatalf("grouped %+v", p)
	}
	if g := p.Entries[0]; g.Count != 3 || g.Kind != "mention" || g.Actor != "olle" || !g.Updated.Equal(e.now) || g.Created.Equal(g.Updated) {
		t.Fatalf("group shows the latest %+v", g)
	}
	e.must(e.inbox.MarkRead(as("anna"), p.Entries[0].ID))
	e.now = e.now.Add(time.Minute)
	e.notify(in("acme"), inbox.Notification{Recipients: []string{"anna"}, Kind: "mention", Ref: "task:1", Group: "task:1"})
	if p := e.list("anna", inbox.ListOptions{}); len(p.Entries) != 2 || p.Unread != 1 || p.Entries[0].Count != 1 || p.Entries[0].Read || !p.Entries[1].Read {
		t.Fatalf("a read group stays; a new one starts %+v", p)
	}
	// Without a group key every notification stands alone.
	e.notify(in("acme"), inbox.Notification{Recipients: []string{"olle"}, Kind: "mention", Ref: "task:1"})
	e.notify(in("acme"), inbox.Notification{Recipients: []string{"olle"}, Kind: "mention", Ref: "task:1"})
	if p := e.list("olle", inbox.ListOptions{}); len(p.Entries) != 2 {
		t.Fatalf("ungrouped %+v", p)
	}
}

func TestListResolvesInOneBatchAndPages(t *testing.T) {
	e := setup(t)
	for _, ref := range []string{"task:1", "task:2", "task:gone", "doc:9", "task:3"} {
		e.now = e.now.Add(time.Second)
		e.notify(in("acme"), inbox.Notification{Recipients: []string{"anna"}, Kind: "mention", Ref: ref})
	}
	e.resolved = nil
	p := e.list("anna", inbox.ListOptions{Limit: 4})
	if len(p.Entries) != 4 || p.Next == "" || p.Unread != 5 {
		t.Fatalf("first page %+v", p)
	}
	if len(e.resolved) != 1 || len(e.resolved[0]) != 3 {
		t.Fatalf("resolver calls %v", e.resolved)
	}
	var refs []string
	for _, en := range p.Entries {
		refs = append(refs, en.Ref)
		if want := en.Ref != "task:gone" && en.Ref != "doc:9"; en.Available != want {
			t.Fatalf("%s available=%v", en.Ref, en.Available)
		}
	}
	if !slices.Equal(refs, []string{"task:3", "doc:9", "task:gone", "task:2"}) {
		t.Fatalf("newest first %v", refs)
	}
	rest := e.list("anna", inbox.ListOptions{Limit: 4, After: p.Next})
	if len(rest.Entries) != 1 || rest.Entries[0].Ref != "task:1" || rest.Next != "" {
		t.Fatalf("second page %+v", rest)
	}
	if _, err := e.inbox.List(as("anna"), inbox.ListOptions{After: "garbage"}); !errors.Is(err, inbox.ErrInvalid) {
		t.Fatalf("bad cursor %v", err)
	}
}

func TestReadState(t *testing.T) {
	e := setup(t)
	for _, ref := range []string{"task:1", "task:2", "task:3"} {
		e.notify(in("acme"), inbox.Notification{Recipients: []string{"anna", "olle"}, Kind: "mention", Ref: ref})
	}
	p := e.list("anna", inbox.ListOptions{})
	if err := e.inbox.MarkRead(as("olle"), p.Entries[0].ID); !errors.Is(err, inbox.ErrNotFound) {
		t.Fatalf("someone else's entry %v", err)
	}
	e.must(e.inbox.MarkRead(as("anna"), p.Entries[0].ID))
	if n, _ := e.inbox.Unread(as("anna")); n != 2 {
		t.Fatalf("unread %d", n)
	}
	if p := e.list("anna", inbox.ListOptions{Unread: true}); len(p.Entries) != 2 {
		t.Fatalf("unread only %+v", p)
	}
	e.must(e.inbox.MarkAllRead(as("anna")))
	if n, _ := e.inbox.Unread(as("anna")); n != 0 {
		t.Fatalf("after all read %d", n)
	}
	if n, _ := e.inbox.Unread(as("olle")); n != 3 {
		t.Fatalf("olle's untouched %d", n)
	}
	if _, err := e.inbox.Unread(in("acme")); !errors.Is(err, inbox.ErrNoUser) {
		t.Fatalf("anonymous %v", err)
	}
}

func TestPreferences(t *testing.T) {
	e := setup(t)
	prefs, err := e.inbox.Prefs(as("anna"))
	e.must(err)
	if len(prefs) != 3 || !prefs[0].On || prefs[2].ID != "watched" || prefs[2].On {
		t.Fatalf("defaults %+v", prefs)
	}
	e.must(e.inbox.SetPref(as("anna"), "mention", false))
	e.must(e.inbox.SetPref(as("anna"), "watched", true))
	if err := e.inbox.SetPref(as("anna"), "nope", true); !errors.Is(err, inbox.ErrInvalid) {
		t.Fatalf("unknown kind %v", err)
	}
	for _, kind := range []string{"mention", "watched", "assigned"} {
		e.notify(in("acme"), inbox.Notification{Recipients: []string{"anna", "olle"}, Kind: kind, Ref: "task:1"})
	}
	kinds := func(user string) []string {
		var out []string
		for _, en := range e.list(user, inbox.ListOptions{}).Entries {
			out = append(out, en.Kind)
		}
		slices.Sort(out)
		return out
	}
	if got := kinds("anna"); !slices.Equal(got, []string{"assigned", "watched"}) {
		t.Fatalf("anna %v", got)
	}
	if got := kinds("olle"); !slices.Equal(got, []string{"assigned", "mention"}) {
		t.Fatalf("olle keeps the defaults %v", got)
	}
}

func TestNotifyPublishesToTheUser(t *testing.T) {
	e := setup(t)
	e.notify(in("acme"), inbox.Notification{Recipients: []string{"anna", "bert"}, Kind: "mention", Ref: "task:1"})
	var topics []string
	rows, err := e.db.QueryContext(context.Background(), `SELECT topic || ' ' || scope || ' ' || payload FROM tegel_live_events ORDER BY seq`)
	e.must(err)
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var s string
		e.must(rows.Scan(&s))
		topics = append(topics, s)
	}
	id := e.list("anna", inbox.ListOptions{}).Entries[0].ID
	if len(topics) != 1 || topics[0] != `user:anna user:anna {"type":"inbox","id":"`+id+`"}` {
		t.Fatalf("events %v", topics)
	}
}

func TestPruneDropsOldEntries(t *testing.T) {
	e := setup(t)
	e.notify(in("acme"), inbox.Notification{Recipients: []string{"anna"}, Kind: "mention", Ref: "task:1"})
	e.now = e.now.Add(89 * 24 * time.Hour)
	e.notify(in("acme"), inbox.Notification{Recipients: []string{"anna"}, Kind: "mention", Ref: "task:2"})
	e.now = e.now.Add(2 * 24 * time.Hour)
	n, err := e.inbox.Prune(context.Background())
	e.must(err)
	if p := e.list("anna", inbox.ListOptions{}); n != 1 || len(p.Entries) != 1 || p.Entries[0].Ref != "task:2" {
		t.Fatalf("pruned %d, left %+v", n, p)
	}
}

func TestTenantIsolation(t *testing.T) {
	e := setup(t)
	tenanttest.Schema(t, e.db, "tegel_inbox", "tegel_inbox_prefs")
	who := func(ctx context.Context) context.Context {
		return auth.WithPrincipal(ctx, &auth.Principal{Subject: "anna"})
	}
	// tenanttest's tenants need the same members and grants.
	for _, ctx := range []context.Context{tenanttest.A(context.Background()), tenanttest.B(context.Background())} {
		e.must(e.az.PutRole(ctx, authz.Role{ID: "viewer", Name: "Viewer", Permissions: []string{"task.view"}}))
		e.must(e.az.AddMember(ctx, "anna"))
		e.must(e.az.Grant(ctx, "user:anna", "viewer", "project:be"))
	}
	tenanttest.Isolation(t, func(ctx context.Context) error {
		if err := e.inbox.SetPref(who(ctx), "watched", true); err != nil {
			return err
		}
		return e.db.Tx(ctx, func(tx *sql.Tx) error {
			return e.inbox.Notify(ctx, tx, inbox.Notification{Recipients: []string{"anna"}, Kind: "mention", Ref: "task:1", Perm: "task.view", Scope: "project:be", Group: "g"})
		})
	}, map[string]tenanttest.Probe{
		"entries": func(ctx context.Context) (bool, error) {
			p, err := e.inbox.List(who(ctx), inbox.ListOptions{})
			return len(p.Entries) > 0, err
		},
		"unread": func(ctx context.Context) (bool, error) {
			n, err := e.inbox.Unread(who(ctx))
			return n > 0, err
		},
		"prefs": func(ctx context.Context) (bool, error) {
			p, err := e.inbox.Prefs(who(ctx))
			return err == nil && p[2].On, err
		},
	})
}
