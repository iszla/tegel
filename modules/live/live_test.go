package live_test

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/live"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/telemetry"
	"github.com/iszla/tegel/modules/tenant"
	"github.com/iszla/tegel/tegeltest"
)

// bearer authenticates "Bearer <user>" (test only).
type bearer struct{}

func (bearer) Scheme() auth.Scheme {
	return auth.Scheme{Name: "test", Type: "http", HTTPScheme: "bearer", Challenge: "Bearer"}
}

func (bearer) Authenticate(r *http.Request) (*auth.Principal, error) {
	user, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return nil, nil
	}
	// "guest-<id>@<tenant>/<resource>": a guest (ADR-0029).
	if g, ok := strings.CutPrefix(user, "guest-"); ok {
		id, rest, _ := strings.Cut(g, "@")
		t, res, _ := strings.Cut(rest, "/")
		return &auth.Principal{Subject: "guest:" + id, Guest: &auth.Guest{Tenant: t, Resource: res}}, nil
	}
	if id, ok := strings.CutPrefix(user, "app-"); ok {
		return &auth.Principal{Subject: id, Attrs: map[string]string{authz.SubjectAttr: "app:" + id}}, nil
	}
	return &auth.Principal{Subject: user}, nil
}

func allowAll(context.Context, string) (bool, error) { return true, nil }

func tenantFromHeader(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id := r.Header.Get("X-Tenant"); id != "" {
			r = r.WithContext(tenant.With(r.Context(), id))
		}
		next.ServeHTTP(w, r)
	})
}

type env struct {
	t      *testing.T
	client *http.Client
	srv    *tegeltest.Server
	db     *db.DB
	az     *authz.Authz
	live   *live.Live
	// signedOut has the users who may no longer listen.
	signedOut sync.Map
}

func in(id string) context.Context { return tenant.With(context.Background(), id) }

func setup(t *testing.T, extraEnv ...string) *env {
	t.Helper()
	return setupOn(t, sqliteDB(t), nil, extraEnv...)
}

func sqliteDB(t *testing.T) func(*core.App) *db.DB {
	return func(app *core.App) *db.DB { return sqlite.New(app, sqlite.WithPath(t.TempDir()+"/live.db")) }
}

// setupOn builds the app on a database; before adds modules first.
func setupOn(t *testing.T, open func(*core.App) *db.DB, before func(*core.App), extraEnv ...string) *env {
	t.Helper()
	vars := append([]string{
		"TEGEL_LIVE_POLL=10ms",
		"TEGEL_LIVE_HEARTBEAT=50ms",
		"TEGEL_SERVER_WRITE_TIMEOUT=300ms",
	}, extraEnv...)
	app := tegeltest.New(t, tegeltest.WithEnv(vars...))
	if before != nil {
		before(app)
	}
	app.Use(tenantFromHeader)
	d := open(app)
	e := &env{t: t, db: d}
	auth.New(app, bearer{}).CheckSubjects(func(_ context.Context, p *auth.Principal) error {
		if _, out := e.signedOut.Load(p.Subject); out {
			return auth.ErrInvalidCredentials
		}
		return nil
	})
	migrate.New(app, d, migrate.MustMerge(authz.Migrations, live.Migrations))
	az := authz.New(app, d)
	l := live.New(app, d, live.Grants(az))
	// Boards are open to anyone, their events checked with task.view.
	l.Topics(live.Family{Prefix: "board:", ViewPermission: "task.view"})
	// Retros admit their guests; members may open any.
	l.Topics(live.Family{Prefix: "retro:", Guests: true, Check: func(ctx context.Context, topic string) (bool, error) {
		p, _ := auth.From(ctx)
		return !p.IsGuest() || p.GuestOf(tenant.From(ctx), topic), nil
	}})
	az.OnChange(l.Invalidate)
	e.srv, e.az, e.live = tegeltest.Start(t, app), az, l
	// Its own transport, closed before the server stops: connections it
	// dialled but never used would hold graceful shutdown for 5s.
	tr := &http.Transport{}
	e.client = &http.Client{Transport: tr}
	t.Cleanup(tr.CloseIdleConnections)
	ctx := in("acme")
	e.must(az.PutRole(ctx, authz.Role{ID: "viewer", Name: "Viewer", Permissions: []string{"task.view"}}))
	for _, u := range []string{"anna", "bert"} {
		e.must(az.AddMember(ctx, u))
	}
	e.must(az.Grant(ctx, "user:anna", "viewer", "project:a"))
	return e
}

