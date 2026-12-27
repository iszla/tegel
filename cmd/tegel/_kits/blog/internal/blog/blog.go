// Package blog is the blog kit: posts written in a rich text editor,
// image uploads, previews, permalinks, a main feed with tags and search,
// and RSS. Public pages are server-rendered; the editor is Svelte in
// web/src/blog, talking to the API under /api/blog.
//
// This code was copied into the service by `tegel add kit blog` and is the
// service's own: change it freely. See README.md and CLAUDE.md.
package blog

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/images"
	"github.com/iszla/tegel/modules/jobs"
	"github.com/iszla/tegel/modules/keyring"
	"github.com/iszla/tegel/modules/openapi"
	"github.com/iszla/tegel/modules/ssr"
	"github.com/iszla/tegel/modules/storage"
	"github.com/iszla/tegel/modules/tenant"
)

// Config is the blog config section.
type Config struct {
	// Prefix is where the blog lives.
	Prefix      string `config:"prefix"`
	Title       string `config:"title"`
	Description string `config:"description"`
	// BaseURL makes absolute links in RSS (https://example.com); empty
	// uses the request's host.
	BaseURL    string `config:"base_url"`
	PageSize   int    `config:"page_size"`
	DateFormat string `config:"date_format"`
}

// Validate checks the config.
func (c Config) Validate() error {
	var errs []error
	if !strings.HasPrefix(c.Prefix, "/") || strings.HasSuffix(c.Prefix, "/") {
		errs = append(errs, errors.New("prefix must start with / and not end with one"))
	}
	if c.PageSize < 1 || c.PageSize > 100 {
		errs = append(errs, errors.New("page_size must be 1-100"))
	}
	return errors.Join(errs...)
}

// Deps are the modules the blog runs on, as main.go wires them.
type Deps struct {
	DB      *db.DB
	API     *openapi.API
	Pages   *ssr.Pages
	Images  *images.Images
	Storage *storage.Storage
	Jobs    *jobs.Jobs
	Keys    *keyring.Keyring
	Tenants *tenant.Resolver
	Authors Authors
	// SignInURL is where the editor sends people to sign in, with return_to
	// (users.SignInURL()). Empty: it asks for a username and password.
	SignInURL string
}

// Blog is the wired blog.
type Blog struct {
	cfg      Config
	posts    *Posts
	images   *Images
	previews *previews
	authors  Authors
	// signInURL is Deps.SignInURL.
	signInURL string
	pages     *ssr.Pages
	log       *slog.Logger
	now       func() time.Time
}

// New wires the blog: public pages under the prefix, the editor API under
// /api/blog, and a job that makes image variants.
func New(app *core.App, d Deps) *Blog {
	b := &Blog{
		cfg:     Config{Prefix: "/blog", Title: "Blog", PageSize: 10, DateFormat: "2 January 2006"},
		authors: d.Authors, signInURL: d.SignInURL,
		pages: d.Pages,
		log:   app.Logger("blog"),
		now:   time.Now,
	}
	_ = app.Bind("blog", &b.cfg) // errors are reported by app.Start
	b.posts = &Posts{db: d.DB, now: b.now, imagePrefix: b.cfg.Prefix + "/images/", log: b.log}
	b.images = &Images{db: d.DB, dir: d.Storage.Dir("blog_images"), proc: d.Images, now: b.now}
	b.previews = &previews{now: b.now}
	app.Hook(core.Hook{Name: "blog", Start: func(context.Context) error {
		b.previews.key = d.Keys.Derive("blog-preview", 32)
		if b.previews.key == nil {
			return errors.New("blog: previews need a keyring key")
		}
		return nil
	}})
	d.Jobs.Every("blog-image-variants", time.Minute, func(ctx context.Context) error {
		var errs []error
		for _, id := range d.Tenants.All() {
			if _, err := b.images.MakeVariants(tenant.With(ctx, id)); err != nil {
				errs = append(errs, err)
			}
		}
		return errors.Join(errs...)
	})
	b.routes(app)
	b.registerAPI(d.API)
	return b
}
