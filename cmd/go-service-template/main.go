// Command go-service-template is a small HTTP service.
package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/hellosyed/go-service-template/internal/config"
	"github.com/hellosyed/go-service-template/internal/health"
	"github.com/hellosyed/go-service-template/internal/hello"
	"github.com/hellosyed/go-service-template/internal/httpserver"
	"github.com/hellosyed/go-service-template/internal/telemetry"
)

const (
	service = "go-service-template"

	// flushTimeout is how long the last traces and metrics get. The Helm chart allows
	// for it in the grace period of the pod.
	flushTimeout = 5 * time.Second
)

// version is set when the binary is built, see the Makefile and the Dockerfile.
var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	// From the first signal on, a second one ends the process at once.
	context.AfterFunc(ctx, stop)

	if err := run(ctx, os.Getenv, os.Stdout); err != nil {
		telemetry.NewLogger(os.Stderr, slog.LevelError, service, version).Error("failed", "error", err)
		os.Exit(1)
	}
}

// run is main without the globals, so that tests can call it.
func run(ctx context.Context, getenv func(string) string, stdout io.Writer) error {
	cfg, err := config.Load(getenv)
	if err != nil {
		return fmt.Errorf("bad configuration: %w", err)
	}
	log := telemetry.NewLogger(stdout, cfg.LogLevel, service, version)

	stopTelemetry, err := telemetry.Start(ctx, getenv, log, service, version)
	if err != nil {
		return err
	}
	defer func() {
		flushCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), flushTimeout)
		defer cancel()
		// Lost telemetry is no reason to report a failed shutdown.
		if err := stopTelemetry(flushCtx); err != nil {
			log.Warn("telemetry not flushed", "error", err)
		}
		log.Info("stopped")
	}()

	// Add a check for each thing without which this instance can't work, for example
	// {"database": db.PingContext}. Leave out what every instance shares and what the
	// service can do without: if it fails, all instances stop getting traffic at once.
	ready := health.New(log, map[string]health.Check{})

	handler := httpserver.Handler(hello.Routes(log), ready, log, cfg.RequestTimeout)

	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.Addr)
	if err != nil {
		return err
	}
	return httpserver.Serve(ctx, ln, handler, ready, cfg, log)
}