func (e *env) must(err error) {
	e.t.Helper()
	if err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) publish(tenantID, topic, scope, typ, id string) {
	e.t.Helper()
	ctx := in(tenantID)
	e.must(e.db.Tx(ctx, func(tx *sql.Tx) error {
		_, err := e.live.Publish(ctx, tx, topic, scope, live.Event{Type: typ, ID: id, Version: 1})
		return err
	}))
}

type message struct {
	ID    string
	Event string
	Data  map[string]any
}

type stream struct {
	status   int
	messages chan message
	pings    chan struct{}
	done     chan struct{}
	cancel   context.CancelFunc
}

func (e *env) open(tenantID, user, query string, header ...string) *stream {
	e.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, e.srv.URL+"/live?"+query, nil)
	if user != "" {
		req.Header.Set("Authorization", "Bearer "+user)
	}
	req.Header.Set("X-Tenant", tenantID)
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	res, err := e.client.Do(req) //nolint:bodyclose // the reader goroutine closes it
	if err != nil {
		cancel()
		e.t.Fatal(err)
	}
	s := &stream{status: res.StatusCode, messages: make(chan message, 100), pings: make(chan struct{}, 100), done: make(chan struct{}), cancel: cancel}
	e.t.Cleanup(func() { cancel(); <-s.done })
	go func() {
		defer close(s.done)
		defer func() { _ = res.Body.Close() }()
		if res.StatusCode != http.StatusOK {
			return
		}
		sc := bufio.NewScanner(res.Body)
		var m message
		for sc.Scan() {
			line := sc.Text()
			switch {
			case line == "":
				if m.ID != "" || m.Event != "" || m.Data != nil {
					s.messages <- m
				}
				m = message{}
			case strings.HasPrefix(line, ":"):
				select {
				case s.pings <- struct{}{}:
				default:
				}
			case strings.HasPrefix(line, "id: "):
				m.ID = strings.TrimPrefix(line, "id: ")
			case strings.HasPrefix(line, "event: "):
				m.Event = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				_ = json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &m.Data)
			}
		}
	}()
	return s
}

// next returns the next event other than "ready", or fails after a second.
func (s *stream) next(t *testing.T) message {
	t.Helper()
	for {
		select {
		case m := <-s.messages:
			if m.Event == "ready" {
				continue
			}
			return m
		case <-time.After(time.Second):
			t.Fatal("no event")
		}
	}
}

// ready waits for the stream's first message and returns its id (the
// sequence it starts after).
func (s *stream) ready(t *testing.T) string {
	t.Helper()
	select {
	case m := <-s.messages:
		if m.Event != "ready" {
			t.Fatalf("first message %+v", m)
		}
		return m.ID
	case <-time.After(time.Second):
		t.Fatal("not ready")
	}
	return ""
}

// quiet fails if an event other than "ready" arrives within 150ms.
func (s *stream) quiet(t *testing.T) {
	t.Helper()
	deadline := time.After(150 * time.Millisecond)
	for {
		select {
		case m := <-s.messages:
			if m.Event != "ready" {
				t.Fatalf("unexpected %+v", m)
			}
		case <-deadline:
			return
		}
	}
}

// Streams are served only by `serve`; CLI commands that start hooks can
// publish but don't poll.
func TestPollsOnlyWhenServing(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithCoreOptions(core.WithArgs([]string{"oneoff"})))
	d := sqlite.New(app, sqlite.WithPath(t.TempDir()+"/live.db"))
	migrate.New(app, d, migrate.MustMerge(authz.Migrations, live.Migrations))
	l := live.New(app, d, live.Grants(authz.New(app, d)))
	app.Command(core.Command{Name: "oneoff", WithHooks: true, Run: func(context.Context, []string) error {
		if live.Polling(l) {
			return errors.New("live polls during a CLI command")
		}
		return nil
	}})
	if err := app.RunContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	if e := setup(t); !live.Polling(e.live) {
		t.Fatal("live does not poll when serving")
	}
}

