package blog

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/tenant"
)

// Errors.
var (
	ErrNotFound = errors.New("blog: not found")
	ErrInvalid  = errors.New("blog: invalid")
)

// Status of a post. A published post with PublishAt in the future is
// scheduled: it appears on its own once the time comes.
type Status string

// Statuses.
const (
	StatusDraft       Status = "draft"
	StatusPublished   Status = "published"
	StatusUnpublished Status = "unpublished"
)

// Post is a blog post.
type Post struct {
	ID, Slug, Title, Summary string
	// Body is the TipTap document; HTML and Text are rendered from it when
	// the post is published.
	Body      json.RawMessage
	HTML      string
	Text      string
	Tags      []string
	AuthorID  string
	Status    Status
	PublishAt time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
}

// State is draft, scheduled, published or unpublished at now.
func (p Post) State(now time.Time) string {
	if p.Status == StatusPublished && p.PublishAt.After(now) {
		return "scheduled"
	}
	return string(p.Status)
}

// Draft is what a writer edits.
type Draft struct {
	Title, Summary string
	// Slug is optional: made from the title on create, kept on update.
	Slug string
	Body json.RawMessage
	Tags []string
}

// Posts stores posts per tenant.
type Posts struct {
	db          *db.DB
	now         func() time.Time
	imagePrefix string
	log         *slog.Logger
}

const timeFormat = "2006-01-02T15:04:05.000000Z"

func fmtTime(t time.Time) string { return t.UTC().Format(timeFormat) }

func parseTime(s sql.NullString) time.Time {
	if !s.Valid {
		return time.Time{}
	}
	t, _ := time.Parse(timeFormat, s.String)
	return t
}

// q rewrites ? placeholders for the database's dialect.
func (p *Posts) q(query string) string {
	if p.db.Dialect() != db.Postgres {
		return query
	}
	var b strings.Builder
	n := 0
	for _, c := range query {
		if c == '?' {
			n++
			b.WriteString(p.db.Dialect().Placeholder(n))
			continue
		}
		b.WriteRune(c)
	}
	return b.String()
}

func newID(prefix string) string {
	b := make([]byte, 10)
	_, _ = rand.Read(b)
	return prefix + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
}

var slugRE = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// slugify makes a URL slug: lowercase ASCII letters and digits joined by
// dashes, accents removed (Wörld → world).
func slugify(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range norm.NFKD.String(strings.ToLower(s)) {
		switch {
		case unicode.Is(unicode.Mn, r):
		case r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			dash = false
		default:
			dash = true
		}
	}
	out := b.String()
	if len(out) > 80 {
		out = strings.TrimRight(out[:80], "-")
	}
	return out
}

func (d Draft) check() (Draft, error) {
	d.Title = strings.TrimSpace(d.Title)
	d.Summary = strings.TrimSpace(d.Summary)
	var errs []string
	if d.Title == "" || len(d.Title) > 200 {
		errs = append(errs, "title must be 1-200 characters")
	}
	if len(d.Summary) > 500 {
		errs = append(errs, "summary must be at most 500 characters")
	}
	if d.Slug != "" && (!slugRE.MatchString(d.Slug) || len(d.Slug) > 80) {
		errs = append(errs, "slug must be lowercase letters and digits joined by dashes")
	}
	if _, err := render(d.Body, ""); err != nil {
		errs = append(errs, err.Error())
	}
	tags := make([]string, 0, len(d.Tags))
	for _, t := range d.Tags {
		if s := slugify(t); s != "" {
			tags = append(tags, s)
		}
	}
	slices.Sort(tags)
	d.Tags = slices.Compact(tags)
	if len(d.Tags) > 10 {
		errs = append(errs, "at most 10 tags")
	}
	if len(errs) > 0 {
		return d, fmt.Errorf("%w: %s", ErrInvalid, strings.Join(errs, "; "))
	}
	return d, nil
}

// Create stores a new draft.
func (p *Posts) Create(ctx context.Context, authorID string, d Draft) (Post, error) {
	d, err := d.check()
	if err != nil {
		return Post{}, err
	}
	tid := tenant.From(ctx)
	id, now := newID("pst_"), fmtTime(p.now())
	err = p.db.Tx(ctx, func(tx *sql.Tx) error {
		base := d.Slug
		if base == "" {
			if base = slugify(d.Title); base == "" {
				base = "post"
			}
		}
		slug, err := p.freeSlug(ctx, tx, tid, base, "", d.Slug != "")
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, p.q(`INSERT INTO blog_posts
			(id, tenant_id, slug, title, summary, body_json, author_id, status, search_text, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`),
			id, tid, slug, d.Title, d.Summary, string(d.Body), authorID, StatusDraft, searchText(d.Title, ""), now, now); err != nil {
			return err
		}
		return p.setTags(ctx, tx, tid, id, d.Tags)
	})
	if err != nil {
		return Post{}, err
	}
	return p.Get(ctx, id)
}

