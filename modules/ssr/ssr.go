// Package ssr renders server-side HTML pages with html/template: layouts
// and partials, a strict per-request nonce CSP, form-token CSRF protection,
// form decoding with field errors, one-time flash messages, and
// content-hashed static assets. Set ssr.dev_dir to reload templates and
// assets from disk on every request.
package ssr

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/core"
)

// DefaultCSP is the Content-Security-Policy for rendered pages. {nonce} is
// replaced per response; use it on inline <script> and <style> tags.
const DefaultCSP = "default-src 'none'; script-src 'nonce-{nonce}' 'strict-dynamic'; style-src 'self' 'nonce-{nonce}'; " +
	"img-src 'self' data:; font-src 'self'; connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'"

// Config is the ssr config section.
type Config struct {
	// DevDir reads templates/ and static/ from this directory on every
	// request instead of the embedded files, so edits show without a rebuild.
	DevDir string `config:"dev_dir"`
	// StaticPath is where static/ is served.
	StaticPath string `config:"static_path"`
	// CookieSecure marks cookies Secure and gives them the __Host- prefix.
	// Turn it off only for plain-HTTP development.
	CookieSecure bool   `config:"cookie_secure"`
	CSP          string `config:"csp"`
}

// Validate checks the config.
func (c Config) Validate() error {
	if !strings.HasPrefix(c.StaticPath, "/") || strings.HasSuffix(c.StaticPath, "/") {
		return errors.New("static_path must start and not end with /")
	}
	if c.DevDir != "" {
		if fi, err := os.Stat(c.DevDir); err != nil || !fi.IsDir() {
			return fmt.Errorf("dev_dir %q is not a directory", c.DevDir)
		}
	}
	return nil
}

// Option changes defaults in code; config still overrides them.
type Option func(*Pages)

// WithCSP sets the default Content-Security-Policy ({nonce} is replaced).
func WithCSP(policy string) Option { return func(p *Pages) { p.cfg.CSP = policy } }

// WithFuncs adds template functions.
func WithFuncs(funcs template.FuncMap) Option {
	return func(p *Pages) {
		maps.Copy(p.funcs, funcs)
	}
}

// Pages renders templates from an fs.FS holding templates/ and static/.
//
// Files under templates/layouts/ and templates/partials/ are shared; every
// other templates/**/*.html is a page, named by its path without .html
// ("login", "account/home"). A page typically starts with
// {{template "base" .}} and overrides blocks with {{define}}.
type Pages struct {
	fsys  fs.FS
	cfg   Config
	log   *slog.Logger
	funcs template.FuncMap
	set   atomic.Pointer[site]
}

// site is the parsed state: rebuilt per request in dev mode.
type site struct {
	pages  map[string]*template.Template
	assets *assets
}

// New serves fsys's static/ under ssr.static_path (default /static) and
// parses templates at start, so a broken template fails startup.
func New(app *core.App, fsys fs.FS, opts ...Option) *Pages {
	p := &Pages{
		fsys:  fsys,
		cfg:   Config{StaticPath: "/static", CookieSecure: true, CSP: DefaultCSP},
		log:   app.Logger("ssr"),
		funcs: template.FuncMap{},
	}
	for _, o := range opts {
		o(p)
	}
	if err := app.Bind("ssr", &p.cfg); err != nil {
		return p
	}
	if p.cfg.DevDir != "" {
		p.fsys = os.DirFS(p.cfg.DevDir)
	}
	app.Hook(core.Hook{Name: "ssr", Start: func(context.Context) error {
		s, err := p.load()
		if err != nil {
			return fmt.Errorf("ssr: %w", err)
		}
		p.set.Store(s)
		if p.cfg.DevDir != "" {
			p.log.Info("reloading templates and assets from disk", "dir", p.cfg.DevDir)
		}
		return nil
	}})
	app.Routes(func(r chi.Router) { r.Get(p.cfg.StaticPath+"/*", p.serveStatic) })
	return p
}

func (p *Pages) current() (*site, error) {
	if p.cfg.DevDir != "" {
		return p.load()
	}
	if s := p.set.Load(); s != nil {
		return s, nil
	}
	return nil, errors.New("ssr: not started")
}

