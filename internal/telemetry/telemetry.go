// Package telemetry sets up logs, traces and metrics.
package telemetry

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"go.opentelemetry.io/contrib/instrumentation/runtime"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	"go.opentelemetry.io/otel/sdk/trace"
)

// Start sets up the global OpenTelemetry providers. The returned function sends what
// is still in memory and stops them.
//
// Traces and metrics are exported only if the standard OTEL_EXPORTER_OTLP_ENDPOINT, or
// the variant for one signal, is set. Without it nothing is sent, but requests still
// get trace IDs, so logs can be matched and callers' trace IDs are passed on. An
// unreachable collector costs log lines and lost telemetry, never requests.
func Start(ctx context.Context, getenv func(string) string, log *slog.Logger, service, version string) (stop func(context.Context) error, err error) {
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) {
		log.Warn("telemetry error", "error", err)
	}))
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))

	// Later options win, so OTEL_SERVICE_NAME and OTEL_RESOURCE_ATTRIBUTES do.
	res, err := resource.New(ctx,
		resource.WithTelemetrySDK(),
		resource.WithAttributes(attribute.String("service.name", service), attribute.String("service.version", version)),
		resource.WithFromEnv(),
	)
	if err != nil {
		return nil, fmt.Errorf("telemetry resource: %w", err)
	}

	traceOpts := []trace.TracerProviderOption{trace.WithResource(res)}
	exportTraces, err := exports(getenv, "TRACES")
	if err != nil {
		return nil, err
	}
	if exportTraces {
		exporter, err := otlptracehttp.New(ctx)
		if err != nil {
			return nil, fmt.Errorf("trace exporter: %w", err)
		}
		traceOpts = append(traceOpts, trace.WithBatcher(exporter))
	}
	tracer := trace.NewTracerProvider(traceOpts...)

	metricOpts := []metric.Option{metric.WithResource(res)}
	exportMetrics, err := exports(getenv, "METRICS")
	if err != nil {
		return nil, err
	}
	if exportMetrics {
		exporter, err := otlpmetrichttp.New(ctx)
		if err != nil {
			return nil, fmt.Errorf("metric exporter: %w", err)
		}
		metricOpts = append(metricOpts, metric.WithReader(metric.NewPeriodicReader(exporter)))
	}
	meter := metric.NewMeterProvider(metricOpts...)

	otel.SetTracerProvider(tracer)
	otel.SetMeterProvider(meter)
	if err := runtime.Start(); err != nil {
		return nil, fmt.Errorf("runtime metrics: %w", err)
	}
	log.Info("telemetry started", "export_traces", exportTraces, "export_metrics", exportMetrics)

	return func(ctx context.Context) error {
		// At the same time, so that one can't use up the time of the other.
		var traceErr, metricErr error
		var wg sync.WaitGroup
		wg.Go(func() { traceErr = tracer.Shutdown(ctx) })
		wg.Go(func() { metricErr = meter.Shutdown(ctx) })
		wg.Wait()
		return errors.Join(traceErr, metricErr)
	}, nil
}

// exports reports whether a signal has somewhere to go. It refuses OTLP over gRPC
// rather than send HTTP to a gRPC port.
func exports(getenv func(string) string, signal string) (bool, error) {
	either := func(suffix string) string {
		if v := getenv("OTEL_EXPORTER_OTLP_" + signal + "_" + suffix); v != "" {
			return v
		}
		return getenv("OTEL_EXPORTER_OTLP_" + suffix)
	}
	if strings.EqualFold(getenv("OTEL_SDK_DISABLED"), "true") || either("ENDPOINT") == "" {
		return false, nil
	}
	if p := either("PROTOCOL"); p != "" && p != "http/protobuf" {
		return false, fmt.Errorf("OTEL_EXPORTER_OTLP_PROTOCOL: %q is not supported, use http/protobuf (port 4318)", p)
	}
	return true, nil
}
