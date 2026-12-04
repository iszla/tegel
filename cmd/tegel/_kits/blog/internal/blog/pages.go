package blog

import (
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/core/problem"
	"github.com/iszla/tegel/modules/tenant"
)

// The views data of the public pages (views/templates/blog).
type (
	siteView struct {
		Title, Description, Home, RSS string
	}
	tagView  struct{ Name, URL string }
	postView struct {
		Title, Summary, URL, Date, DateISO string
		HTML                               template.HTML
		Author                             Author
		Tags                               []tagView
		Preview                            bool
	}
	feedView struct {
		Site    siteView
		Posts   []postView
		Tag     string
		Query   string
		NextURL string
		RSS     string
	}
	postPage struct {
		Site siteView
		Post postView
	}
)

func (b *Blog) routes(app *core.App) {
	app.Routes(func(r chi.Router) {
		r.Route(b.cfg.Prefix, func(r chi.Router) {
			r.Use(tenant.Required)
			r.Get("/", b.feedPage)
			r.Get("/rss.xml", b.rss)
			r.Get("/tags/{tag}", b.feedPage)
			r.Get("/tags/{tag}/rss.xml", b.rss)
			r.Get("/images/{id}/{size}", func(w http.ResponseWriter, r *http.Request) {
				b.images.Serve(w, r, chi.URLParam(r, "id"), chi.URLParam(r, "size"))
			})
			r.Get("/preview/{id}", b.previewPage)
			r.Get("/{slug}", b.postPage)
		})
		r.With(tenant.Required).Post("/api/blog/images", b.upload)
	})
}

// home is the blog's path for this request, with the tenant's prefix.
func (b *Blog) home(r *http.Request) string { return tenant.Prefix(r.Context()) + b.cfg.Prefix }

func (b *Blog) site(r *http.Request) siteView {
	return siteView{Title: b.cfg.Title, Description: b.cfg.Description, Home: b.home(r), RSS: b.home(r) + "/rss.xml"}
}

func (b *Blog) view(r *http.Request, p Post, authors map[string]Author) postView {
	v := postView{
		Title: p.Title, Summary: p.Summary, URL: b.home(r) + "/" + p.Slug,
		HTML:   template.HTML(p.HTML), //nolint:gosec // rendered by render() from known nodes only
		Author: authors[p.AuthorID],
	}
	if !p.PublishAt.IsZero() {
		v.Date, v.DateISO = p.PublishAt.Format(b.cfg.DateFormat), p.PublishAt.Format(time.RFC3339)
	}
	for _, t := range p.Tags {
		v.Tags = append(v.Tags, tagView{Name: t, URL: b.home(r) + "/tags/" + t})
	}
	return v
}

func (b *Blog) authorsOf(r *http.Request, posts []Post) map[string]Author {
	ids := make([]string, len(posts))
	for i, p := range posts {
		ids[i] = p.AuthorID
	}
	authors, err := b.authors.Get(r.Context(), ids)
	if err != nil {
		b.log.WarnContext(r.Context(), "looking up authors", "err", err)
	}
	return authors
}

func (b *Blog) fail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, ErrNotFound) {
		problem.Write(w, r, problem.New(http.StatusNotFound, ""))
		return
	}
	b.log.ErrorContext(r.Context(), "blog page", "err", err)
	problem.Write(w, r, problem.New(http.StatusInternalServerError, ""))
}

func (b *Blog) feedPage(w http.ResponseWriter, r *http.Request) {
	q := FeedQuery{Tag: chi.URLParam(r, "tag"), Query: r.URL.Query().Get("q"), After: r.URL.Query().Get("after"), Limit: b.cfg.PageSize}
	page, err := b.posts.Feed(r.Context(), q)
	if err != nil {
		b.fail(w, r, err)
		return
	}
	authors := b.authorsOf(r, page.Posts)
	v := feedView{Site: b.site(r), Tag: q.Tag, Query: q.Query, RSS: b.home(r) + "/rss.xml"}
	if q.Tag != "" {
		v.RSS = b.home(r) + "/tags/" + q.Tag + "/rss.xml"
	}
	for _, p := range page.Posts {
		v.Posts = append(v.Posts, b.view(r, p, authors))
	}
	if page.Next != "" {
		next := url.Values{"after": {page.Next}}
		if q.Query != "" {
			next.Set("q", q.Query)
		}
		v.NextURL = r.URL.Path + "?" + next.Encode()
	}
	b.pages.Render(w, r, "blog/feed", v)
}

func (b *Blog) postPage(w http.ResponseWriter, r *http.Request) {
	p, redirect, err := b.posts.BySlug(r.Context(), chi.URLParam(r, "slug"))
	if redirect != "" && slugRE.MatchString(redirect) {
		// The target is our own path: the configured prefix and a stored slug.
		http.Redirect(w, r, b.home(r)+"/"+redirect, http.StatusMovedPermanently) //nolint:gosec // see above
		return
	}
	if err != nil {
		b.fail(w, r, err)
		return
	}
	b.pages.Render(w, r, "blog/post", postPage{Site: b.site(r), Post: b.view(r, p, b.authorsOf(r, []Post{p}))})
}

// previewPage shows any post, rendered now, to whoever has a valid link.
func (b *Blog) previewPage(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if !b.previews.valid(r.Context(), id, r.URL.Query().Get("t")) {
		problem.Write(w, r, problem.New(http.StatusNotFound, ""))
		return
	}
	p, err := b.posts.Get(r.Context(), id)
	if err != nil {
		b.fail(w, r, err)
		return
	}
	rendered := b.posts.render(r.Context(), p.ID, p.Body)
	p.HTML = rendered.HTML
	if p.PublishAt.IsZero() {
		p.PublishAt = b.now()
	}
	v := b.view(r, p, b.authorsOf(r, []Post{p}))
	v.Preview = true
	w.Header().Set("X-Robots-Tag", "noindex")
	b.pages.Render(w, r, "blog/post", postPage{Site: b.site(r), Post: v})
}
