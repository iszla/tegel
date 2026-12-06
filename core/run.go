package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"text/tabwriter"
)

// Run runs the command named on the command line ("serve" by default) until
// SIGINT or SIGTERM, then exits the process with status 1 on error. A
// second signal during the graceful shutdown ends the process at once.
func (a *App) Run() {
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		if _, ok := <-sigs; ok {
			signal.Stop(sigs) // default handling again before shutdown starts
			cancel()
		}
	}()
	err := a.RunContext(ctx)
	signal.Stop(sigs)
	close(sigs)
	cancel()
	_ = a.logging.Close()
	if err != nil {
		fmt.Fprintln(a.opts.stderr, "error:", err)
		os.Exit(1)
	}
}

// RunContext runs the command from the command line until ctx is done.
//
//	serve           start modules and servers (default)
//	config print    show every config value and where it came from
//	<module cmd>    commands registered with App.Command
func (a *App) RunContext(ctx context.Context) error {
	name, args := "serve", []string(nil)
	if len(a.command) > 0 {
		name, args = a.command[0], a.command[1:]
	}
	switch name {
	case "serve":
		return a.serve(ctx)
	case "config":
		if len(args) == 1 && args[0] == "print" {
			return a.printConfig()
		}
		a.usage()
		return errors.New("usage: config print")
	case "help", "-h", "--help":
		a.usage()
		return nil
	}

	a.mu.Lock()
	var cmd *Command
	for i := range a.commands {
		if a.commands[i].Name == name {
			cmd = &a.commands[i]
		}
	}
	a.mu.Unlock()
	if cmd == nil {
		a.usage()
		// A module whose config failed may not have registered its
		// command: show why, not only that the command is missing.
		return errors.Join(a.Err(), fmt.Errorf("unknown command %q", name))
	}
	return a.runCommand(ctx, *cmd, args)
}

func (a *App) serve(ctx context.Context) error {
	if err := a.Start(ctx); err != nil {
		return err
	}
	<-ctx.Done()
	a.log.InfoContext(ctx, "shutting down")
	return a.Stop(context.WithoutCancel(ctx))
}

func (a *App) runCommand(ctx context.Context, cmd Command, args []string) error {
	if err := a.Err(); err != nil {
		return err
	}
	if !cmd.WithHooks {
		return cmd.Run(ctx, args)
	}
	a.mu.Lock()
	a.running = &runState{stopping: make(chan struct{})}
	a.stopping = a.running.stopping
	a.mu.Unlock()
	if err := a.startHooks(ctx, cmd.HooksUntil); err != nil {
		a.running = nil
		return err
	}
	runErr := cmd.Run(ctx, args)
	stopErr := a.Stop(context.WithoutCancel(ctx))
	return errors.Join(runErr, stopErr)
}

func (a *App) printConfig() error {
	tw := tabwriter.NewWriter(a.opts.stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "KEY\tVALUE\tSOURCE")
	for _, e := range a.cfg.Explain() {
		fmt.Fprintf(tw, "%s\t%s\t%s\n", e.Key, e.Value, e.Source)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	return a.Err()
}

func (a *App) usage() {
	w := tabwriter.NewWriter(a.opts.stderr, 0, 4, 2, ' ', 0)
	fmt.Fprintf(w, "usage: %s [--config file.yaml]... [command]\n\ncommands:\n", a.Name())
	fmt.Fprintln(w, "  serve\tstart the service (default)")
	fmt.Fprintln(w, "  config print\tshow effective configuration and sources")
	a.mu.Lock()
	for _, c := range a.commands {
		fmt.Fprintf(w, "  %s\t%s\n", c.Name, c.Usage)
	}
	a.mu.Unlock()
	_ = w.Flush()
}