func TestDeliversSubscribedTopicsInScope(t *testing.T) {
	e := setup(t)
	s := e.open("acme", "anna", "topics=board:1")
	s.ready(t)
	e.publish("acme", "board:2", "project:a", "task.updated", "t0") // another topic
	e.publish("acme", "board:1", "project:b", "task.updated", "t1") // a project anna can't see
	e.publish("acme", "board:1", "project:a", "task.updated", "t2")
	m := s.next(t)
	if m.Data["id"] != "t2" || m.Data["type"] != "task.updated" || m.Data["topic"] != "board:1" || m.Data["version"] != 1.0 || m.ID == "" {
		t.Fatalf("%+v", m)
	}
	if _, ok := m.Data["scope"]; ok {
		t.Fatal("scope sent to the client")
	}
	s.quiet(t)
}

func TestGrantsApplyWithoutReconnect(t *testing.T) {
	e := setup(t)
	s := e.open("acme", "anna", "topics=board:1")
	s.ready(t)
	e.must(e.az.Grant(in("acme"), "user:anna", "viewer", "project:b"))
	e.publish("acme", "board:1", "project:b", "task.updated", "t1")
	if m := s.next(t); m.Data["id"] != "t1" {
		t.Fatalf("%+v", m)
	}
	e.must(e.az.Revoke(in("acme"), "user:anna", "viewer", "project:b"))
	e.publish("acme", "board:1", "project:b", "task.updated", "t2")
	s.quiet(t)
}

func TestUserEventsReachOnlyThatUser(t *testing.T) {
	e := setup(t)
	anna := e.open("acme", "anna", "topics=user:anna")
	anna.ready(t)
	if s := e.open("acme", "bert", "topics=user:anna"); s.status != http.StatusForbidden {
		t.Fatalf("bert on anna's topic: %d", s.status)
	}
	// Even on a topic bert may read, a user-scoped event reaches only its user.
	bert := e.open("acme", "bert", "topics=board:1")
	bert.ready(t)
	e.publish("acme", "user:anna", "user:anna", "inbox.new", "n1")
	e.publish("acme", "board:1", "user:anna", "odd", "n2")
	if m := anna.next(t); m.Data["id"] != "n1" {
		t.Fatalf("%+v", m)
	}
	bert.quiet(t)
}

func TestTenantsStayApart(t *testing.T) {
	e := setup(t)
	e.must(e.az.AddMember(in("globex"), "anna"))
	e.must(e.az.PutRole(in("globex"), authz.Role{ID: "viewer", Name: "Viewer", Permissions: []string{"task.view"}}))
	e.must(e.az.Grant(in("globex"), "user:anna", "viewer", "project:a"))
	s := e.open("acme", "anna", "topics=board:1")
	s.ready(t)
	e.publish("globex", "board:1", "project:a", "task.updated", "g1")
	s.quiet(t)
}

func TestRolledBackChangesPublishNothing(t *testing.T) {
	e := setup(t)
	s := e.open("acme", "anna", "topics=board:1")
	s.ready(t)
	ctx := in("acme")
	errBoom := errors.New("boom")
	err := e.db.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := e.live.Publish(ctx, tx, "board:1", "project:a", live.Event{Type: "x", ID: "rolled"}); err != nil {
			return err
		}
		return errBoom
	})
	if !errors.Is(err, errBoom) {
		t.Fatal(err)
	}
	e.publish("acme", "board:1", "project:a", "x", "kept")
	if m := s.next(t); m.Data["id"] != "kept" {
		t.Fatalf("%+v", m)
	}
}

func TestResumeReplaysMissedEvents(t *testing.T) {
	e := setup(t)
	s := e.open("acme", "anna", "topics=board:1")
	last := s.ready(t)
	s.cancel()
	e.publish("acme", "board:1", "project:a", "x", "m1")
	e.publish("acme", "board:1", "project:b", "x", "hidden")
	e.publish("acme", "board:1", "project:a", "x", "m2")
	r := e.open("acme", "anna", "topics=board:1", "Last-Event-ID", last)
	if m := r.next(t); m.Data["id"] != "m1" {
		t.Fatalf("%+v", m)
	}
	if m := r.next(t); m.Data["id"] != "m2" {
		t.Fatalf("%+v", m)
	}
	r.quiet(t)
	seq, err := e.live.Seq(in("acme"))
	e.must(err)
	if seq != 3 {
		t.Fatalf("seq %d", seq)
	}
}

