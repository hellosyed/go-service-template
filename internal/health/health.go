// Package health answers the liveness and readiness probes.
package health

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

// checkTimeout is shorter than the readiness probe's own timeout in the Helm chart,
// so a slow check gives an answer that says which check it was.
const checkTimeout = 2 * time.Second

// Check returns an error while something this instance needs is missing. It has to
// stop when its context ends.
type Check func(context.Context) error

// Health knows whether this instance should get traffic.
type Health struct {
	log      *slog.Logger
	checks   map[string]Check
	draining atomic.Bool
}

// New takes the readiness checks by name. With none, the service is ready until it
// drains.
func New(log *slog.Logger, checks map[string]Check) *Health {
	return &Health{log: log, checks: checks}
}

// Drain makes the service not ready, for good. It stays alive.
func (h *Health) Drain() { h.draining.Store(true) }

// Draining reports whether Drain was called.
func (h *Health) Draining() bool { return h.draining.Load() }

// Live answers 200 for as long as the process can answer at all. It looks at nothing
// else, because the only cure Kubernetes has for a failure is a restart.
func (h *Health) Live(w http.ResponseWriter, _ *http.Request) {
	write(w, http.StatusOK, map[string]any{"status": "ok"})
}

// Ready answers 200 if every check passes, and 503 if one fails or the service is
// draining. The reasons go to the log and not to the caller.
func (h *Health) Ready(w http.ResponseWriter, r *http.Request) {
	if h.Draining() {
		write(w, http.StatusServiceUnavailable, map[string]any{"status": "draining"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), checkTimeout)
	defer cancel()

	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		results = make(map[string]string, len(h.checks))
		status  = http.StatusOK
		word    = "ok"
	)
	for name, check := range h.checks {
		wg.Go(func() {
			err := check(ctx)
			mu.Lock()
			defer mu.Unlock()
			results[name] = "ok"
			if err != nil {
				h.log.WarnContext(ctx, "readiness check failed", "check", name, "error", err)
				results[name], status, word = "failed", http.StatusServiceUnavailable, "failed"
			}
		})
	}
	wg.Wait()
	write(w, status, map[string]any{"status": word, "checks": results})
}

func write(w http.ResponseWriter, status int, body map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body) // the caller may be gone
}
