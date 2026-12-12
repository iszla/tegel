package blog_test

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iszla/tegel/kits/blog/internal/blog"
	"github.com/iszla/tegel/kits/blog/migrations"
	"github.com/iszla/tegel/kits/blog/views"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/images"
	"github.com/iszla/tegel/modules/jobs"
	"github.com/iszla/tegel/modules/keyring"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/openapi"
	"github.com/iszla/tegel/modules/ssr"
	"github.com/iszla/tegel/modules/storage"
	"github.com/iszla/tegel/modules/tenant"
	"github.com/iszla/tegel/tegeltest"
)

const testKey = "dGVnZWwgdGVzdCBrZXksIG5vdCBmb3IgcHJvZCB1c2U"

// headerAuthors reads "X-Test-User: <id>:<writer|editor>" (test only).
type headerAuthors struct{}

type userKey struct{}

func (headerAuthors) Current(ctx context.Context) (blog.Author, blog.Role, bool) {
	v, _ := ctx.Value(userKey{}).(string)
	id, role, ok := strings.Cut(v, ":")
	switch {
	case !ok:
		return blog.Author{}, blog.NoRole, false
	case role == "editor":
		return blog.Author{ID: id, Name: "Ed " + id}, blog.Editor, true
	case role == "writer":
		return blog.Author{ID: id, Name: "Wri " + id}, blog.Writer, true
	}
	return blog.Author{ID: id}, blog.NoRole, true // signed in, no blog role
}

func (headerAuthors) Get(_ context.Context, ids []string) (map[string]blog.Author, error) {
	out := map[string]blog.Author{}
	for _, id := range ids {
		out[id] = blog.Author{ID: id, Name: "Name of " + id}
	}
	return out, nil
}

type client struct {
	t   *testing.T
	srv *tegeltest.Server
}

func (c client) do(method, path, user string, body any) tegeltest.Response {
	c.t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req := c.srv.NewRequest(method, path, r)
	req.Header.Set("Content-Type", "application/json")
	if user != "" {
		req.Header.Set("X-Test-User", user)
	}
	return c.srv.Do(req)
}

func start(t *testing.T, env ...string) client { return startSignIn(t, "", env...) }

func startSignIn(t *testing.T, signInURL string, env ...string) client {
	t.Helper()
	app := tegeltest.New(t, tegeltest.WithEnv(append([]string{
		"TEGEL_DB_PATH=" + filepath.Join(t.TempDir(), "blog.db"),
		"TEGEL_STORAGE_ROOT=" + t.TempDir(),
		"TEGEL_KEYRING_KEYS=test=" + testKey,
		"TEGEL_SSR_COOKIE_SECURE=false",
	}, env...)...))
	d := sqlite.New(app)
	migrate.New(app, d, migrations.FS)
	app.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey{}, r.Header.Get("X-Test-User"))))
		})
	})
	blog.New(app, blog.Deps{
		DB: d, API: openapi.New(app), Pages: ssr.New(app, views.FS), Images: images.New(app), Storage: storage.New(app),
		Jobs: jobs.New(app), Keys: keyring.New(app), Tenants: tenant.New(app), Authors: headerAuthors{}, SignInURL: signInURL,
	})
	return client{t: t, srv: tegeltest.Start(t, app)}
}

func doc(text string) map[string]any {
	return map[string]any{"type": "doc", "content": []any{map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": text}}}}}
}

func decode[T any](t *testing.T, r tegeltest.Response) T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(r.Body), &v); err != nil {
		t.Fatalf("%d %s: %v", r.Status, r.Body, err)
	}
	return v
}

