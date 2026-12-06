package core

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/core/middleware"
	"github.com/iszla/tegel/core/problem"
)

type runState struct {
	hooks    []Hook // started hooks, in start order
	servers  []*runningServer
	stopping chan struct{}
}

type runningServer struct {
	name string
	srv  *http.Server
	ln   net.Listener
	done chan struct{}
}

// Handler returns the main HTTP handler: default middleware, module
// middleware and routes, plus management routes when they share the port.
func (a *App) Handler() http.Handler {
	a.build()
	return a.mainHandler
}

func (a *App) build() {
	a.buildOnce.Do(func() {
		a.mu.Lock()
		defer a.mu.Unlock()

		r := chi.NewRouter()
		clientIP, _ := middleware.ClientIP(a.server.TrustedProxies) // validated by Bind
		r.Use(clientIP)
		r.Use(a.wrappers...)
		r.Use(
			middleware.RequestID,
			// Recover inside AccessLog, so panics get an access record.
			middleware.AccessLog(a.Logger("http.access")),
			middleware.Recover(a.Logger("http")),
			middleware.SecurityHeaders(a.server.HSTSMaxAge),
			middleware.CORS(a.server.CORS),
			middleware.BodyLimit(a.server.MaxBodyBytes),
		)
		r.Use(a.middlewares...)
		r.NotFound(func(w http.ResponseWriter, r *http.Request) {
			problem.Write(w, r, problem.New(http.StatusNotFound, ""))
		})
		r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
			problem.Write(w, r, problem.New(http.StatusMethodNotAllowed, ""))
		})
		for _, f := range a.routes {
			f(r)
		}

		if a.mgmt.Enabled {
			a.mgmtHandler = a.managementRouter()
			if a.mgmt.Addr == "" {
				r.Mount(a.mgmt.BasePath, a.mgmtHandler)
			}
		}
		a.mainHandler = r
	})
}

// Start starts module hooks in order, then the servers, then reports ready.
// It returns every construction error first, without starting anything.
func (a *App) Start(ctx context.Context) error {
	if err := a.Err(); err != nil {
		return err
	}
	a.build()
	a.mu.Lock()
	// Keep a channel handed out before Start (constructors may take it);
	// after a Stop it is closed, so a restart gets a new one.
	stopping := a.stopping
	if stopping == nil || closed(stopping) {
		stopping = make(chan struct{})
	}
	a.running = &runState{stopping: stopping}
	a.stopping = stopping
	a.mu.Unlock()
	if err := a.startHooks(ctx, ""); err != nil {
		return err
	}

	if err := a.listen(ctx, "http", a.server.Addr, a.mainHandler, a.server.TLS); err != nil {
		_ = a.Stop(ctx)
		return err
	}
	if a.mgmt.Enabled && a.mgmt.Addr != "" {
		if err := a.listen(ctx, "management", a.mgmt.Addr, a.mgmtHandler, TLSConfig{}); err != nil {
			_ = a.Stop(ctx)
			return err
		}
	}
	a.health.SetReady(true)
	a.log.InfoContext(ctx, "started", "app", a.Name(), "addr", a.Addr(), "management_addr", a.ManagementAddr())
	return nil
}

// startHooks starts the hooks in order: all of them, or with until only
// those up to and including the first hook named until.
func (a *App) startHooks(ctx context.Context, until string) error {
	a.mu.Lock()
	hooks := append([]Hook(nil), a.hooks...)
	a.mu.Unlock()
	if until != "" {
		i := slices.IndexFunc(hooks, func(h Hook) bool { return h.Name == until })
		if i < 0 {
			return fmt.Errorf("no hook named %q to start until", until)
		}
		hooks = hooks[:i+1]
	}
	for _, h := range hooks {
		if h.Start != nil {
			if err := h.Start(ctx); err != nil {
				return errors.Join(fmt.Errorf("start %s: %w", h.Name, err), a.stopHooks(ctx))
			}
		}
		a.running.hooks = append(a.running.hooks, h)
	}
	return nil
}

func (a *App) stopHooks(ctx context.Context) error {
	var errs []error
	for _, h := range slices.Backward(a.running.hooks) {
		if h.Stop != nil {
			if err := h.Stop(ctx); err != nil {
				errs = append(errs, fmt.Errorf("stop %s: %w", h.Name, err))
			}
		}
	}
	a.running.hooks = nil
	return errors.Join(errs...)
}