func (p *Pages) load() (*site, error) {
	a, err := loadAssets(p.fsys)
	if err != nil {
		return nil, err
	}
	funcs := template.FuncMap{"asset": func(name string) (string, error) {
		h, ok := a.hashed[name]
		if !ok {
			return "", fmt.Errorf("asset %q not found in static/", name)
		}
		return p.cfg.StaticPath + "/" + h, nil
	}}
	maps.Copy(funcs, p.funcs)
	var shared, pages []string
	err = fs.WalkDir(p.fsys, "templates", func(name string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() || !strings.HasSuffix(name, ".html"):
			return nil
		case strings.HasPrefix(name, "templates/layouts/"), strings.HasPrefix(name, "templates/partials/"):
			shared = append(shared, name)
		default:
			pages = append(pages, name)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("templates: %w", err)
	}
	base := template.New("").Funcs(funcs)
	for _, name := range shared {
		if err := parse(p.fsys, base, name); err != nil {
			return nil, err
		}
	}
	s := &site{pages: map[string]*template.Template{}, assets: a}
	for _, name := range pages {
		t, err := base.Clone()
		if err != nil {
			return nil, err
		}
		key := strings.TrimSuffix(strings.TrimPrefix(name, "templates/"), ".html")
		if err := parse(p.fsys, t.New(key), name); err != nil {
			return nil, err
		}
		s.pages[key] = t
	}
	return s, nil
}

func parse(fsys fs.FS, t *template.Template, name string) error {
	b, err := fs.ReadFile(fsys, name)
	if err != nil {
		return err
	}
	if _, err := t.Parse(string(b)); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// View is what templates see as dot.
type View struct {
	// Data is what the handler passed to Render.
	Data any
	// Nonce goes on inline <script nonce="{{.Nonce}}"> and <style> tags.
	Nonce string
	// CSRFField is the hidden input every POST form needs.
	CSRFField template.HTML
	// CSRFToken is the raw token, for an X-CSRF-Token header from scripts.
	CSRFToken string
	// Flashes are one-time messages from Flash, shown once.
	Flashes []FlashMessage
	// Path is the request path, for highlighting navigation.
	Path string
}

// Render renders page name with status 200.
func (p *Pages) Render(w http.ResponseWriter, r *http.Request, name string, data any) {
	p.RenderStatus(w, r, http.StatusOK, name, data)
}

// RenderStatus renders page name. Template errors become a plain 500, so a
// page never renders half-way.
func (p *Pages) RenderStatus(w http.ResponseWriter, r *http.Request, status int, name string, data any) {
	s, err := p.current()
	if err != nil {
		p.fail(w, r, name, err)
		return
	}
	t, ok := s.pages[name]
	if !ok {
		p.fail(w, r, name, errors.New("no such template"))
		return
	}
	nonce := randomToken(16)
	token := p.csrfToken(w, r)
	v := View{
		Data: data, Nonce: nonce, CSRFToken: token, Path: r.URL.Path,
		CSRFField: template.HTML(`<input type="hidden" name="` + FormTokenField + `" value="` + token + `">`), //nolint:gosec // token is base64url, no markup
		Flashes:   p.takeFlashes(w, r),
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, name, v); err != nil {
		p.fail(w, r, name, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", strings.ReplaceAll(p.cfg.CSP, "{nonce}", nonce))
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

func (p *Pages) fail(w http.ResponseWriter, r *http.Request, name string, err error) {
	p.log.ErrorContext(r.Context(), "rendering page", "template", name, "err", err)
	http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
}

// Redirect sends a 303 See Other, the redirect to use after a POST.
func Redirect(w http.ResponseWriter, r *http.Request, url string) {
	http.Redirect(w, r, url, http.StatusSeeOther)
}

func randomToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func (p *Pages) cookieName(name string) string {
	if p.cfg.CookieSecure {
		return "__Host-" + name
	}
	return name
}

func (p *Pages) setCookie(w http.ResponseWriter, name, value string, maxAge int) {
	//nolint:gosec // Secure is configurable for plain-HTTP development; the __Host- prefix is only used with it.
	http.SetCookie(w, &http.Cookie{
		Name: p.cookieName(name), Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: p.cfg.CookieSecure, SameSite: http.SameSiteLaxMode,
	})
}

// FormTokenField is the form field carrying the CSRF token.
const FormTokenField = "_csrf"

var tokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// csrfToken returns the request's token, issuing a cookie if it has none.
// The token stays the same for the browser session, so several tabs work.
func (p *Pages) csrfToken(w http.ResponseWriter, r *http.Request) string {
	if c, err := r.Cookie(p.cookieName("csrf")); err == nil && tokenPattern.MatchString(c.Value) {
		return c.Value
	}
	token := randomToken(32)
	p.setCookie(w, "csrf", token, 0)
	return token
}

// Protect guards unsafe requests (POST, PUT, PATCH, DELETE): it blocks
// cross-origin browser requests (Fetch Metadata / Origin), and requires the
// form token from the page's cookie in the _csrf field or an X-CSRF-Token
// header. Older browsers without Fetch Metadata are covered by the token.
func (p *Pages) Protect(next http.Handler) http.Handler {
	deny := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.log.WarnContext(r.Context(), "form request blocked", "path", r.URL.Path)
		http.Error(w, "Forbidden: this form has expired or came from another site. Go back, reload the page and try again.", http.StatusForbidden)
	})
	cop := http.NewCrossOriginProtection()
	cop.SetDenyHandler(deny)
	return cop.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		c, err := r.Cookie(p.cookieName("csrf"))
		sent := r.Header.Get("X-CSRF-Token")
		if sent == "" {
			sent = formToken(r)
		}
		if err != nil || !tokenPattern.MatchString(c.Value) || subtle.ConstantTimeCompare([]byte(sent), []byte(c.Value)) != 1 {
			deny(w, r)
			return
		}
		next.ServeHTTP(w, r)
	}))
}