func TestResyncWhenEventsAreGone(t *testing.T) {
	e := setup(t, "TEGEL_LIVE_WINDOW=1ms")
	e.publish("acme", "board:1", "project:a", "x", "old")
	time.Sleep(5 * time.Millisecond)
	e.must(e.live.Prune(context.Background()))
	e.publish("acme", "board:1", "project:a", "x", "new")
	s := e.open("acme", "anna", "topics=board:1", "Last-Event-ID", "0")
	if m := s.next(t); m.Event != "resync" {
		t.Fatalf("%+v", m)
	}
	if s := e.open("acme", "anna", "topics=board:1&since=99"); s.next(t).Event != "resync" {
		t.Fatal("a sequence from the future must resync")
	}
}

// A slow database while a tenant's first stream attaches doesn't hold up
// the other tenants' streams: their fan-out and disconnects share a lock.
func TestAttachDoesNotQueryUnderTheLock(t *testing.T) {
	e := setup(t)
	pool := e.db.SQL()
	pool.SetMaxOpenConns(1)
	conn, err := pool.Conn(context.Background()) // the only connection: queries wait
	e.must(err)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	attached := make(chan error, 1)
	go func() {
		_, detach, err := live.Attach(ctx, e.live, "newco", "anna")
		if err == nil {
			detach()
		}
		attached <- err
	}()
	time.Sleep(50 * time.Millisecond) // attach waits for a connection
	invalidated := make(chan struct{})
	go func() {
		e.live.Invalidate(context.Background(), "acme", nil)
		close(invalidated)
	}()
	select {
	case <-invalidated:
	case <-time.After(500 * time.Millisecond):
		t.Error("Invalidate waited for another tenant's attach query")
	}
	e.must(conn.Close())
	if err := <-attached; err != nil {
		t.Fatal(err)
	}
	<-invalidated
}

// A view's Seq can be ahead of a busy hub by up to one poll. Connecting
// with it is no reason to resync: the stream just skips what the view
// already covers.
func TestSinceAheadOfTheHubByAPollDoesNotResync(t *testing.T) {
	e := setup(t, "TEGEL_LIVE_POLL=500ms")
	e.open("acme", "anna", "topics=board:1").ready(t) // the tenant's hub
	e.publish("acme", "board:1", "project:a", "x", "seen")
	seq, err := e.live.Seq(in("acme")) // as a view returns it
	e.must(err)
	s := e.open("acme", "anna", "topics=board:1&since="+strconv.FormatInt(seq, 10))
	if id := s.ready(t); id != strconv.FormatInt(seq, 10) {
		t.Errorf("ready id %s, want %d", id, seq)
	}
	e.publish("acme", "board:1", "project:a", "x", "new")
	if m := s.next(t); m.Event != "" || m.Data["id"] != "new" {
		t.Fatalf("%+v", m)
	}
}

func TestStreamsOutliveTheWriteTimeout(t *testing.T) {
	e := setup(t)
	s := e.open("acme", "anna", "topics=board:1")
	s.ready(t)
	time.Sleep(500 * time.Millisecond) // past TEGEL_SERVER_WRITE_TIMEOUT
	e.publish("acme", "board:1", "project:a", "x", "late")
	if m := s.next(t); m.Data["id"] != "late" {
		t.Fatalf("%+v", m)
	}
	select {
	case <-s.pings:
	case <-time.After(time.Second):
		t.Fatal("no heartbeat")
	}
}

// On HTTP/2 a write deadline that passes resets the stream, also when
// nothing is being written: a stream may be quiet for longer than
// write_timeout.
func TestQuietStreamsOutliveTheWriteTimeoutOnHTTP2(t *testing.T) {
	e := setup(t, "TEGEL_LIVE_WRITE_TIMEOUT=100ms", "TEGEL_LIVE_HEARTBEAT=10s")
	tr := &http.Transport{Protocols: new(http.Protocols)}
	tr.Protocols.SetUnencryptedHTTP2(true)
	e.client = &http.Client{Transport: tr}
	t.Cleanup(tr.CloseIdleConnections)
	s := e.open("acme", "anna", "topics=board:1")
	s.ready(t)
	time.Sleep(400 * time.Millisecond)
	e.publish("acme", "board:1", "project:a", "x", "late")
	if m := s.next(t); m.Data["id"] != "late" {
		t.Fatalf("%+v", m)
	}
}

