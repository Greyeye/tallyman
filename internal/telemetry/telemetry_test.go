package telemetry

import (
	"context"
	"testing"

	"go.opentelemetry.io/otel/metric/noop"
)

func TestOffUnlessAnExporterIsNamed(t *testing.T) {
	for _, c := range []struct {
		exporter, disabled string
		on                 bool
	}{
		{"", "", false},
		{"none", "", false},
		{" NONE ", "", false},
		{"otlp", "", true},
		{"prometheus", "", true},
		{"otlp", "true", false},
	} {
		t.Setenv("OTEL_METRICS_EXPORTER", c.exporter)
		t.Setenv("OTEL_SDK_DISABLED", c.disabled)
		if got := Enabled(); got != c.on {
			t.Errorf("exporter=%q disabled=%q: Enabled()=%v, want %v", c.exporter, c.disabled, got, c.on)
		}
	}
}

func TestSetupOffIsNoop(t *testing.T) {
	t.Setenv("OTEL_METRICS_EXPORTER", "")
	mp, shutdown, err := Setup(context.Background(), "test")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := mp.(noop.MeterProvider); !ok {
		t.Fatalf("want a no-op provider when off, got %T", mp)
	}
	if err := shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestSetupRejectsUnknownExporter(t *testing.T) {
	t.Setenv("OTEL_METRICS_EXPORTER", "carrier-pigeon")
	if _, _, err := Setup(context.Background(), "test"); err == nil {
		t.Fatal("want an error for an unknown exporter")
	}
}

func TestSetupConsole(t *testing.T) {
	t.Setenv("OTEL_METRICS_EXPORTER", "console")
	mp, shutdown, err := Setup(context.Background(), "v1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := mp.(noop.MeterProvider); ok {
		t.Fatal("want a real provider when an exporter is named")
	}
	if _, err := NewMetrics(mp); err != nil {
		t.Fatal(err)
	}
	if err := shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
}
