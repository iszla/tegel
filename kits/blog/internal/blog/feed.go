package blog

import (
	"encoding/xml"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

// RSS 2.0, https://www.rssboard.org/rss-specification
type (
	rssDoc struct {
		XMLName xml.Name   `xml:"rss"`
		Version string     `xml:"version,attr"`
		Channel rssChannel `xml:"channel"`
	}
	rssChannel struct {
		Title       string    `xml:"title"`
		Link        string    `xml:"link"`
		Description string    `xml:"description"`
		Items       []rssItem `xml:"item"`
	}
	rssItem struct {
		Title       string   `xml:"title"`
		Link        string   `xml:"link"`
		GUID        rssGUID  `xml:"guid"`
		PubDate     string   `xml:"pubDate"`
		Description string   `xml:"description"`
		Categories  []string `xml:"category"`
	}
	rssGUID struct {
		Value     string `xml:",chardata"`
		Permalink bool   `xml:"isPermaLink,attr"`
	}
)

// absolute makes the site-relative links and images of a post body
// absolute: feed readers show it away from the site.
func absolute(html, origin string) string {
	return strings.NewReplacer(`src="/`, `src="`+origin+`/`, `href="/`, `href="`+origin+`/`).Replace(html)
}

// origin is the scheme and host for absolute links.
func (b *Blog) origin(r *http.Request) string {
	if b.cfg.BaseURL != "" {
		return b.cfg.BaseURL
	}
	scheme := "https"
	if r.TLS == nil && r.Header.Get("X-Forwarded-Proto") != "https" {
		scheme = "http"
	}
	return scheme + "://" + r.Host
}

// rss serves the newest posts, whole, as RSS 2.0.
func (b *Blog) rss(w http.ResponseWriter, r *http.Request) {
	tag := chi.URLParam(r, "tag")
	page, err := b.posts.Feed(r.Context(), FeedQuery{Tag: tag, Limit: 20})
	if err != nil {
		b.fail(w, r, err)
		return
	}
	base := b.origin(r) + b.home(r)
	ch := rssChannel{Title: b.cfg.Title, Link: base, Description: b.cfg.Description}
	if tag != "" {
		ch.Title += " · " + tag
		ch.Link = base + "/tags/" + tag
	}
	if ch.Description == "" {
		ch.Description = ch.Title
	}
	for _, p := range page.Posts {
		link := base + "/" + p.Slug
		ch.Items = append(ch.Items, rssItem{
			Title: p.Title, Link: link, GUID: rssGUID{Value: p.ID},
			PubDate: p.PublishAt.UTC().Format(time.RFC1123Z), Description: absolute(p.HTML, b.origin(r)), Categories: p.Tags,
		})
	}
	out, err := xml.MarshalIndent(rssDoc{Version: "2.0", Channel: ch}, "", "  ")
	if err != nil {
		b.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
	cache := "public, max-age=300"
	if b.cfg.BaseURL == "" {
		cache = "private, max-age=300" // links come from the request's Host: no shared cache may keep them
	}
	w.Header().Set("Cache-Control", cache)
	_, _ = w.Write(append([]byte(xml.Header), out...))
}
