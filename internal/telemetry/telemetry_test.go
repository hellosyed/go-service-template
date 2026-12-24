package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
)

// collector is a stand-in for an OTLP collector that keeps what it gets.
type collector struct {
	*httptest.Server
	mu     sync.Mutex
	bodies map[string]string
}

func newCollector(t *testing.T) *collector {
	c := &collector{bodies: map[string]string{}}
	c.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		c.mu.Lock()
		defer c.mu.Unlock()
		c.bodies[r.URL.Path] += string(body)
		w.Header().Set("Content-Type", "application/x-protobuf")
	}))
	t.Cleanup(c.Close)
	return c
}

func (c *collector) got(path string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.bodies[path]
}

// clearOTel keeps OTEL_* variables of the developer's shell out of the tests.
func clearOTel(t *testing.T) {
	for _, kv := range os.Environ() {
		if key, _, _ := strings.Cut(kv, "="); strings.HasPrefix(key, "OTEL_") {
			t.Setenv(key, "")
		}
	}
}

func work(ctx context.Context, log *slog.Logger) {
	ctx, span := otel.Tracer("test").Start(ctx, "test-span")
	defer span.End()
	log.InfoContext(ctx, "inside")
}

func TestExportsTracesAndMetrics(t *testing.T) {
	clearOTel(t)
	c := newCollector(t)
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", c.URL)

	log := slog.New(slog.DiscardHandler)
	stop, err := Start(t.Context(), os.Getenv, log, "test-service", "v1")
	if err != nil {
		t.Fatal(err)
	}
	work(t.Context(), log)
	if err := stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string][]string{
		"/v1/traces":  {"test-service", "test-span"},
		"/v1/metrics": {"test-service", "go.goroutine.count"},
	} {
		for _, s := range want {
			if !strings.Contains(c.got(path), s) {
				t.Errorf("%s did not get %q", path, s)
			}
		}
	}
}

func TestWithoutEndpointNothingIsSentButLogsHaveTraceIDs(t *testing.T) {
	clearOTel(t)
	var out bytes.Buffer
	log := NewLogger(&out, slog.LevelInfo, "test-service", "v1")
	stop, err := Start(t.Context(), os.Getenv, log, "test-service", "v1")
	if err != nil {
		t.Fatal(err)
	}
	out.Reset()
	work(t.Context(), log)

	var line map[string]any
	if err := json.Unmarshal(out.Bytes(), &line); err != nil {
		t.Fatal(err)
	}
	if id, _ := line["trace_id"].(string); len(id) != 32 {
		t.Errorf("no trace ID in %v", line)
	}
	if line["service"] != "test-service" || line["version"] != "v1" {
		t.Errorf("no service or version in %v", line)
	}

	out.Reset()
	if err := stop(t.Context()); err != nil {
		t.Error(err)
	}
	if out.Len() != 0 {
		t.Errorf("tried to send something: %s", out.String())
	}
}

func TestUnreachableCollectorIsHarmless(t *testing.T) {
	clearOTel(t)
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", gone.URL)

	log := slog.New(slog.DiscardHandler)
	stop, err := Start(t.Context(), os.Getenv, log, "test-service", "v1")
	if err != nil {
		t.Fatalf("the service would not start: %v", err)
	}
	work(t.Context(), log)

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := stop(ctx); err == nil {
		t.Error("lost telemetry was not reported")
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("stopping took %s, far over its timeout", took)
	}
}

func TestExports(t *testing.T) {
	for _, tc := range []struct {
		name    string
		env     map[string]string
		want    bool
		wantErr bool
	}{
		{name: "nothing set"},
		{name: "endpoint", env: map[string]string{"OTEL_EXPORTER_OTLP_ENDPOINT": "http://c:4318"}, want: true},
		{name: "endpoint for this signal", env: map[string]string{"OTEL_EXPORTER_OTLP_TRACES_ENDPOINT": "http://c:4318"}, want: true},
		{name: "endpoint for the other signal", env: map[string]string{"OTEL_EXPORTER_OTLP_METRICS_ENDPOINT": "http://c:4318"}},
		{name: "disabled", env: map[string]string{"OTEL_EXPORTER_OTLP_ENDPOINT": "http://c:4318", "OTEL_SDK_DISABLED": "true"}},
		{name: "gRPC", env: map[string]string{"OTEL_EXPORTER_OTLP_ENDPOINT": "http://c:4317", "OTEL_EXPORTER_OTLP_PROTOCOL": "grpc"}, wantErr: true},
		{name: "gRPC without endpoint", env: map[string]string{"OTEL_EXPORTER_OTLP_PROTOCOL": "grpc"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := exports(func(key string) string { return tc.env[key] }, "TRACES")
			if got != tc.want || (err != nil) != tc.wantErr {
				t.Errorf("got %v, %v", got, err)
			}
		})
	}
}
