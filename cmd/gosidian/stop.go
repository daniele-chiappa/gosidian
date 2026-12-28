package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
)

// stopOnSignals returns a context that ends at the first interrupt or
// SIGTERM, for the shutdown to begin. A second one ends the process at once
// with exit code 1, and the log says what it did not wait for, as waiting
// gives it: the push of the last commit may take minutes. It leaves what a
// SIGKILL leaves, and no more: the files are replaced whole, SQLite takes
// its log up again, and git, a process of its own, ends its commit or push
// by itself unless the container goes with gosidian.
func stopOnSignals(waiting func() string) context.Context {
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-signals
		cancel()
		again := <-signals
		slog.Warn("second signal (" + again.String() + "): ending now, without waiting for " + waiting())
		os.Exit(1)
	}()
	return ctx
}
