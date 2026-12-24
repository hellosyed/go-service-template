package httpserver

import (
	"context"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"github.com/hellosyed/go-service-template/internal/health"
)

const maxBodyBytes = 1 << 20

// Handler puts the probes next to the routes of the service, and gives the routes what
// every request needs. The probes get no spans, metrics or access log.
//
// The middleware that copies the request (body limit, timeout, tracing) comes first.
// The mux writes the matched route into the request it gets, and the access log and
// otelhttp can only read it if nothing in between made another copy.
func Handler(routes http.Handler, h *health.Health, log *slog.Logger, requestTimeout time.Duration) http.Handler {
	app := recoverPanic(log, routes)
	app = accessLog(log, app)
	app = otelhttp.NewHandler(app, "http.server")
	app = timeout(requestTimeout, app)
	app = http.MaxBytesHandler(app, maxBodyBytes)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /livez", h.Live)
	mux.HandleFunc("GET /readyz", h.Ready)
	mux.Handle("/", app)
	return closeWhenDraining(h, mux)
}

// timeout ends the context of the request. Unlike http.TimeoutHandler it leaves the
// response to the handler, so streaming still works.
func timeout(d time.Duration, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), d)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// closeWhenDraining asks clients with an open connection to make a new one, which
// takes them to an instance that stays.
func closeWhenDraining(h *health.Health, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.Draining() {
			w.Header().Set("Connection", "close")
		}
		next.ServeHTTP(w, r)
	})
}

func accessLog(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &recorder{ResponseWriter: w}
		aborted := true
		defer func() {
			level := slog.LevelInfo
			if aborted || rec.status >= http.StatusInternalServerError {
				level = slog.LevelError
			}
			log.LogAttrs(r.Context(), level, "request",
				slog.String("method", r.Method),
				slog.String("route", r.Pattern),
				slog.String("path", r.URL.Path),
				slog.Int("status", rec.code()),
				slog.Int64("bytes", rec.bytes),
				slog.Float64("duration_ms", float64(time.Since(start).Microseconds())/1000),
				slog.Bool("aborted", aborted),
			)
		}()
		next.ServeHTTP(rec, r)
		aborted = false
	})
}

// recoverPanic turns a panic into a logged 500. If part of the response is already
// out, it breaks the connection instead, so the client doesn't take it for a whole one.
func recoverPanic(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			if v == http.ErrAbortHandler { //nolint:errorlint // net/http compares it the same way
				panic(v)
			}
			log.ErrorContext(r.Context(), "panic", "value", v, "stack", string(debug.Stack()))
			if rec, ok := w.(*recorder); ok && rec.status != 0 {
				panic(http.ErrAbortHandler)
			}
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		}()
		next.ServeHTTP(w, r)
	})
}

// recorder remembers what was sent. Unwrap lets http.ResponseController reach the
// original writer, for flushing and deadlines.
type recorder struct {
	http.ResponseWriter
	status int
	bytes  int64
}

func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func (r *recorder) WriteHeader(status int) {
	if r.status == 0 && status >= http.StatusOK { // 1xx is not the final status
		r.status = status
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *recorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	n, err := r.ResponseWriter.Write(b)
	r.bytes += int64(n)
	return n, err
}

func (r *recorder) code() int {
	if r.status == 0 {
		return http.StatusOK // what net/http sends if the handler wrote nothing
	}
	return r.status
}