func closed(ch chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

func (a *App) listen(ctx context.Context, name, addr string, h http.Handler, tlsCfg TLSConfig) error {
	// Load the certificate before binding, so a bad one fails Start rather
	// than leaving a port that never answers.
	var certs []tls.Certificate
	if tlsCfg.CertFile != "" {
		cert, err := tls.LoadX509KeyPair(tlsCfg.CertFile, tlsCfg.KeyFile)
		if err != nil {
			return fmt.Errorf("%s server: tls: %w", name, err)
		}
		certs = []tls.Certificate{cert}
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("%s server: %w", name, err)
	}
	var protocols http.Protocols
	protocols.SetHTTP1(true)
	if tlsCfg.CertFile != "" {
		protocols.SetHTTP2(true)
	} else {
		protocols.SetUnencryptedHTTP2(true) // h2c: gRPC/Connect without TLS behind a proxy
	}
	srv := &http.Server{
		Handler:           h,
		Protocols:         &protocols,
		ReadHeaderTimeout: a.server.ReadHeaderTimeout,
		ReadTimeout:       a.server.ReadTimeout,
		WriteTimeout:      a.server.WriteTimeout,
		IdleTimeout:       a.server.IdleTimeout,
		ErrorLog:          slog.NewLogLogger(a.Logger("http.server").Handler(), slog.LevelWarn),
	}
	if certs != nil {
		srv.TLSConfig = &tls.Config{Certificates: certs, MinVersion: tls.VersionTLS12}
	}
	rs := &runningServer{name: name, srv: srv, ln: ln, done: make(chan struct{})}
	go func() {
		defer close(rs.done)
		var err error
		if tlsCfg.CertFile != "" {
			err = srv.ServeTLS(ln, "", "")
		} else {
			err = srv.Serve(ln)
		}
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			a.log.ErrorContext(context.WithoutCancel(ctx), "server stopped unexpectedly", "server", name, "error", err)
		}
	}()
	a.running.servers = append(a.running.servers, rs)
	return nil
}

// Stopping returns a channel that closes when Stop begins, before the
// servers shut down. Long-lived handlers (streams) select on it and return,
// or graceful shutdown waits for them until its timeout.
func (a *App) Stopping() <-chan struct{} {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.stopping == nil {
		a.stopping = make(chan struct{})
	}
	return a.stopping
}

// Stop turns readiness off, waits the drain delay, shuts the servers down
// gracefully and stops module hooks in reverse order. Servers still busy
// after shutdown_timeout are closed, cancelling their requests' contexts;
// the hooks then get a shutdown_timeout of their own. It is safe to call
// more than once.
func (a *App) Stop(ctx context.Context) error {
	if a.running == nil {
		return nil
	}
	close(a.running.stopping)
	a.health.SetReady(false)
	if a.server.DrainDelay > 0 && len(a.running.servers) > 0 {
		select {
		case <-time.After(a.server.DrainDelay):
		case <-ctx.Done():
		}
	}
	drainCtx, cancel := context.WithTimeout(ctx, a.server.ShutdownTimeout)
	defer cancel()

	var errs []error
	for _, rs := range a.running.servers {
		if err := rs.srv.Shutdown(drainCtx); err != nil {
			errs = append(errs, fmt.Errorf("shutdown %s server: %w", rs.name, err))
			_ = rs.srv.Close() // handlers that ignored Stopping see their context end
		}
		<-rs.done
	}
	a.running.servers = nil
	// A drain that used up its time must not leave the hooks (flushing
	// telemetry, closing pools) an expired context.
	hookCtx, cancelHooks := context.WithTimeout(ctx, a.server.ShutdownTimeout)
	defer cancelHooks()
	errs = append(errs, a.stopHooks(hookCtx))
	a.running = nil
	a.log.InfoContext(ctx, "stopped")
	return errors.Join(errs...)
}

// Addr is the main server's listen address once started, else "".
func (a *App) Addr() string { return a.addrOf("http") }

// ManagementAddr is the management listener's address once started, or ""
// if it is disabled or shares the main port.
func (a *App) ManagementAddr() string { return a.addrOf("management") }

func (a *App) addrOf(name string) string {
	if a.running == nil {
		return ""
	}
	for _, rs := range a.running.servers {
		if rs.name == name {
			return rs.ln.Addr().String()
		}
	}
	return ""
}
