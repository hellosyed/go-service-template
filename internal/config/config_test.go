package config

import (
	"log/slog"
	"strings"
	"testing"
	"time"
)

func env(vars map[string]string) func(string) string {
	return func(key string) string { return vars[key] }
}

func TestDefaultsAreValid(t *testing.T) {
	c, err := Load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.Addr != ":8080" || c.LogLevel != slog.LevelInfo || c.ShutdownTimeout < c.RequestTimeout {
		t.Errorf("unexpected defaults: %+v", c)
	}
}

func TestEnvironmentWins(t *testing.T) {
	got, err := Load(env(map[string]string{
		"HTTP_ADDR": "127.0.0.1:9999", "LOG_LEVEL": "debug", "REQUEST_TIMEOUT": "2s", "DRAIN_DELAY": "0s", "SHUTDOWN_TIMEOUT": "3s",
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := Config{
		Addr: "127.0.0.1:9999", LogLevel: slog.LevelDebug,
		RequestTimeout: 2 * time.Second, DrainDelay: 0, ShutdownTimeout: 3 * time.Second,
	}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestEveryMistakeIsReported(t *testing.T) {
	_, err := Load(env(map[string]string{
		"LOG_LEVEL": "loud", "REQUEST_TIMEOUT": "10", "DRAIN_DELAY": "-1s", "SHUTDOWN_TIMEOUT": "0s",
	}))
	if err == nil {
		t.Fatal("no error")
	}
	for _, key := range []string{"LOG_LEVEL", "REQUEST_TIMEOUT", "DRAIN_DELAY", "SHUTDOWN_TIMEOUT"} {
		if !strings.Contains(err.Error(), key) {
			t.Errorf("%s is missing from: %v", key, err)
		}
	}
}

func TestShutdownMustOutlastRequests(t *testing.T) {
	if _, err := Load(env(map[string]string{"REQUEST_TIMEOUT": "30s"})); err == nil {
		t.Error("a request may take 30s and shutdown 20s, but there was no error")
	}
}