func TestSignOutEndsTheStream(t *testing.T) {
	e := setup(t, "TEGEL_LIVE_RECHECK=20ms")
	anna := e.open("acme", "anna", "topics=board:1")
	anna.ready(t)
	bert := e.open("acme", "bert", "topics=board:1")
	bert.ready(t)
	e.signedOut.Store("anna", true)
	select {
	case <-anna.done:
	case <-time.After(2 * time.Second):
		t.Fatal("anna still listens")
	}
	e.publish("acme", "board:1", "", "x", "after")
	if m := bert.next(t); m.Data["id"] != "after" {
		t.Fatalf("%+v", m)
	}
}

func TestStreamsEndAfterTheirLifetime(t *testing.T) {
	e := setup(t, "TEGEL_LIVE_MAX_STREAM=200ms")
	s := e.open("acme", "anna", "topics=board:1")
	s.ready(t)
	select {
	case <-s.done:
	case <-time.After(2 * time.Second):
		t.Fatal("stream still open")
	}
}

// A client that stops reading can't pin its stream: once the socket's
// buffers are full a write times out and the stream ends, freeing the
// user's slot.
func TestStalledClientDoesNotPinTheStream(t *testing.T) {
	e := setup(t, "TEGEL_LIVE_MAX_STREAMS_PER_USER=1", "TEGEL_LIVE_MAX_STREAM=300ms", "TEGEL_LIVE_WRITE_TIMEOUT=200ms")
	conn, err := net.Dial("tcp", strings.TrimPrefix(e.srv.URL, "http://"))
	e.must(err)
	t.Cleanup(func() { _ = conn.Close() })
	_, err = conn.Write([]byte("GET /live?topics=user:anna HTTP/1.1\r\nHost: test\r\nAuthorization: Bearer anna\r\nX-Tenant: acme\r\n\r\n"))
	e.must(err)
	time.Sleep(50 * time.Millisecond) // attached
	big := strings.Repeat("x", 64<<10)
	for range 300 { // ~20 MB, far more than the socket buffers hold
		e.publish("acme", "user:anna", "", "x", big)
	}
	time.Sleep(time.Second)
	if s := e.open("acme", "anna", "topics=board:1"); s.status != http.StatusOK {
		t.Fatalf("the stalled stream still holds the user's slot: %d", s.status)
	}
}

func TestRefusals(t *testing.T) {
	e := setup(t, "TEGEL_LIVE_MAX_STREAMS_PER_USER=1")
	if s := e.open("acme", "", "topics=board:1"); s.status != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", s.status)
	}
	if s := e.open("", "anna", "topics=board:1"); s.status != http.StatusNotFound {
		t.Fatalf("no tenant: %d", s.status)
	}
	if s := e.open("globex", "anna", "topics=board:1"); s.status != http.StatusForbidden {
		t.Fatalf("not a member of the tenant: %d", s.status)
	}
	if s := e.open("acme", "anna", "topics=secret:1"); s.status != http.StatusForbidden {
		t.Fatalf("no allowed topic: %d", s.status)
	}
	if s := e.open("acme", "anna", "topics="); s.status != http.StatusBadRequest {
		t.Fatalf("no topics: %d", s.status)
	}
	first := e.open("acme", "anna", "topics=board:1")
	first.ready(t)
	if s := e.open("acme", "anna", "topics=board:1"); s.status != http.StatusTooManyRequests {
		t.Fatalf("second stream: %d", s.status)
	}
	first.cancel()
	<-first.done
	time.Sleep(50 * time.Millisecond)
	if s := e.open("acme", "anna", "topics=board:1"); s.status != http.StatusOK {
		t.Fatalf("after the first closed: %d", s.status)
	}
}

