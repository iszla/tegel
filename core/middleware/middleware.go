// Package middleware holds tegel's default HTTP middleware.
package middleware

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"

	chimw "github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"

	"github.com/iszla/tegel/core/problem"
	"github.com/iszla/tegel/core/requestid"
)

// Middleware wraps an http.Handler.
type Middleware = func(http.Handler) http.Handler

const maxRequestIDLen = 128

// RequestID puts a request ID in the context and echoes it in the response.
// A safe incoming X-Request-Id is kept when ClientIP ran first and the peer
// is a trusted proxy; otherwise a new one is generated, so clients can't
// choose the ids in logs and audit records.
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(requestid.Header)
		if !FromTrustedProxy(r.Context()) || !safeID(id) {
			id = requestid.New()
		}
		w.Header().Set(requestid.Header, id)
		next.ServeHTTP(w, r.WithContext(requestid.With(r.Context(), id)))
	})
}

func safeID(id string) bool {
	if id == "" || len(id) > maxRequestIDLen {
		return false
	}
	for _, c := range id {
		ok := c == '-' || c == '_' || c == '.' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		if !ok {
			return false
		}
	}
	return true
}

// Recover turns panics into a 500 problem response and logs them with a
// stack trace. http.ErrAbortHandler is re-panicked so net/http can abort.
func Recover(log *slog.Logger) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() { //nolint:contextcheck // logs with r.Context(); false positive on the deferred closure
				v := recover()
				if v == nil {
					return
				}
				if err, ok := v.(error); ok && err == http.ErrAbortHandler { //nolint:errorlint // sentinel compared by identity, as net/http does
					panic(v)
				}
				log.ErrorContext(r.Context(), "panic serving request",
					"panic", fmt.Sprint(v), "method", r.Method, "path", r.URL.Path, "stack", string(debug.Stack()))
				problem.Write(w, r, problem.New(http.StatusInternalServerError, ""))
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// AccessLog logs one record per request: info for success, error for 5xx.
func AccessLog(log *slog.Logger) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := chimw.NewWrapResponseWriter(w, r.ProtoMajor)
			next.ServeHTTP(ww, r)
			status := ww.Status()
			if status == 0 {
				status = http.StatusOK
			}
			level := slog.LevelInfo
			if status >= http.StatusInternalServerError {
				level = slog.LevelError
			}
			log.LogAttrs(r.Context(), level, "request",
				slog.String("method", r.Method),
				slog.String("path", r.URL.Path),
				slog.Int("status", status),
				slog.Int("bytes", ww.BytesWritten()),
				slog.Duration("duration", time.Since(start)),
				slog.String("proto", r.Proto),
			)
		})
	}
}

// SecurityHeaders sets conservative browser security headers. HSTS is only
// sent when hstsMaxAge > 0; enable it once the site is served over HTTPS only.
func SecurityHeaders(hstsMaxAge time.Duration) Middleware {
	hsts := ""
	if hstsMaxAge > 0 {
		hsts = "max-age=" + strconv.Itoa(int(hstsMaxAge.Seconds())) + "; includeSubDomains"
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("X-Frame-Options", "DENY")
			h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
			if hsts != "" {
				h.Set("Strict-Transport-Security", hsts)
			}
			next.ServeHTTP(w, r)
		})
	}
}

// CORSConfig is the "server.cors" config section. CORS is off while
// AllowedOrigins is empty.
type CORSConfig struct {
	AllowedOrigins   []string      `config:"allowed_origins"`
	AllowedMethods   []string      `config:"allowed_methods"`
	AllowedHeaders   []string      `config:"allowed_headers"`
	AllowCredentials bool          `config:"allow_credentials"`
	MaxAge           time.Duration `config:"max_age"`
}

// DefaultCORSConfig has CORS disabled but sensible methods and headers.
func DefaultCORSConfig() CORSConfig {
	return CORSConfig{
		AllowedMethods: []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete},
		AllowedHeaders: []string{"Accept", "Authorization", "Content-Type", requestid.Header, "X-CSRF-Token"},
		MaxAge:         5 * time.Minute,
	}
}

// CORS applies the CORS policy, or nothing if no origins are allowed.
// Empty methods or headers fall back to DefaultCORSConfig.
func CORS(cfg CORSConfig) Middleware {
	if len(cfg.AllowedOrigins) == 0 {
		return func(next http.Handler) http.Handler { return next }
	}
	def := DefaultCORSConfig()
	if len(cfg.AllowedMethods) == 0 {
		cfg.AllowedMethods = def.AllowedMethods
	}
	if len(cfg.AllowedHeaders) == 0 {
		cfg.AllowedHeaders = def.AllowedHeaders
	}
	return cors.Handler(cors.Options{
		AllowedOrigins:   cfg.AllowedOrigins,
		AllowedMethods:   cfg.AllowedMethods,
		AllowedHeaders:   cfg.AllowedHeaders,
		ExposedHeaders:   []string{requestid.Header},
		AllowCredentials: cfg.AllowCredentials,
		MaxAge:           int(cfg.MaxAge.Seconds()),
	})
}

