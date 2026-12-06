// Package spa serves a single-page app (Vite, React, …) embedded in the
// binary: real files are served with proper caching, client-side routes
// fall back to index.html, and in development everything can be proxied to
// the frontend dev server instead.
//
//	//go:embed all:web/dist
//	var web embed.FS
//
//	dist, _ := fs.Sub(web, "web/dist")
//	spa.New(app, dist)
package spa

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/core/problem"
)

// Config is the "spa" config section.
type Config struct {
	// Path is where the app is served, e.g. "/" or "/app".
	Path string `config:"path"`
	// Index is the fallback document for client-side routes.
	Index string `config:"index"`
	// Exclude lists path prefixes (e.g. "/api") that never fall back to the
	// index, so unknown API routes return 404 problems and not HTML.
	Exclude []string `config:"exclude"`
	// ImmutablePrefixes are served with a one-year immutable cache because
	// their file names contain content hashes (Vite's "assets/").
	ImmutablePrefixes []string `config:"immutable_prefixes"`
	// DevProxy proxies all SPA requests to a frontend dev server, e.g.
	// http://localhost:5173, for hot reload during development.
	DevProxy string `config:"dev_proxy"`
}

// Validate checks paths and the proxy URL.
func (c Config) Validate() error {
	var errs []error
	if !strings.HasPrefix(c.Path, "/") {
		errs = append(errs, fmt.Errorf("path %q must start with /", c.Path))
	}
	if c.Index == "" {
		errs = append(errs, errors.New("index must not be empty"))
	}
	if c.DevProxy != "" {
		u, err := url.Parse(c.DevProxy)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			errs = append(errs, fmt.Errorf("dev_proxy %q must be an http(s) URL", c.DevProxy))
		}
	}
	return errors.Join(errs...)
}

// Option sets a code default; config still overrides it.
type Option func(*Config)

// WithPath serves the app under path.
func WithPath(p string) Option { return func(c *Config) { c.Path = p } }

// WithIndex sets the fallback document.
func WithIndex(name string) Option { return func(c *Config) { c.Index = name } }

// WithExclude replaces the prefixes that never fall back to the index.
func WithExclude(prefixes ...string) Option { return func(c *Config) { c.Exclude = prefixes } }

// WithImmutablePrefixes replaces the prefixes cached as immutable.
func WithImmutablePrefixes(prefixes ...string) Option {
	return func(c *Config) { c.ImmutablePrefixes = prefixes }
}

// SPA serves the app.
type SPA struct {
	cfg   Config
	fsys  fs.FS
	base  string // Path without trailing slash; "" for root
	proxy *httputil.ReverseProxy
	etags sync.Map // file name -> quoted ETag
}

// New serves fsys (the built frontend, rooted at its index.html).
func New(app *core.App, fsys fs.FS, opts ...Option) *SPA {
	cfg := Config{
		Path:              "/",
		Index:             "index.html",
		Exclude:           []string{"/api"},
		ImmutablePrefixes: []string{"/assets/"},
	}
	for _, o := range opts {
		o(&cfg)
	}
	s := &SPA{fsys: fsys}
	if app.Bind("spa", &cfg) != nil {
		return s // errors are reported by app.Start
	}
	s.cfg = cfg
	s.base = strings.TrimSuffix(cfg.Path, "/")
	if cfg.DevProxy != "" {
		target, _ := url.Parse(cfg.DevProxy) // validated
		s.proxy = httputil.NewSingleHostReverseProxy(target)
	}

	app.Hook(core.Hook{Name: "spa", Start: s.check})
	app.Routes(func(r chi.Router) {
		r.Get(s.base+"/*", s.ServeHTTP)
		r.Head(s.base+"/*", s.ServeHTTP)
		if s.base != "" {
			r.Get(s.base, http.RedirectHandler(s.base+"/", http.StatusMovedPermanently).ServeHTTP)
		}
	})
	return s
}

func (s *SPA) check(context.Context) error {
	if s.proxy != nil {
		return nil
	}
	if _, err := fs.Stat(s.fsys, s.cfg.Index); err != nil {
		return fmt.Errorf("%s not found in the embedded frontend (was it built?): %w", s.cfg.Index, err)
	}
	return nil
}

func (s *SPA) excluded(p string) bool {
	for _, ex := range s.cfg.Exclude {
		ex = strings.TrimSuffix(ex, "/")
		if p == ex || strings.HasPrefix(p, ex+"/") {
			return true
		}
	}
	return false
}

func (s *SPA) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.excluded(r.URL.Path) {
		problem.Write(w, r, problem.New(http.StatusNotFound, ""))
		return
	}
	if s.proxy != nil {
		s.proxy.ServeHTTP(w, r)
		return
	}

	name := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, s.base), "/")
	if name != "" && fs.ValidPath(name) {
		if info, err := fs.Stat(s.fsys, name); err == nil && !info.IsDir() {
			cache := "no-cache"
			for _, p := range s.cfg.ImmutablePrefixes {
				if strings.HasPrefix("/"+name, p) {
					cache = "public, max-age=31536000, immutable"
				}
			}
			s.serveFile(w, r, name, cache)
			return
		}
		if path.Ext(name) != "" {
			problem.Write(w, r, problem.New(http.StatusNotFound, "")) // a missing asset, not a client route
			return
		}
	}
	s.serveFile(w, r, s.cfg.Index, "no-cache")
}

func (s *SPA) serveFile(w http.ResponseWriter, r *http.Request, name, cacheControl string) {
	data, err := fs.ReadFile(s.fsys, name)
	if err != nil {
		problem.Write(w, r, problem.New(http.StatusNotFound, ""))
		return
	}
	etag, ok := s.etags.Load(name)
	if !ok {
		sum := sha256.Sum256(data)
		etag = `"` + hex.EncodeToString(sum[:16]) + `"`
		s.etags.Store(name, etag)
	}
	w.Header().Set("ETag", etag.(string))
	w.Header().Set("Cache-Control", cacheControl)
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
}
