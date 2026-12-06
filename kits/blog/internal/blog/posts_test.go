package blog

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/iszla/tegel/kits/blog/migrations"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/tenant"
	"github.com/iszla/tegel/modules/tenant/tenanttest"
	"github.com/iszla/tegel/tegeltest"
)

type testClock struct{ now time.Time }

func (c *testClock) Now() time.Time      { return c.now }
func (c *testClock) Add(d time.Duration) { c.now = c.now.Add(d) }
func body(text string) []byte {
	return []byte(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"` + text + `"}]}]}`)
}
func ctxFor(id string) context.Context { return tenant.With(context.Background(), id) }
func draft(title string, tags ...string) Draft {
	return Draft{Title: title, Body: body(title + " body"), Tags: tags}
}

func testDB(t *testing.T) *db.DB {
	t.Helper()
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_PATH="+filepath.Join(t.TempDir(), "blog.db")))
	d := sqlite.New(app)
	migrate.New(app, d, migrations.FS)
	tegeltest.Start(t, app)
	return d
}

func testPosts(t *testing.T) (*Posts, *testClock) {
	t.Helper()
	clk := &testClock{now: time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)}
	return &Posts{db: testDB(t), now: clk.Now, imagePrefix: "/blog/images/"}, clk
}

func TestSchemaIsPerTenant(t *testing.T) {
	tenanttest.Schema(t, testDB(t), "blog_posts", "blog_tags", "blog_redirects", "blog_images")
}

func TestCreateMakesUniqueSlugs(t *testing.T) {
	p, _ := testPosts(t)
	ctx := ctxFor("acme")
	a, err := p.Create(ctx, "usr_1", draft("Hello, Wörld! Åre"))
	if err != nil {
		t.Fatal(err)
	}
	if a.Slug != "hello-world-are" || a.Status != StatusDraft || a.AuthorID != "usr_1" || !strings.HasPrefix(a.ID, "pst_") {
		t.Fatalf("got %+v", a)
	}
	b, _ := p.Create(ctx, "usr_1", draft("Hello wörld åre"))
	if b.Slug != "hello-world-are-2" {
		t.Fatalf("second slug %q", b.Slug)
	}
	other, _ := p.Create(ctxFor("beta"), "usr_9", draft("Hello wörld åre"))
	if other.Slug != "hello-world-are" {
		t.Fatalf("slugs are per tenant, got %q", other.Slug)
	}
	for _, bad := range []Draft{{Title: " ", Body: body("x")}, {Title: "x", Body: []byte(`{"type":"nope"}`)}, {Title: "x", Body: body("x"), Slug: "Not A Slug"}} {
		if _, err := p.Create(ctx, "usr_1", bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: want ErrInvalid, got %v", bad, err)
		}
	}
}

func TestPublishScheduleAndFeed(t *testing.T) {
	p, clk := testPosts(t)
	ctx := ctxFor("acme")
	first, _ := p.Create(ctx, "usr_1", draft("First", "Go", "news"))
	second, _ := p.Create(ctx, "usr_1", draft("Second", "go"))
	later, _ := p.Create(ctx, "usr_1", draft("Later"))
	_, _ = p.Create(ctx, "usr_1", draft("Never")) // stays a draft

	if _, err := p.Publish(ctx, first.ID, time.Time{}); err != nil {
		t.Fatal(err)
	}
	clk.Add(time.Minute)
	pub, err := p.Publish(ctx, second.ID, time.Time{})
	if err != nil || pub.Status != StatusPublished || pub.HTML != "<p>Second body</p>" || pub.Text != "Second body" {
		t.Fatalf("publish: %v %+v", err, pub)
	}
	sched, _ := p.Publish(ctx, later.ID, clk.now.Add(time.Hour))
	if sched.State(clk.now) != "scheduled" {
		t.Fatalf("future publish is scheduled, got %s", sched.State(clk.now))
	}

	titles := func(q FeedQuery) string {
		t.Helper()
		page, err := p.Feed(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, x := range page.Posts {
			out = append(out, x.Title)
		}
		return strings.Join(out, ",")
	}
	if got := titles(FeedQuery{}); got != "Second,First" {
		t.Fatalf("feed: %s", got)
	}
	if got := titles(FeedQuery{Tag: "news"}); got != "First" {
		t.Fatalf("tag feed: %s", got)
	}
	if got := titles(FeedQuery{Query: "SECOND bo"}); got != "Second" {
		t.Fatalf("search (case-insensitive, title and text): %s", got)
	}
	if got := titles(FeedQuery{Query: "100%"}); got != "" {
		t.Fatalf("LIKE wildcards must be escaped: %s", got)
	}

	page, _ := p.Feed(ctx, FeedQuery{Limit: 1})
	if len(page.Posts) != 1 || page.Next == "" {
		t.Fatalf("paging: %+v", page)
	}
	page, _ = p.Feed(ctx, FeedQuery{Limit: 1, After: page.Next})
	if len(page.Posts) != 1 || page.Posts[0].Title != "First" {
		t.Fatalf("second page: %+v", page)
	}

	clk.Add(2 * time.Hour)
	if got := titles(FeedQuery{}); got != "Later,Second,First" {
		t.Fatalf("scheduled post appears on time: %s", got)
	}
	if tags := mustGet(ctx, t, p, first.ID).Tags; strings.Join(tags, ",") != "go,news" {
		t.Fatalf("tags normalised and sorted: %v", tags)
	}
}

func mustGet(ctx context.Context, t *testing.T, p *Posts, id string) Post {
	t.Helper()
	x, err := p.Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

func TestBySlugRedirectsAndHidesUnpublished(t *testing.T) {
	p, _ := testPosts(t)
	ctx := ctxFor("acme")
	x, _ := p.Create(ctx, "usr_1", draft("Original"))
	if _, _, err := p.BySlug(ctx, "original"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("drafts are not public: %v", err)
	}
	_, _ = p.Publish(ctx, x.ID, time.Time{})
	d := draft("Renamed")
	d.Slug = "renamed"
	if _, err := p.Update(ctx, x.ID, d, nil); err != nil {
		t.Fatal(err)
	}
	if _, to, err := p.BySlug(ctx, "original"); err != nil || to != "renamed" {
		t.Fatalf("old slug: %q %v", to, err)
	}
	got, to, err := p.BySlug(ctx, "renamed")
	if err != nil || to != "" || got.HTML != "<p>Renamed body</p>" {
		t.Fatalf("new slug: %q %v %+v", to, err, got)
	}

	// A new post may take over an old slug; the redirect gives way.
	y, _ := p.Create(ctx, "usr_1", Draft{Title: "Taken", Slug: "original", Body: body("y")})
	_, _ = p.Publish(ctx, y.ID, time.Time{})
	if got, to, err := p.BySlug(ctx, "original"); err != nil || to != "" || got.ID != y.ID {
		t.Fatalf("slug reuse: %q %v", to, err)
	}

	if _, err := p.Unpublish(ctx, x.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.BySlug(ctx, "renamed"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unpublished: %v", err)
	}
	if err := p.Delete(ctx, x.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Get(ctx, x.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted: %v", err)
	}
}

func TestDraftSlugChangesLeaveNoRedirect(t *testing.T) {
	p, _ := testPosts(t)
	ctx := ctxFor("acme")
	x, _ := p.Create(ctx, "usr_1", draft("Draft one"))
	d := draft("Draft one")
	d.Slug = "better"
	_, _ = p.Update(ctx, x.ID, d, nil)
	_, _ = p.Publish(ctx, x.ID, time.Time{})
	if _, _, err := p.BySlug(ctx, "draft-one"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a slug nobody could see needs no redirect: %v", err)
	}
}

func TestTenantsStayApart(t *testing.T) {
	p, _ := testPosts(t)
	var id string
	tenanttest.Isolation(t, func(ctx context.Context) error {
		x, err := p.Create(ctx, "usr_1", draft("Secret", "hidden"))
		if err == nil {
			_, err = p.Publish(ctx, x.ID, time.Time{})
		}
		id = x.ID
		return err
	}, map[string]tenanttest.Probe{
		"get": func(ctx context.Context) (bool, error) {
			_, err := p.Get(ctx, id)
			return err == nil, ignoreNotFound(err)
		},
		"slug": func(ctx context.Context) (bool, error) {
			_, _, err := p.BySlug(ctx, "secret")
			return err == nil, ignoreNotFound(err)
		},
		"feed": func(ctx context.Context) (bool, error) {
			pg, err := p.Feed(ctx, FeedQuery{})
			return len(pg.Posts) > 0, err
		},
		"tag": func(ctx context.Context) (bool, error) {
			pg, err := p.Feed(ctx, FeedQuery{Tag: "hidden"})
			return len(pg.Posts) > 0, err
		},
		"search": func(ctx context.Context) (bool, error) {
			pg, err := p.Feed(ctx, FeedQuery{Query: "secret"})
			return len(pg.Posts) > 0, err
		},
		"list": func(ctx context.Context) (bool, error) { ps, err := p.List(ctx, ListQuery{}); return len(ps) > 0, err },
		"update": func(ctx context.Context) (bool, error) {
			_, err := p.Update(ctx, id, draft("Secret", "hidden"), nil)
			return err == nil, ignoreNotFound(err)
		},
	})
}

// A Publish that commits between Update's start and its write must not
// leave the live post without a body.
func TestUpdateSeesAPublishThatLandsFirst(t *testing.T) {
	p, clk := testPosts(t)
	ctx := ctxFor("acme")
	post, _ := p.Create(ctx, "usr_w", draft("Racy"))
	second, _ := p.Create(ctx, "usr_w", draft("Second"))
	target := post.ID
	other := &Posts{db: p.db, now: clk.Now, imagePrefix: p.imagePrefix}
	fired := false
	p.now = func() time.Time {
		if !fired {
			fired = true
			if _, err := other.Publish(ctx, target, time.Time{}); err != nil {
				t.Fatal(err)
			}
		}
		return clk.Now()
	}
	if _, err := p.Update(ctx, post.ID, draft("Racy"), nil); err != nil {
		t.Fatal(err)
	}
	got := mustGet(ctx, t, other, post.ID)
	if got.Status != StatusPublished || !strings.Contains(got.HTML, "Racy body") {
		t.Fatalf("live post lost its body: status=%s html=%q", got.Status, got.HTML)
	}

	// The permission check sees the post as Update writes it: a writer's
	// save of a draft that went live in the meantime is refused.
	fired, target = false, second.ID
	errLive := errors.New("live")
	draftsOnly := func(cur Post) error {
		if cur.Status == StatusPublished {
			return errLive
		}
		return nil
	}
	if _, err := p.Update(ctx, second.ID, draft("Changed"), draftsOnly); !errors.Is(err, errLive) {
		t.Fatalf("check saw a stale post: %v", err)
	}
	if got := mustGet(ctx, t, other, second.ID); got.Title != "Second" {
		t.Fatalf("refused update still wrote: %q", got.Title)
	}
}

// SQLite's LOWER folds ASCII only, so search can't lean on it for "Åsa".
func TestSearchFoldsNonASCIICase(t *testing.T) {
	p, _ := testPosts(t)
	ctx := ctxFor("acme")
	post, _ := p.Create(ctx, "usr_w", Draft{Title: "Åsa på Öland", Body: body("Älgar i ÖSTRA skogen")})
	if _, err := p.Publish(ctx, post.ID, time.Time{}); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"Åsa", "åsa", "Öland", "älgar", "östra"} {
		page, err := p.Feed(ctx, FeedQuery{Query: q})
		if err != nil || len(page.Posts) != 1 {
			t.Errorf("q=%q found %d posts (%v)", q, len(page.Posts), err)
		}
	}
	upd := Draft{Title: "Ändrad", Body: body("Ny text")}
	if _, err := p.Update(ctx, post.ID, upd, nil); err != nil {
		t.Fatal(err)
	}
	for q, want := range map[string]int{"ändrad": 1, "ny text": 1, "åsa": 0} {
		if page, _ := p.Feed(ctx, FeedQuery{Query: q}); len(page.Posts) != want {
			t.Errorf("after update q=%q found %d posts, want %d", q, len(page.Posts), want)
		}
	}
}

func ignoreNotFound(err error) error {
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}