// freeSlug returns base, or base-2, base-3… when another post of the
// tenant has it. A redirect on the slug gives way. exact refuses suffixes:
// a slug the writer typed is taken or not.
func (p *Posts) freeSlug(ctx context.Context, tx *sql.Tx, tid, base, self string, exact bool) (string, error) {
	for n := 1; n < 1000; n++ {
		slug := base
		if n > 1 {
			slug = base + "-" + strconv.Itoa(n)
		}
		var owner string
		err := tx.QueryRowContext(ctx, p.q(`SELECT id FROM blog_posts WHERE tenant_id = ? AND slug = ?`), tid, slug).Scan(&owner)
		if errors.Is(err, sql.ErrNoRows) || owner == self {
			_, err := tx.ExecContext(ctx, p.q(`DELETE FROM blog_redirects WHERE tenant_id = ? AND old_slug = ?`), tid, slug)
			return slug, err
		}
		if err != nil {
			return "", err
		}
		if exact {
			return "", fmt.Errorf("%w: slug %q is taken", ErrInvalid, slug)
		}
	}
	return "", fmt.Errorf("%w: no free slug for %q", ErrInvalid, base)
}

func (p *Posts) setTags(ctx context.Context, tx *sql.Tx, tid, id string, tags []string) error {
	if _, err := tx.ExecContext(ctx, p.q(`DELETE FROM blog_tags WHERE tenant_id = ? AND post_id = ?`), tid, id); err != nil {
		return err
	}
	for _, t := range tags {
		if _, err := tx.ExecContext(ctx, p.q(`INSERT INTO blog_tags (tenant_id, post_id, tag) VALUES (?, ?, ?)`), tid, id, t); err != nil {
			return err
		}
	}
	return nil
}

// Update changes a post's content. A published post is rendered again,
// and when its slug changes the old one redirects to it. allow, when not
// nil, sees the post as it is inside the transaction and refuses the
// change by returning an error.
func (p *Posts) Update(ctx context.Context, id string, d Draft, allow func(Post) error) (Post, error) {
	d, err := d.check()
	if err != nil {
		return Post{}, err
	}
	tid, now := tenant.From(ctx), p.now()
	err = p.db.Tx(ctx, func(tx *sql.Tx) error {
		lock := "" // SQLite's immediate transaction already holds the write lock
		if p.db.Dialect() == db.Postgres {
			lock = " FOR UPDATE"
		}
		cur, err := scanPost(tx.QueryRowContext(ctx, p.q(`SELECT `+postColumns+` FROM blog_posts WHERE tenant_id = ? AND id = ?`+lock), tid, id))
		if err != nil {
			return err
		}
		if allow != nil {
			if err := allow(cur); err != nil {
				return err
			}
		}
		slug := cur.Slug
		if d.Slug != "" && d.Slug != cur.Slug {
			if slug, err = p.freeSlug(ctx, tx, tid, d.Slug, id, true); err != nil {
				return err
			}
			if cur.Status == StatusPublished && !cur.PublishAt.After(now) {
				if _, err := tx.ExecContext(ctx, p.q(`INSERT INTO blog_redirects (tenant_id, old_slug, post_id, created_at) VALUES (?, ?, ?, ?)`),
					tid, cur.Slug, id, fmtTime(now)); err != nil {
					return err
				}
			}
		}
		html, text := "", ""
		if cur.Status == StatusPublished {
			r := p.render(ctx, id, d.Body)
			html, text = r.HTML, r.Text
		}
		if _, err := tx.ExecContext(ctx, p.q(`UPDATE blog_posts SET slug = ?, title = ?, summary = ?, body_json = ?,
			body_html = ?, body_text = ?, search_text = ?, updated_at = ? WHERE tenant_id = ? AND id = ?`),
			slug, d.Title, d.Summary, string(d.Body), html, text, searchText(d.Title, text), fmtTime(now), tid, id); err != nil {
			return err
		}
		return p.setTags(ctx, tx, tid, id, d.Tags)
	})
	if err != nil {
		return Post{}, err
	}
	return p.Get(ctx, id)
}

