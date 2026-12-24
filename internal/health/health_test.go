package health

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func get(t *testing.T, h http.HandlerFunc) (status int, body string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody))
	return rec.Code, rec.Body.String()
}

func TestReadyWithPassingChecks(t *testing.T) {
	h := New(slog.New(slog.DiscardHandler), map[string]Check{"db": func(context.Context) error { return nil }})
	if status, body := get(t, h.Ready); status != http.StatusOK || !strings.Contains(body, `"db":"ok"`) {
		t.Errorf("got %d %s", status, body)
	}
}

func TestFailedCheckHidesTheReasonFromTheCaller(t *testing.T) {
	var logs bytes.Buffer
	h := New(slog.New(slog.NewTextHandler(&logs, nil)), map[string]Check{
		"db":    func(context.Context) error { return errors.New("dial db.internal: refused") },
		"cache": func(context.Context) error { return nil },
	})
	status, body := get(t, h.Ready)
	if status != http.StatusServiceUnavailable || !strings.Contains(body, `"db":"failed"`) || !strings.Contains(body, `"cache":"ok"`) {
		t.Errorf("got %d %s", status, body)
	}
	if strings.Contains(body, "db.internal") {
		t.Errorf("the response gives the reason away: %s", body)
	}
	if !strings.Contains(logs.String(), "db.internal") {
		t.Errorf("the log lacks the reason: %s", logs.String())
	}
	if status, _ := get(t, h.Live); status != http.StatusOK {
		t.Errorf("a failed readiness check changed liveness to %d", status)
	}
}

func TestSlowCheckTimesOut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := New(slog.New(slog.DiscardHandler), map[string]Check{
			"slow": func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() },
		})
		start := time.Now()
		if status, _ := get(t, h.Ready); status != http.StatusServiceUnavailable {
			t.Errorf("got %d", status)
		}
		if took := time.Since(start); took != checkTimeout {
			t.Errorf("took %s, want %s", took, checkTimeout)
		}
	})
}

func TestDrainingIsAliveButNotReady(t *testing.T) {
	h := New(slog.New(slog.DiscardHandler), nil)
	if status, _ := get(t, h.Ready); status != http.StatusOK {
		t.Fatalf("got %d before draining", status)
	}
	h.Drain()
	if status, _ := get(t, h.Ready); status != http.StatusServiceUnavailable {
		t.Errorf("ready while draining: %d", status)
	}
	if status, _ := get(t, h.Live); status != http.StatusOK {
		t.Errorf("not alive while draining: %d", status)
	}
}
