package core

import (
	"encoding/json"
	"net/http"
	"runtime"
	"runtime/debug"
	"time"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"

	"github.com/iszla/tegel/core/logging"
	"github.com/iszla/tegel/core/middleware"
	"github.com/iszla/tegel/core/problem"
)

const rootLogger = "root"

func (a *App) managementRouter() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID, middleware.Recover(a.Logger("management")))
	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		problem.Write(w, r, problem.New(http.StatusNotFound, ""))
	})

	r.Method(http.MethodGet, "/health", a.health.ReadyHandler())
	r.Method(http.MethodGet, "/health/live", a.health.LiveHandler())
	r.Method(http.MethodGet, "/health/ready", a.health.ReadyHandler())
	r.Get("/info", a.handleInfo)
	r.Get("/loggers", a.handleLoggers)
	r.Put("/loggers/{name}", a.handleSetLogger)
	r.Delete("/loggers/{name}", a.handleResetLogger)
	if a.mgmt.Pprof {
		r.Mount("/debug", chimw.Profiler())
	}
	for _, f := range a.mgmtRoutes {
		f(r)
	}
	return r
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}

type infoResponse struct {
	Name      string    `json:"name"`
	Version   string    `json:"version"`
	Revision  string    `json:"revision,omitempty"`
	BuildTime string    `json:"build_time,omitempty"`
	Modified  bool      `json:"modified,omitempty"`
	GoVersion string    `json:"go_version"`
	StartedAt time.Time `json:"started_at"`
	Uptime    string    `json:"uptime"`
}

func (a *App) handleInfo(w http.ResponseWriter, _ *http.Request) {
	info := infoResponse{
		Name:      a.Name(),
		Version:   "(devel)",
		GoVersion: runtime.Version(),
		StartedAt: a.started.UTC(),
		Uptime:    time.Since(a.started).Round(time.Second).String(),
	}
	if bi, ok := debug.ReadBuildInfo(); ok {
		if bi.Main.Version != "" {
			info.Version = bi.Main.Version
		}
		for _, s := range bi.Settings {
			switch s.Key {
			case "vcs.revision":
				info.Revision = s.Value
			case "vcs.time":
				info.BuildTime = s.Value
			case "vcs.modified":
				info.Modified = s.Value == "true"
			}
		}
	}
	writeJSON(w, info)
}

func (a *App) handleLoggers(w http.ResponseWriter, _ *http.Request) {
	out := map[string]string{}
	for name, lvl := range a.logging.Levels() {
		if name == "" {
			name = rootLogger
		}
		out[name] = lvl
	}
	writeJSON(w, out)
}

func loggerName(r *http.Request) string {
	name := chi.URLParam(r, "name")
	if name == rootLogger {
		return ""
	}
	return name
}

func (a *App) handleSetLogger(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Level string `json:"level"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		problem.Write(w, r, problem.New(http.StatusBadRequest, "body must be {\"level\": \"debug|info|warn|error\"}"))
		return
	}
	lvl, err := logging.ParseLevel(body.Level)
	if err != nil {
		problem.Write(w, r, problem.New(http.StatusBadRequest, err.Error()))
		return
	}
	name := loggerName(r)
	a.logging.SetLevel(name, lvl)
	a.log.InfoContext(r.Context(), "log level changed", "target", name, "level", lvl.String())
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) handleResetLogger(w http.ResponseWriter, r *http.Request) {
	name := loggerName(r)
	a.logging.ResetLevel(name)
	a.log.InfoContext(r.Context(), "log level reset", "target", name)
	w.WriteHeader(http.StatusNoContent)
}
