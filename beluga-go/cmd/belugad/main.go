// Command belugad runs a Beluga peer node and serves the local API (spec/local-api.md). The node itself is
// internal/daemon, which the desktop app also runs from its own binary.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/marinohq/beluga/beluga-go/internal/daemon"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := daemon.Run(ctx, os.Args[1:]); err != nil {
		slog.Error("belugad exited", "err", err)
		stop()
		os.Exit(daemon.ExitCode(err))
	}
}
