// Command tracker-app is a sample tracker app: it listens to the
// tracker's webhooks and links pull requests mentioned in comments back
// to their tasks as remote links. It uses only the public HTTP API and
// the standard library, as a third party's app would.
//
// Install it in the tracker (Admin › Apps & webhooks) with the member
// role, its webhook URL (http://<host>:8090/hook) and the event
// comment.created, then run it with the token and secret shown once:
//
//	TRACKER_URL=http://localhost:8080 TRACKER_TOKEN=... WEBHOOK_SECRET=whsec_... go run .
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(log); err != nil {
		log.Error("stopped", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg := config{
		Addr:     env("ADDR", ":8090"),
		Tracker:  os.Getenv("TRACKER_URL"),
		Token:    os.Getenv("TRACKER_TOKEN"),
		Secret:   os.Getenv("WEBHOOK_SECRET"),
		PullHost: env("PR_HOST", "github.com"),
	}
	if cfg.Tracker == "" || cfg.Token == "" || cfg.Secret == "" {
		return errors.New("set TRACKER_URL, TRACKER_TOKEN and WEBHOOK_SECRET")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	srv := &http.Server{Addr: cfg.Addr, Handler: newApp(cfg, http.DefaultClient, log), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	log.Info("listening", "addr", cfg.Addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
