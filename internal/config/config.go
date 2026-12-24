// Package config reads the settings of the service from the environment.
//
// The OTEL_* variables are not here: the OpenTelemetry SDK reads those itself.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"time"
)

// Config holds every setting. The zero value is not useful, call Load.
type Config struct {
	Addr     string     // HTTP_ADDR
	LogLevel slog.Level // LOG_LEVEL: debug, info, warn or error

	// RequestTimeout is how long a handler gets before its context ends.
	RequestTimeout time.Duration // REQUEST_TIMEOUT

	// DrainDelay is how long the service keeps serving after SIGTERM, so that load
	// balancers can notice that it is no longer ready.
	DrainDelay time.Duration // DRAIN_DELAY

	// ShutdownTimeout is how long requests get to finish after the drain delay.
	ShutdownTimeout time.Duration // SHUTDOWN_TIMEOUT
}

// Load reads the settings through getenv, normally os.Getenv. An empty variable
// means the default. The error names every bad variable, not only the first.
func Load(getenv func(string) string) (Config, error) {
	c := Config{
		Addr:            ":8080",
		LogLevel:        slog.LevelInfo,
		RequestTimeout:  10 * time.Second,
		DrainDelay:      5 * time.Second,
		ShutdownTimeout: 20 * time.Second,
	}
	var errs []error

	if v := getenv("HTTP_ADDR"); v != "" {
		c.Addr = v
	}
	if v := getenv("LOG_LEVEL"); v != "" {
		if err := c.LogLevel.UnmarshalText([]byte(v)); err != nil {
			errs = append(errs, fmt.Errorf("LOG_LEVEL: %w", err))
		}
	}
	duration := func(key string, d *time.Duration, lowest time.Duration) {
		v := getenv(key)
		if v == "" {
			return
		}
		parsed, err := time.ParseDuration(v)
		switch {
		case err != nil:
			errs = append(errs, fmt.Errorf("%s: %w", key, err))
		case parsed < lowest:
			errs = append(errs, fmt.Errorf("%s: %s is less than %s", key, parsed, lowest))
		default:
			*d = parsed
		}
	}
	duration("REQUEST_TIMEOUT", &c.RequestTimeout, time.Millisecond)
	duration("DRAIN_DELAY", &c.DrainDelay, 0)
	duration("SHUTDOWN_TIMEOUT", &c.ShutdownTimeout, time.Millisecond)

	if len(errs) == 0 && c.ShutdownTimeout < c.RequestTimeout {
		errs = append(errs, fmt.Errorf("SHUTDOWN_TIMEOUT: %s would cut off requests, which may take REQUEST_TIMEOUT, %s",
			c.ShutdownTimeout, c.RequestTimeout))
	}
	return c, errors.Join(errs...)
}
