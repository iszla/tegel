package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"html/template"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/iszla/tegel/modules/sse"
)

//go:embed page.html
var pageHTML string

type options struct {
	Password     string
	Every        time.Duration // between figures; default 1s
	RecheckEvery time.Duration // default 5s
	Stopping     <-chan struct{}
	Log          *slog.Logger
}

type server struct {
	p    *process
	o    options
	page *template.Template

	mu       sync.Mutex
	sessions map[string]bool
}

func newServer(p *process, o options) http.Handler {
	if o.Every <= 0 {
		o.Every = time.Second
	}
	if o.RecheckEvery <= 0 {
		o.RecheckEvery = 5 * time.Second
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	s := &server{p: p, o: o, page: template.Must(template.New("page").Parse(pageHTML)), sessions: map[string]bool{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.home)
	mux.HandleFunc("POST /login", s.login)
	mux.HandleFunc("POST /logout", s.logout)
	mux.HandleFunc("GET /stream", s.stream)
	mux.Handle("GET /browser/", http.FileServerFS(sse.Browser))
	return mux
}

func (s *server) stream(w http.ResponseWriter, r *http.Request) {
	if !s.signedIn(r) {
		http.Error(w, "sign in", http.StatusUnauthorized)
		return
	}
	st, err := sse.Open(w, r, sse.Options{
		Stopping:     s.o.Stopping,
		RecheckEvery: s.o.RecheckEvery,
		Recheck:      func(context.Context) (bool, error) { return s.signedIn(r), nil },
	})
	if err != nil {
		s.o.Log.ErrorContext(r.Context(), "can't stream", "err", err)
		http.Error(w, "can't stream", http.StatusInternalServerError)
		return
	}
	defer st.Close()

	// Lines have their number as ID, so a page that lost its connection
	// gets those it missed. Figures have none: only the latest matters.
	last, _ := strconv.Atoi(st.LastEventID())
	figures := time.NewTicker(s.o.Every)
	defer figures.Stop()
	_ = st.Send("usage", s.p.usage()) // Done tells if it failed
	for {
		lines, more, over := s.p.log.after(last)
		for _, l := range lines {
			if st.SendMessage(sse.Message{ID: strconv.Itoa(l.N), Event: "log", Data: l}) != nil {
				return
			}
			last = l.N
		}
		if over {
			_ = st.Send("exit", s.p.result)
			_ = st.End()
			return
		}
		select {
		case <-st.Done():
			return
		case <-more:
		case <-figures.C:
			_ = st.Send("usage", s.p.usage())
		}
	}
}

const cookieName = "process_session"

func (s *server) signedIn(r *http.Request) bool {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessions[c.Value]
}

func (s *server) home(w http.ResponseWriter, r *http.Request) { s.render(w, r, http.StatusOK, false) }

func (s *server) render(w http.ResponseWriter, r *http.Request, status int, wrong bool) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	err := s.page.Execute(w, map[string]any{
		"SignedIn": s.signedIn(r), "Wrong": wrong, "Command": strings.Join(s.p.cmd.Args, " "),
	})
	if err != nil {
		s.o.Log.WarnContext(r.Context(), "page", "err", err)
	}
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if subtle.ConstantTimeCompare([]byte(r.PostFormValue("password")), []byte(s.o.Password)) != 1 {
		s.render(w, r, http.StatusUnauthorized, true)
		return
	}
	token := rand.Text()
	s.mu.Lock()
	s.sessions[token] = true
	s.mu.Unlock()
	s.setCookie(w, r, token, 0)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		s.mu.Lock()
		delete(s.sessions, c.Value)
		s.mu.Unlock()
	}
	s.setCookie(w, r, "", -1)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *server) setCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // Secure would lock out plain http on localhost
		Name: cookieName, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil,
	})
}