func TestDroppedTopicsDontFailTheStream(t *testing.T) {
	e := setup(t)
	s := e.open("acme", "anna", "topics=board:1,secret:2,user:bert")
	s.ready(t)
	e.publish("acme", "secret:2", "", "x", "s")
	e.publish("acme", "board:1", "", "x", "b")
	if m := s.next(t); m.Data["id"] != "b" {
		t.Fatalf("%+v", m)
	}
}

func TestShutdownEndsStreams(t *testing.T) {
	e := setup(t)
	s := e.open("acme", "anna", "topics=board:1")
	s.ready(t)
	started := time.Now()
	e.must(e.srv.App.Stop(context.Background()))
	if d := time.Since(started); d > 2*time.Second {
		t.Fatalf("Stop took %v", d)
	}
	<-s.done
}

// Telemetry wraps the response writer; the stream must still clear its
// write deadline through it.
func TestStreamsWorkWithTelemetry(t *testing.T) {
	e := setupOn(t, sqliteDB(t), func(app *core.App) { telemetry.New(app) }, "TEGEL_TELEMETRY_GLOBAL=false")
	s := e.open("acme", "anna", "topics=board:1")
	s.ready(t)
	time.Sleep(500 * time.Millisecond) // past TEGEL_SERVER_WRITE_TIMEOUT
	e.publish("acme", "board:1", "project:a", "x", "traced")
	if m := s.next(t); m.Data["id"] != "traced" {
		t.Fatalf("%+v", m)
	}
}

// Each family checks its events with its own permission.
func TestFamiliesHaveTheirOwnPermission(t *testing.T) {
	e := setup(t)
	e.live.Topics(live.Family{Prefix: "doc:", ViewPermission: "doc.view"}, live.Family{Prefix: "news"})
	s := e.open("acme", "anna", "topics=doc:1,news,board:1")
	s.ready(t)
	e.publish("acme", "doc:1", "project:a", "x", "doc") // anna has task.view on project:a, not doc.view
	e.publish("acme", "news", "project:a", "x", "news") // no permission: scoped events never go out
	e.publish("acme", "news", "", "x", "all")
	if m := s.next(t); m.Data["id"] != "all" {
		t.Fatalf("%+v", m)
	}
	s.quiet(t)
}

func TestGuestsGetTheirOwnResourceOnly(t *testing.T) {
	e := setup(t)
	viktor := "guest-v@acme/retro:7"
	s := e.open("acme", viktor, "topics=retro:7,user:guest:v")
	if s.status != http.StatusOK {
		t.Fatalf("guest on its retro: %d", s.status)
	}
	s.ready(t)
	e.publish("acme", "retro:7", "", "card.added", "c1")
	e.publish("acme", "retro:7", "project:a", "secret", "x") // scopes other than "" and its own user: never
	e.publish("acme", "user:guest:v", "user:guest:v", "note.saved", "n1")
	e.publish("acme", "user:anna", "user:anna", "note.saved", "n2")
	e.publish("acme", "retro:8", "", "card.added", "c2")
	for _, want := range []string{"c1", "n1"} {
		if m := s.next(t); m.Data["id"] != want {
			t.Fatalf("got %v, want %s", m.Data, want)
		}
	}
	s.quiet(t)

	for name, c := range map[string]struct{ tenant, query string }{
		"another retro":           {"acme", "topics=retro:8"},
		"a family without guests": {"acme", "topics=board:1"},
		"another user's topic":    {"acme", "topics=user:anna"},
		"another tenant":          {"globex", "topics=retro:7"},
	} {
		if s := e.open(c.tenant, viktor, c.query); s.status != http.StatusForbidden {
			t.Errorf("%s: %d", name, s.status)
		}
	}
	// Members still open the family.
	if s := e.open("acme", "anna", "topics=retro:7"); s.status != http.StatusOK {
		t.Fatalf("member: %d", s.status)
	}
}

func TestFamiliesForGuestsNeedACheck(t *testing.T) {
	app := tegeltest.New(t)
	d := sqlite.New(app, sqlite.WithPath(t.TempDir()+"/live.db"))
	auth.New(app, bearer{})
	l := live.New(app, d, live.Grants(authz.New(app, d)))
	l.Topics(live.Family{Prefix: "retro:", Guests: true})
	if err := app.Err(); err == nil || !strings.Contains(err.Error(), "retro:") {
		t.Fatalf("want a config error naming the family, got %v", err)
	}
}