func TestWriteReviewPublishRead(t *testing.T) {
	c := start(t)
	r := c.do(http.MethodPost, "/api/blog/posts", "usr_w:writer", blog.DraftDTO{Title: "Hello <World>", Summary: "A first post", Body: doc("Body text here"), Tags: []string{"News"}})
	if r.Status != http.StatusOK {
		t.Fatalf("create: %d %s", r.Status, r.Body)
	}
	p := decode[blog.PostDTO](t, r)
	if p.Slug != "hello-world" || p.State != "draft" || p.AuthorName != "Name of usr_w" {
		t.Fatalf("created %+v", p)
	}
	if r := c.srv.Get("/blog/hello-world"); r.Status != http.StatusNotFound {
		t.Fatalf("draft is public: %d", r.Status)
	}
	if r := c.do(http.MethodPost, "/api/blog/posts/"+p.ID+"/publish", "usr_w:writer", map[string]any{}); r.Status != http.StatusForbidden {
		t.Fatalf("writer published: %d", r.Status)
	}
	if r := c.do(http.MethodGet, "/api/blog/posts/"+p.ID, "usr_x:writer", nil); r.Status != http.StatusNotFound {
		t.Fatalf("another writer sees the draft: %d", r.Status)
	}
	if r := c.do(http.MethodGet, "/api/blog/posts", "", nil); r.Status != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", r.Status)
	}

	pv := decode[struct{ URL string }](t, c.do(http.MethodPost, "/api/blog/posts/"+p.ID+"/preview", "usr_w:writer", nil))
	if r := c.srv.Get(pv.URL); r.Status != http.StatusOK || !strings.Contains(r.Body, "Body text here") || !strings.Contains(r.Body, "Preview") {
		t.Fatalf("preview: %d %s", r.Status, r.Body)
	}
	if r := c.srv.Get("/blog/preview/" + p.ID + "?t=forged"); r.Status != http.StatusNotFound {
		t.Fatalf("forged preview: %d", r.Status)
	}

	if r := c.do(http.MethodPost, "/api/blog/posts/"+p.ID+"/publish", "usr_e:editor", map[string]any{}); r.Status != http.StatusOK {
		t.Fatalf("publish: %d %s", r.Status, r.Body)
	}
	if r := c.do(http.MethodPut, "/api/blog/posts/"+p.ID, "usr_w:writer", blog.DraftDTO{Title: "x", Body: doc("x")}); r.Status != http.StatusForbidden {
		t.Fatalf("writer edits a live post: %d", r.Status)
	}

	page := c.srv.Get("/blog/hello-world")
	for _, want := range []string{"<h1>Hello &lt;World&gt;</h1>", "<p>Body text here</p>", "Name of usr_w", `href="/blog/tags/news"`, `content="A first post"`} {
		if !strings.Contains(page.Body, want) {
			t.Errorf("post page lacks %s:\n%s", want, page.Body)
		}
	}
	for path, want := range map[string]string{"/blog": "Hello &lt;World&gt;", "/blog/tags/news": "#news", "/blog?q=body+TEXT": "Hello", "/blog?q=nothing": "No posts yet"} {
		if r := c.srv.Get(path); r.Status != http.StatusOK || !strings.Contains(r.Body, want) {
			t.Errorf("%s: %d lacks %q", path, r.Status, want)
		}
	}

	rss := c.srv.Get("/blog/rss.xml")
	var feed struct {
		Channel struct {
			Items []struct {
				Title       string `xml:"title"`
				Link        string `xml:"link"`
				Description string `xml:"description"`
			} `xml:"item"`
		} `xml:"channel"`
	}
	if err := xml.Unmarshal([]byte(rss.Body), &feed); err != nil || len(feed.Channel.Items) != 1 {
		t.Fatalf("rss: %v %s", err, rss.Body)
	}
	if it := feed.Channel.Items[0]; it.Title != "Hello <World>" || !strings.HasSuffix(it.Link, "/blog/hello-world") || !strings.HasPrefix(it.Link, "http") || it.Description != "<p>Body text here</p>" {
		t.Fatalf("rss item %+v", it)
	}
	if !strings.HasPrefix(rss.Header.Get("Content-Type"), "application/rss+xml") {
		t.Fatalf("rss type %s", rss.Header.Get("Content-Type"))
	}

	r = c.do(http.MethodPut, "/api/blog/posts/"+p.ID, "usr_e:editor", blog.DraftDTO{Title: "Hello again", Slug: "hello-again", Body: doc("Edited")})
	if r.Status != http.StatusOK {
		t.Fatalf("rename: %d %s", r.Status, r.Body)
	}
	req := c.srv.NewRequest(http.MethodGet, "/blog/hello-world", nil)
	c.srv.Client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if r := c.srv.Do(req); r.Status != http.StatusMovedPermanently || r.Header.Get("Location") != "/blog/hello-again" {
		t.Fatalf("old slug: %d %s", r.Status, r.Header.Get("Location"))
	}
}