// searchText is what search matches: title and text, lowercased in Go
// because SQLite's LOWER folds ASCII only.
func searchText(title, text string) string {
	return strings.ToLower(title + " " + text)
}

func (p *Posts) render(ctx context.Context, id string, body []byte) rendered {
	r, _ := render(body, tenant.Prefix(ctx)+p.imagePrefix) // checked when stored
	if len(r.Dropped) > 0 && p.log != nil {
		p.log.WarnContext(ctx, "post body has content the renderer leaves out", "post", id, "dropped", r.Dropped)
	}
	return r
}

// Publish renders the post and publishes it at at: now when zero or past,
// scheduled when in the future.
func (p *Posts) Publish(ctx context.Context, id string, at time.Time) (Post, error) {
	cur, err := p.Get(ctx, id)
	if err != nil {
		return Post{}, err
	}
	now := p.now()
	if at.IsZero() || at.Before(now) {
		at = now
	}
	r := p.render(ctx, id, cur.Body)
	if _, err := p.db.ExecContext(ctx, p.q(`UPDATE blog_posts SET status = ?, publish_at = ?, body_html = ?, body_text = ?, search_text = ?, updated_at = ?
		WHERE tenant_id = ? AND id = ?`), StatusPublished, fmtTime(at), r.HTML, r.Text, searchText(cur.Title, r.Text), fmtTime(now), tenant.From(ctx), id); err != nil {
		return Post{}, err
	}
	return p.Get(ctx, id)
}

// Unpublish takes a post off the blog; it keeps its slug.
func (p *Posts) Unpublish(ctx context.Context, id string) (Post, error) {
	res, err := p.db.ExecContext(ctx, p.q(`UPDATE blog_posts SET status = ?, updated_at = ? WHERE tenant_id = ? AND id = ?`),
		StatusUnpublished, fmtTime(p.now()), tenant.From(ctx), id)
	if err := affected(res, err); err != nil {
		return Post{}, err
	}
	return p.Get(ctx, id)
}

// Delete removes a post with its tags and redirects.
func (p *Posts) Delete(ctx context.Context, id string) error {
	res, err := p.db.ExecContext(ctx, p.q(`DELETE FROM blog_posts WHERE tenant_id = ? AND id = ?`), tenant.From(ctx), id)
	return affected(res, err)
}

func affected(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, ErrNotFound)
	}
	return nil
}

const postColumns = `id, slug, title, summary, body_json, body_html, body_text, author_id, status, publish_at, created_at, updated_at`

func scanPost(row interface{ Scan(...any) error }) (Post, error) {
	var x Post
	var body string
	var publish sql.NullString
	var created, updated string
	err := row.Scan(&x.ID, &x.Slug, &x.Title, &x.Summary, &body, &x.HTML, &x.Text, &x.AuthorID, &x.Status, &publish, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return Post{}, ErrNotFound
	}
	x.Body = json.RawMessage(body)
	x.PublishAt = parseTime(publish)
	x.CreatedAt = parseTime(sql.NullString{String: created, Valid: true})
	x.UpdatedAt = parseTime(sql.NullString{String: updated, Valid: true})
	return x, err
}

// Get returns any post of the tenant, drafts included.
func (p *Posts) Get(ctx context.Context, id string) (Post, error) {
	x, err := scanPost(p.db.QueryRowContext(ctx, p.q(`SELECT `+postColumns+` FROM blog_posts WHERE tenant_id = ? AND id = ?`), tenant.From(ctx), id))
	if err != nil {
		return Post{}, err
	}
	return x, p.loadTags(ctx, []*Post{&x})
}

// BySlug returns a public post. For an old slug it returns the current
// slug to redirect to instead.
func (p *Posts) BySlug(ctx context.Context, slug string) (post Post, redirect string, err error) {
	tid, now := tenant.From(ctx), fmtTime(p.now())
	x, err := scanPost(p.db.QueryRowContext(ctx, p.q(`SELECT `+postColumns+` FROM blog_posts
		WHERE tenant_id = ? AND slug = ? AND status = ? AND publish_at <= ?`), tid, slug, StatusPublished, now))
	if err == nil {
		return x, "", p.loadTags(ctx, []*Post{&x})
	}
	if !errors.Is(err, ErrNotFound) {
		return Post{}, "", err
	}
	err = p.db.QueryRowContext(ctx, p.q(`SELECT p.slug FROM blog_redirects r JOIN blog_posts p ON p.id = r.post_id AND p.tenant_id = r.tenant_id
		WHERE r.tenant_id = ? AND r.old_slug = ? AND p.status = ? AND p.publish_at <= ?`), tid, slug, StatusPublished, now).Scan(&redirect)
	if errors.Is(err, sql.ErrNoRows) {
		return Post{}, "", ErrNotFound
	}
	return Post{}, redirect, err
}