// maxTokenPeek is how much of a multipart body Protect reads to find the
// token: .CSRFField comes first in a form, before any file.
const maxTokenPeek = 64 << 10

// formToken reads the _csrf field. For a multipart form it reads only up
// to the token (which must come before any file) and puts what it read
// back, so the handler can still stream the upload.
func formToken(r *http.Request) string {
	mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/form-data" || params["boundary"] == "" {
		return r.FormValue(FormTokenField)
	}
	var seen bytes.Buffer
	mr := multipart.NewReader(io.TeeReader(io.LimitReader(r.Body, maxTokenPeek), &seen), params["boundary"])
	token := ""
	for {
		part, err := mr.NextPart()
		if err != nil || part.FileName() != "" {
			break
		}
		if part.FormName() == FormTokenField {
			b, _ := io.ReadAll(io.LimitReader(part, 128))
			token = string(b)
			break
		}
	}
	r.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(&seen, r.Body), r.Body}
	return token
}

// FlashMessage is a one-time message.
type FlashMessage struct {
	Kind    string `json:"k"`
	Message string `json:"m"`
}

// Flash stores a message for the next rendered page, typically before a
// Redirect. Kind is free-form ("info", "error") for styling. One message
// per response; a second call replaces the first.
func (p *Pages) Flash(w http.ResponseWriter, kind, message string) {
	b, _ := json.Marshal([]FlashMessage{{Kind: kind, Message: message}})
	p.setCookie(w, "flash", base64.RawURLEncoding.EncodeToString(b), 300)
}

func (p *Pages) takeFlashes(w http.ResponseWriter, r *http.Request) []FlashMessage {
	c, err := r.Cookie(p.cookieName("flash"))
	if err != nil {
		return nil
	}
	p.setCookie(w, "flash", "", -1)
	b, err := base64.RawURLEncoding.DecodeString(c.Value)
	if err != nil {
		return nil
	}
	var out []FlashMessage
	if json.Unmarshal(b, &out) != nil {
		return nil
	}
	return out
}

type assets struct {
	fsys   fs.FS
	hashed map[string]string // name → hashed name
	byHash map[string]string // hashed name → name
}

func loadAssets(fsys fs.FS) (*assets, error) {
	a := &assets{hashed: map[string]string{}, byHash: map[string]string{}}
	static, err := fs.Sub(fsys, "static")
	if err != nil {
		return nil, err
	}
	a.fsys = static
	err = fs.WalkDir(static, ".", func(name string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && name == "." {
			return fs.SkipAll // no static/ at all
		}
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(static, name)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		h := withHash(name, hex.EncodeToString(sum[:6]))
		a.hashed[name], a.byHash[h] = h, name
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("static: %w", err)
	}
	return a, nil
}

func withHash(name, hash string) string {
	ext := path.Ext(name)
	return strings.TrimSuffix(name, ext) + "." + hash + ext
}

var hashSegment = regexp.MustCompile(`\.[0-9a-f]{12}(\.[^./]+)$`)

func (p *Pages) serveStatic(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "*")
	s, err := p.current()
	if err != nil || !fs.ValidPath(name) {
		http.NotFound(w, r)
		return
	}
	file, immutable := s.assets.byHash[name]
	if !immutable {
		file = hashSegment.ReplaceAllString(name, "$1") // stale or no hash
	}
	b, err := fs.ReadFile(s.assets.fsys, file)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if immutable && p.cfg.DevDir == "" {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
		sum := sha256.Sum256(b)
		w.Header().Set("ETag", `"`+hex.EncodeToString(sum[:8])+`"`)
	}
	http.ServeContent(w, r, file, time.Time{}, bytes.NewReader(b))
}
