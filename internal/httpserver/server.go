// Package httpserver runs the HTTP server, from the first request to the last.
package httpserver

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/hellosyed/go-service-template/internal/config"
	"github.com/hellosyed/go-service-template/internal/health"
)

// Serve answers requests on ln until ctx ends, and then shuts down in this order:
//
//  1. Readiness fails, but requests are still served for the drain delay. Kubernetes
//     sends SIGTERM and tells the load balancers at the same moment, so for a few
//     seconds new requests still arrive.
//  2. The listener closes, and requests that are running get the shutdown timeout.
//  3. What still runs is cut off, and Serve returns an error.
func Serve(ctx context.Context, ln net.Listener, handler http.Handler, h *health.Health, cfg config.Config, log *slog.Logger) error {
	srv := &http.Server{
		Handler:           handler,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       cfg.RequestTimeout,
		// Longer than the handler gets, so that it can still answer that it timed out.
		WriteTimeout: cfg.RequestTimeout + 5*time.Second,
		// Longer than the 60 seconds after which most load balancers drop an idle
		// connection. If the server is the first to drop it, a request can get lost.
		IdleTimeout: 2 * time.Minute,
	}

	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(ln) }()
	log.Info("listening", "addr", ln.Addr().String())

	select {
	case err := <-failed:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}

	log.Info("draining", "delay", cfg.DrainDelay.String())
	h.Drain()
	select {
	case err := <-failed:
		return fmt.Errorf("serve while draining: %w", err)
	case <-time.After(cfg.DrainDelay):
	}

	log.Info("shutting down", "timeout", cfg.ShutdownTimeout.String())
	// ctx is over, but the requests that are running should not be.
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return errors.Join(fmt.Errorf("requests cut off: %w", err), srv.Close())
	}
	return nil
}