// Signed in without a blog role is 403 with what's missing, not 401: the
// editor would show the sign-in form again with no word of why.
func TestSignedInWithoutRoleIsForbidden(t *testing.T) {
	c := start(t)
	r := c.do(http.MethodGet, "/api/blog/me", "usr_n:none", nil)
	if r.Status != http.StatusForbidden || !strings.Contains(r.Body, "blog-writer") {
		t.Fatalf("no role: %d %s", r.Status, r.Body)
	}
}

// Without base_url the feed's links come from the request's Host, so no
// shared cache may keep it for other readers; with base_url they may.
func TestFeedFromRequestHostIsNotSharedCached(t *testing.T) {
	for _, c := range []struct {
		env, origin, cache string
	}{
		{"", "http://evil.example/", "private, max-age=300"},
		{"TEGEL_BLOG_BASE_URL=https://blog.example", "https://blog.example/", "public, max-age=300"},
	} {
		cl := start(t, c.env)
		p := decode[blog.PostDTO](t, cl.do(http.MethodPost, "/api/blog/posts", "usr_e:editor", blog.DraftDTO{Title: "Hi", Body: doc("x")}))
		cl.do(http.MethodPost, "/api/blog/posts/"+p.ID+"/publish", "usr_e:editor", map[string]any{})
		req := cl.srv.NewRequest(http.MethodGet, "/blog/rss.xml", nil)
		req.Host = "evil.example"
		r := cl.srv.Do(req)
		if got := r.Header.Get("Cache-Control"); got != c.cache || !strings.Contains(r.Body, "<link>"+c.origin) {
			t.Errorf("%q: Cache-Control %q, body %s", c.env, got, r.Body)
		}
	}
}

func TestUploadAndUseAnImage(t *testing.T) {
	c := start(t)
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "cat.png")
	_, _ = fw.Write(pngBytes(t))
	_ = mw.Close()
	upload := func(user string) tegeltest.Response {
		req := c.srv.NewRequest(http.MethodPost, "/api/blog/images", bytes.NewReader(buf.Bytes()))
		req.Header.Set("Content-Type", mw.FormDataContentType())
		if user != "" {
			req.Header.Set("X-Test-User", user)
		}
		return c.srv.Do(req)
	}
	if r := upload(""); r.Status != http.StatusUnauthorized {
		t.Fatalf("anonymous upload: %d", r.Status)
	}
	r := upload("usr_w:writer")
	if r.Status != http.StatusCreated {
		t.Fatalf("upload: %d %s", r.Status, r.Body)
	}
	img := decode[blog.ImageDTO](t, r)
	if g := c.srv.Get(img.URL); g.Status != http.StatusOK || g.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("serve %s: %d %s", img.URL, g.Status, g.Header.Get("Content-Type"))
	}
	body := map[string]any{"type": "doc", "content": []any{map[string]any{"type": "image", "attrs": map[string]any{"src": img.URL, "alt": "cat"}}}}
	p := decode[blog.PostDTO](t, c.do(http.MethodPost, "/api/blog/posts", "usr_e:editor", blog.DraftDTO{Title: "Cat", Body: body}))
	c.do(http.MethodPost, "/api/blog/posts/"+p.ID+"/publish", "usr_e:editor", map[string]any{})
	if page := c.srv.Get("/blog/cat"); !strings.Contains(page.Body, `<img src="`+img.URL+`" alt="cat"`) {
		t.Fatalf("image missing:\n%s", page.Body)
	}
}

func pngBytes(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 40, 30))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// The editor asks, before anyone is signed in, whether to show a password
// form or send people to the OpenID provider.
func TestSignInIsPublic(t *testing.T) {
	for _, url := range []string{"", "/auth/login"} {
		res := startSignIn(t, url).do(http.MethodGet, "/api/blog/signin", "", nil)
		if got := decode[blog.EditorSignInDTO](t, res); res.Status != http.StatusOK || got.URL != url {
			t.Errorf("%q: %d %s", url, res.Status, res.Body)
		}
	}
}
