// Command process runs a command and shows it on a web page while it works:
// its use of memory and CPU every second, and what it writes, line by line.
// It uses modules/sse and otherwise only the standard library.
//
//	go run . ping localhost
package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(log, os.Args[1:]); err != nil {
		log.Error("stopped", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger, args []string) error {
	if len(args) == 0 {
		return errors.New("say what to run, e.g. go run . ping localhost")
	}
	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = "localhost:8091"
	}
	password := os.Getenv("PASSWORD")
	if password == "" {
		password = rand.Text()
		fmt.Fprintln(os.Stderr, "Password for this run:", password)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	p, err := watch(exec.CommandContext(ctx, args[0], args[1:]...), log) //nolint:gosec // running what the user asks for is the point
	if err != nil {
		return err
	}
	// Streams listen to ctx: Shutdown waits for them, so they must end first.
	h := newServer(p, options{Password: password, Stopping: ctx.Done(), Log: log})
	srv := &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second}
	down := make(chan error, 1)
	go func() {
		<-ctx.Done()
		limit, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		down <- srv.Shutdown(limit)
	}()
	log.Info("listening", "url", "http://"+addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return <-down
}