// BodyLimit limits request bodies to limit bytes: reading past it (or
// reading a body whose declared length exceeds it) fails with
// *http.MaxBytesError, which Huma and the files module answer with 413.
// A limit <= 0 disables the check. Routes can change it with MaxBody.
func BodyLimit(limit int64) Middleware {
	return func(next http.Handler) http.Handler {
		if limit <= 0 {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Body == nil || r.Body == http.NoBody {
				next.ServeHTTP(w, r)
				return
			}
			b := &limitedBody{w: w, orig: r.Body}
			b.counted = countingReader{r: r.Body, n: &b.read}
			b.setLimit(r.ContentLength, limit)
			r = r.WithContext(context.WithValue(r.Context(), bodyKey{}, b))
			r.Body = b
			next.ServeHTTP(w, r)
		})
	}
}

type bodyKey struct{}

// limitedBody is the body BodyLimit installs. Its limit can change while
// the request is handled, and it counts what was already read, so a new
// limit applies to the whole body even when a middleware has peeked at
// it and put the bytes back in front of it.
type limitedBody struct {
	w       http.ResponseWriter
	orig    io.ReadCloser
	counted countingReader
	read    int64
	cur     io.Reader
}

func (b *limitedBody) setLimit(contentLength, limit int64) {
	switch {
	case limit <= 0:
		b.cur = b.counted
	case contentLength > limit:
		b.cur = tooLarge{limit: limit}
	default:
		b.cur = http.MaxBytesReader(b.w, io.NopCloser(b.counted), max(limit-b.read, 0))
	}
}

func (b *limitedBody) Read(p []byte) (int, error) { return b.cur.Read(p) }
func (b *limitedBody) Close() error               { return b.orig.Close() }

type countingReader struct {
	r io.Reader
	n *int64
}

func (c countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	*c.n += int64(n)
	return n, err
}

func limitBody(w http.ResponseWriter, r *http.Request, body io.ReadCloser, limit int64) io.ReadCloser {
	if limit <= 0 || body == nil || body == http.NoBody {
		return body
	}
	if r.ContentLength > limit {
		return tooLarge{ReadCloser: body, limit: limit}
	}
	return http.MaxBytesReader(w, body, limit)
}

type tooLarge struct {
	io.ReadCloser
	limit int64
}

func (t tooLarge) Read([]byte) (int, error) { return 0, &http.MaxBytesError{Limit: t.limit} }

// MaxBody replaces the server-wide body limit for the routes it wraps,
// e.g. for uploads. A limit <= 0 removes it. Use it before the body is read.
func MaxBody(limit int64) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			SetMaxBody(w, r, limit)
			next.ServeHTTP(w, r)
		})
	}
}

// trustedPeerKey marks a request whose direct peer is a trusted proxy.
type trustedPeerKey struct{}

// FromTrustedProxy reports whether ClientIP found that the request's direct
// peer is one of server.trusted_proxies. Middleware that honours
// client-supplied headers (request IDs, trace context) uses it to decide
// whether to trust them.
func FromTrustedProxy(ctx context.Context) bool {
	trusted, _ := ctx.Value(trustedPeerKey{}).(bool)
	return trusted
}

// SetMaxBody is MaxBody inside a handler: it replaces the body limit of r.
// The new limit counts the whole body, including bytes a middleware has
// already read and put back in front of r.Body, which stays as it is.
func SetMaxBody(w http.ResponseWriter, r *http.Request, limit int64) {
	if b, ok := r.Context().Value(bodyKey{}).(*limitedBody); ok {
		b.setLimit(r.ContentLength, limit)
		return
	}
	r.Body = limitBody(w, r, r.Body, limit)
}

// ClientIP replaces r.RemoteAddr with the client address from
// X-Forwarded-For when the connection comes from a trusted proxy (CIDRs
// or single IPs). It takes the rightmost address that isn't itself a
// trusted proxy, which a client can't spoof. The port becomes 0. It also
// tells RequestID that the peer may set X-Request-Id.
func ClientIP(trusted []string) (Middleware, error) {
	var nets []netip.Prefix
	for _, t := range trusted {
		p, err := netip.ParsePrefix(t)
		if err != nil {
			a, aerr := netip.ParseAddr(t)
			if aerr != nil {
				return nil, fmt.Errorf("trusted proxy %q is not an IP or CIDR", t)
			}
			p = netip.PrefixFrom(a, a.BitLen())
		}
		nets = append(nets, p.Masked())
	}
	isTrusted := func(a netip.Addr) bool {
		a = a.Unmap()
		for _, n := range nets {
			if n.Contains(a) {
				return true
			}
		}
		return false
	}
	return func(next http.Handler) http.Handler {
		if len(nets) == 0 {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			peer, err := netip.ParseAddrPort(r.RemoteAddr)
			if err == nil && isTrusted(peer.Addr()) {
				r = r.WithContext(context.WithValue(r.Context(), trustedPeerKey{}, true))
				hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
				for _, hop := range slices.Backward(hops) {
					a, err := netip.ParseAddr(strings.TrimSpace(hop))
					if err != nil {
						break
					}
					if !isTrusted(a) {
						r.RemoteAddr = netip.AddrPortFrom(a.Unmap(), 0).String()
						break
					}
				}
			}
			next.ServeHTTP(w, r)
		})
	}, nil
}
