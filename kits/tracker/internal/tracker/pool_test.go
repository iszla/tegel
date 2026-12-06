package tracker_test

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/kits/tracker/internal/tracker"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/jobs"
	"github.com/iszla/tegel/modules/keyring"
	"github.com/iszla/tegel/tegeltest"
)

// The pool tests run more concurrent callers than the pool has
// connections. A caller that takes a second connection while it holds
// one (an open transaction, or rows it is still reading) waits for one
// of the others, who wait for it: every caller stalls until its
// deadline.
const smallPool, callers = 2, 8

// poolPeople reads through the pool like LocalPeople does.
type poolPeople struct {
	db *db.DB
	fakePeople
}

func (p poolPeople) Get(ctx context.Context, ids []string) (map[string]tracker.Person, error) {
	var one int
	if err := p.db.QueryRowContext(ctx, `SELECT 1`).Scan(&one); err != nil {
		return nil, err
	}
	return p.fakePeople.Get(ctx, ids)
}

// startSmallPool starts a world on a pool of smallPool connections, with
// people read through the pool and webhooks wired.
func startSmallPool(t *testing.T) *world {
	t.Helper()
	key, err := keyring.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_PATH="+filepath.Join(dir, "tracker.db"), "TEGEL_STORAGE_ROOT="+filepath.Join(dir, "data"),
		fmt.Sprintf("TEGEL_DB_POOL_MAX_OPEN_CONNS=%d", smallPool), "TEGEL_KEYRING_KEYS=k1="+key))
	people := func(_ *core.App, d *db.DB, _ *authz.Authz, deps *tracker.Deps) {
		deps.People = poolPeople{d, deps.People.(fakePeople)}
	}
	return newWorldOn(t, startWith(t, app, sqlite.New(app), people, withHooks(jobs.PollInterval(time.Hour))))
}

// concurrently runs fn from callers goroutines with a bounded context and
// fails on any error.
func concurrently(t *testing.T, fn func(ctx context.Context, i int) error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	errs := make(chan error, callers)
	var wg sync.WaitGroup
	for i := range callers {
		wg.Go(func() { errs <- fn(ctx, i) })
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
}

// withCtx gives ctx the tenant and principal of base.
func withCtx(ctx context.Context, base context.Context) context.Context {
	return mergedCtx{ctx, base}
}

type mergedCtx struct {
	context.Context
	values context.Context
}

func (m mergedCtx) Value(key any) any { return m.values.Value(key) }

// Comments and History check each row (references, mentions, linked
// tasks) after reading the rows, not while they hold a connection.
func TestReadingCommentsAndHistoryNeedsOneConnection(t *testing.T) {
	w := startSmallPool(t)
	task := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "Login"})
	other := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "Logout"})
	for range 3 {
		_, err := w.tr.AddComment(w.as("anna"), task.Key, tracker.NewComment{Body: "see " + other.Key + " and @[Bert](user:bert)"})
		w.must(err)
	}
	w.must(w.tr.Link(w.as("anna"), task.Key, "relates", other.Key))
	concurrently(t, func(ctx context.Context, _ int) error {
		bert := withCtx(ctx, w.as("bert"))
		list, err := w.tr.Comments(bert, task.Key)
		if err == nil && len(list) != 3 {
			err = fmt.Errorf("%d comments", len(list))
		}
		if err != nil {
			return err
		}
		_, err = w.tr.History(bert, task.Key)
		return err
	})
}