// FeedQuery selects published posts, newest first.
type FeedQuery struct {
	Tag   string
	Query string // LIKE search in title and text
	After string // Page.Next of the previous page
	Limit int    // default 20, at most 100
}

// Page is one page of a feed.
type Page struct {
	Posts []Post
	// Next is the cursor of the following page, "" on the last one.
	Next string
}

// Feed lists published posts.
func (p *Posts) Feed(ctx context.Context, f FeedQuery) (Page, error) {
	limit := f.Limit
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	where := []string{"tenant_id = ?", "status = ?", "publish_at <= ?"}
	args := []any{tenant.From(ctx), StatusPublished, fmtTime(p.now())}
	if f.Tag != "" {
		where = append(where, "id IN (SELECT post_id FROM blog_tags WHERE tenant_id = ? AND tag = ?)")
		args = append(args, tenant.From(ctx), f.Tag)
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.ToLower(q)) + "%"
		where = append(where, `search_text LIKE ? ESCAPE '\'`)
		args = append(args, like)
	}
	if at, id, ok := strings.Cut(f.After, "|"); ok {
		where = append(where, "(publish_at < ? OR (publish_at = ? AND id < ?))")
		args = append(args, at, at, id)
	}
	rows, err := p.db.QueryContext(ctx, p.q(`SELECT `+postColumns+` FROM blog_posts WHERE `+strings.Join(where, " AND ")+
		` ORDER BY publish_at DESC, id DESC LIMIT `+strconv.Itoa(limit+1)), args...)
	if err != nil {
		return Page{}, err
	}
	posts, err := collect(rows)
	if err != nil {
		return Page{}, err
	}
	var page Page
	if len(posts) > limit {
		posts = posts[:limit]
		last := posts[limit-1]
		page.Next = fmtTime(last.PublishAt) + "|" + last.ID
	}
	ptrs := make([]*Post, len(posts))
	for i := range posts {
		ptrs[i] = &posts[i]
	}
	page.Posts = posts
	return page, p.loadTags(ctx, ptrs)
}

// ListQuery selects posts for the admin screens.
type ListQuery struct {
	Status   Status
	AuthorID string
}

// List returns the tenant's posts, any status, last updated first.
func (p *Posts) List(ctx context.Context, l ListQuery) ([]Post, error) {
	where, args := []string{"tenant_id = ?"}, []any{tenant.From(ctx)}
	if l.Status != "" {
		where, args = append(where, "status = ?"), append(args, l.Status)
	}
	if l.AuthorID != "" {
		where, args = append(where, "author_id = ?"), append(args, l.AuthorID)
	}
	rows, err := p.db.QueryContext(ctx, p.q(`SELECT `+postColumns+` FROM blog_posts WHERE `+strings.Join(where, " AND ")+` ORDER BY updated_at DESC LIMIT 500`), args...)
	if err != nil {
		return nil, err
	}
	posts, err := collect(rows)
	if err != nil {
		return nil, err
	}
	ptrs := make([]*Post, len(posts))
	for i := range posts {
		ptrs[i] = &posts[i]
	}
	return posts, p.loadTags(ctx, ptrs)
}

func collect(rows *sql.Rows) ([]Post, error) {
	defer func() { _ = rows.Close() }()
	var out []Post
	for rows.Next() {
		x, err := scanPost(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (p *Posts) loadTags(ctx context.Context, posts []*Post) error {
	if len(posts) == 0 {
		return nil
	}
	byID := map[string]*Post{}
	args := []any{tenant.From(ctx)}
	marks := make([]string, len(posts))
	for i, x := range posts {
		byID[x.ID] = x
		args = append(args, x.ID)
		marks[i] = "?"
	}
	rows, err := p.db.QueryContext(ctx, p.q(`SELECT post_id, tag FROM blog_tags WHERE tenant_id = ? AND post_id IN (`+strings.Join(marks, ",")+`) ORDER BY tag`), args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, tag string
		if err := rows.Scan(&id, &tag); err != nil {
			return err
		}
		byID[id].Tags = append(byID[id].Tags, tag)
	}
	return rows.Err()
}
