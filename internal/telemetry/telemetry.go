// Package telemetry sets up OpenTelemetry metrics. They are off unless
// OTEL_METRICS_EXPORTER names an exporter, and are configured with the standard
// OTEL_* environment variables:
//
//	OTEL_METRICS_EXPORTER=otlp        push to OTEL_EXPORTER_OTLP_ENDPOINT
//	OTEL_METRICS_EXPORTER=prometheus  serve /metrics on OTEL_EXPORTER_PROMETHEUS_HOST:PORT (localhost:9464)
//	OTEL_METRICS_EXPORTER=console     print to stdout, for debugging
//	OTEL_METRICS_EXPORTER=none        off (also when unset, or OTEL_SDK_DISABLED=true)
package telemetry

import (
	"context"
	"fmt"
	"os"
	"strings"

	"go.opentelemetry.io/contrib/exporters/autoexport"
	"go.opentelemetry.io/contrib/instrumentation/runtime"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	semconv "go.opentelemetry.io/otel/semconv/v1.45.0"
)

// Enabled reports whether the environment asks for metrics. autoexport would
// default to OTLP when OTEL_METRICS_EXPORTER is unset; Tallyman defaults to off.
func Enabled() bool {
	if strings.EqualFold(os.Getenv("OTEL_SDK_DISABLED"), "true") {
		return false
	}
	switch strings.TrimSpace(strings.ToLower(os.Getenv("OTEL_METRICS_EXPORTER"))) {
	case "", "none":
		return false
	}
	return true
}

// Setup returns the meter provider to instrument with, and a function that
// flushes and stops it. When metrics are off, the provider is a no-op.
func Setup(ctx context.Context, version string) (metric.MeterProvider, func(context.Context) error, error) {
	if !Enabled() {
		return noop.NewMeterProvider(), func(context.Context) error { return nil }, nil
	}
	reader, err := autoexport.NewMetricReader(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("metrics exporter: %w", err)
	}
	// The pod name in Kubernetes: tells replicas and restarts apart.
	instance, _ := os.Hostname()
	// OTEL_SERVICE_NAME and OTEL_RESOURCE_ATTRIBUTES override these defaults.
	res, err := resource.New(ctx,
		resource.WithAttributes(
			semconv.ServiceName("tallyman"),
			semconv.ServiceVersion(version),
			semconv.ServiceInstanceID(instance),
		),
		resource.WithHost(),
		resource.WithFromEnv(),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("metrics resource: %w", err)
	}
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader), sdkmetric.WithResource(res))
	otel.SetMeterProvider(mp)
	if err := runtime.Start(runtime.WithMeterProvider(mp)); err != nil {
		_ = mp.Shutdown(ctx)
		return nil, nil, fmt.Errorf("runtime metrics: %w", err)
	}
	return mp, mp.Shutdown, nil
}
