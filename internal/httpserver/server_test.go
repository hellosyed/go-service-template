package httpserver

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/hellosyed/go-service-template/internal/config"
	"github.com/hellosyed/go-service-template/internal/health"
)

var quiet = slog.New(slog.DiscardHandler)

// logBuffer is a log that can be read while the server writes to it.
type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *logBuffer) lines(t *testing.T) []map[string]any {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	var lines []map[string]any
	for line := range strings.Lines(b.buf.String()) {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("not JSON: %s", line)
		}
		lines = append(lines, m)
	}
	return lines
}

type running struct {
	url    string
	health *health.Health
	stop   context.CancelFunc
	done   chan error
}

func start(t *testing.T, cfg config.Config, routes http.Handler) running {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	t.Cleanup(stop)
	r := running{url: "http://" + ln.Addr().String(), health: health.New(quiet, nil), stop: stop, done: make(chan error, 1)}
	go func() {
		r.done <- Serve(ctx, ln, Handler(routes, r.health, quiet, cfg.RequestTimeout), r.health, cfg, quiet)
	}()
	return r
}

type reply struct {
	status  int
	body    string
	closing bool // the server asked for a new connection next time
}

func get(t *testing.T, url string) (reply, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return reply{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	return reply{resp.StatusCode, string(body), resp.Close}, err
}

func TestShutdownDrainsAndThenFinishesRunningRequests(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /slow", func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-release
		if r.Context().Err() != nil {
			t.Error("shutdown cancelled the request")
		}
		_, _ = io.WriteString(w, "finished")
	})
	mux.HandleFunc("GET /fast", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "fast") })
	s := start(t, config.Config{RequestTimeout: 30 * time.Second, DrainDelay: time.Second, ShutdownTimeout: 30 * time.Second}, mux)

	slow := make(chan string, 1)
	go func() {
		got, err := get(t, s.url+"/slow")
		slow <- got.body
		if err != nil {
			t.Errorf("the running request failed: %v", err)
		}
	}()
	<-entered
	s.stop()
	for !s.health.Draining() {
		time.Sleep(time.Millisecond)
	}

	// Draining: not ready, but new requests are still served.
	got, err := get(t, s.url+"/readyz")
	if err != nil || got.status != http.StatusServiceUnavailable {
		t.Errorf("readyz while draining: %v, %v", got, err)
	}
	got, err = get(t, s.url+"/fast")
	if err != nil || got.body != "fast" {
		t.Fatalf("a new request while draining: %v, %v", got, err)
	}
	if !got.closing {
		t.Error("the client was not told to close its connection")
	}

	// Shutting down: the port is closed, but the slow request still runs.
	for {
		if _, err := get(t, s.url+"/fast"); err != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	select {
	case err := <-s.done:
		t.Fatalf("stopped with a request still running: %v", err)
	default:
	}
	close(release)
	if body := <-slow; body != "finished" {
		t.Errorf("the running request got %q", body)
	}
	if err := <-s.done; err != nil {
		t.Errorf("shutdown failed: %v", err)
	}
}

func TestShutdownGivesUpAfterItsTimeout(t *testing.T) {
	entered := make(chan struct{})
	routes := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		close(entered)
		<-r.Context().Done()
	})
	s := start(t, config.Config{RequestTimeout: time.Minute, ShutdownTimeout: 50 * time.Millisecond}, routes)
	go func() { _, _ = get(t, s.url) }()
	<-entered
	s.stop()
	if err := <-s.done; !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("got %v", err)
	}
}

func TestRequestsAreLoggedAndTracedByRoute(t *testing.T) {
	spans := tracetest.NewSpanRecorder()
	before := otel.GetTracerProvider()
	otel.SetTracerProvider(trace.NewTracerProvider(trace.WithSpanProcessor(spans)))
	t.Cleanup(func() { otel.SetTracerProvider(before) })

	mux := http.NewServeMux()
	mux.HandleFunc("GET /items/{id}", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
		_, _ = io.WriteString(w, "short")
	})
	var logs logBuffer
	h := Handler(mux, health.New(quiet, nil), slog.New(slog.NewJSONHandler(&logs, nil)), time.Second)
	for _, path := range []string{"/livez", "/readyz", "/items/42"} {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody))
	}

	lines := logs.lines(t)
	if len(lines) != 1 {
		t.Fatalf("want one line, for the item and not for the probes, got %v", lines)
	}
	for key, want := range map[string]any{
		"route": "GET /items/{id}", "path": "/items/42", "status": float64(http.StatusTeapot), "bytes": float64(5), "aborted": false,
	} {
		if lines[0][key] != want {
			t.Errorf("%s is %v, want %v", key, lines[0][key], want)
		}
	}
	ended := spans.Ended()
	if len(ended) != 1 || ended[0].Name() != "GET /items/{id}" {
		t.Errorf("want one span named after the route, got %v", ended)
	}
}

func TestPanicBecomes500(t *testing.T) {
	var logs logBuffer
	routes := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") })
	h := Handler(routes, health.New(quiet, nil), slog.New(slog.NewJSONHandler(&logs, nil)), time.Second)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody))

	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "boom") {
		t.Errorf("got %d %s", rec.Code, rec.Body)
	}
	lines := logs.lines(t)
	if len(lines) != 2 || lines[0]["value"] != "boom" || lines[1]["status"] != float64(http.StatusInternalServerError) {
		t.Errorf("want the panic and the request, got %v", lines)
	}
}

func TestPanicAfterTheFirstBytesBreaksTheConnection(t *testing.T) {
	routes := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "half")
		_ = http.NewResponseController(w).Flush()
		panic("boom")
	})
	srv := httptest.NewUnstartedServer(Handler(routes, health.New(quiet, nil), quiet, time.Second))
	srv.Config.ErrorLog = slog.NewLogLogger(slog.DiscardHandler, slog.LevelInfo)
	srv.Start()
	defer srv.Close()
	if got, err := get(t, srv.URL); err == nil {
		t.Errorf("the client took %q for a whole response", got.body)
	}
}

func TestStreamingReachesTheClientAtOnce(t *testing.T) {
	release := make(chan struct{})
	routes := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "first\n")
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Error(err)
		}
		<-release
	})
	srv := httptest.NewServer(Handler(routes, health.New(quiet, nil), quiet, time.Minute))
	defer srv.Close()
	defer close(release)
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL, http.NoBody)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if line, err := bufio.NewReader(resp.Body).ReadString('\n'); err != nil || line != "first\n" {
		t.Errorf("got %q, %v", line, err)
	}
}

func TestLimits(t *testing.T) {
	var ctxErr, bodyErr error
	mux := http.NewServeMux()
	mux.HandleFunc("GET /wait", func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
		ctxErr = r.Context().Err()
	})
	mux.HandleFunc("POST /upload", func(_ http.ResponseWriter, r *http.Request) { _, bodyErr = io.ReadAll(r.Body) })
	h := Handler(mux, health.New(quiet, nil), quiet, 20*time.Millisecond)

	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/wait", http.NoBody))
	if !errors.Is(ctxErr, context.DeadlineExceeded) {
		t.Errorf("the request timeout gave %v", ctxErr)
	}
	big := bytes.NewReader(make([]byte, maxBodyBytes+1))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/upload", big))
	if _, ok := errors.AsType[*http.MaxBytesError](bodyErr); !ok {
		t.Errorf("a body over the limit gave %v", bodyErr)
	}
}
