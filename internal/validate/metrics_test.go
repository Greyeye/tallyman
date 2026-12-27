package validate

import (
	"context"
	"strings"
	"testing"

	formatcfg "github.com/go-git/go-git/v6/plumbing/format/config"
	"github.com/greyeye/tallyman/internal/telemetry"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

// recorded collects what a manual reader has seen, by metric name.
type recorded map[string]metricdata.Aggregation

func collect(t *testing.T, r *sdkmetric.ManualReader) recorded {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := r.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	out := recorded{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			out[m.Name] = m.Data
		}
	}
	return out
}

func matches(set attribute.Set, want map[string]string) bool {
	for k, v := range want {
		got, ok := set.Value(attribute.Key(k))
		if !ok || got.AsString() != v {
			return false
		}
	}
	return true
}

// sum adds up the int64 sum data points of name whose attributes match want.
func (r recorded) sum(name string, want map[string]string) int64 {
	var n int64
	switch d := r[name].(type) {
	case metricdata.Sum[int64]:
		for _, dp := range d.DataPoints {
			if matches(dp.Attributes, want) {
				n += dp.Value
			}
		}
	}
	return n
}

// count adds up the histogram observations of name whose attributes match want.
func (r recorded) count(name string, want map[string]string) uint64 {
	var n uint64
	if d, ok := r[name].(metricdata.Histogram[float64]); ok {
		for _, dp := range d.DataPoints {
			if matches(dp.Attributes, want) {
				n += dp.Count
			}
		}
	}
	return n
}

func metered(t *testing.T, s *Service) *sdkmetric.ManualReader {
	t.Helper()
	reader := sdkmetric.NewManualReader()
	m, err := telemetry.NewMetrics(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	if err != nil {
		t.Fatal(err)
	}
	s.Metrics = m
	return reader
}

func TestMetricsForReviewAndPass(t *testing.T) {
	o, base := setup(t, formatcfg.SHA1)
	o.branch("candidate/app/m1", base)
	risky := o.commit("port", map[string]string{"apps/app.yaml": manifest("app-1.0.1", "ghcr.io/x/app:1.0.1", 9898)})
	o.checkout("main")
	o.branch("candidate/app/m2", base)
	safe := o.commit("bump", map[string]string{"apps/app.yaml": manifest("app-1.0.1", "ghcr.io/x/app:1.0.1", 80)})
	o.checkout("main")

	s := service(t, o)
	reader := metered(t, s)
	if r := run(t, s, risky); r.Result != "review" {
		t.Fatalf("want review, got %s", r.Result)
	}
	if r := run(t, s, safe); r.Result != "pass" {
		t.Fatalf("want pass, got %s", r.Result)
	}
	got := collect(t, reader)

	app := map[string]string{telemetry.AttrApp: "app-test"}
	for _, c := range []struct {
		name string
		got  int64
		want int64
	}{
		{"validations review", got.sum("tallyman.validations", map[string]string{"app": "app-test", "result": "review"}), 1},
		{"validations pass", got.sum("tallyman.validations", map[string]string{"app": "app-test", "result": "pass"}), 1},
		{"active back to zero", got.sum("tallyman.validations.active", nil), 0},
		{"reason unexpected_change", got.sum("tallyman.review.reasons", map[string]string{"reason": telemetry.ReasonUnexpectedChange}), 1},
		{"reason main_moved", got.sum("tallyman.review.reasons", map[string]string{"reason": telemetry.ReasonMainMoved}), 0},
		{"unexpected Deployment fields", got.sum("tallyman.changes.unexpected", map[string]string{"object.kind": "Deployment"}), 1},
		// Both runs bump the chart label and the image tag: 2 rules x 2 runs.
		{"ignored by chart label rule", got.sum("tallyman.changes.ignored", map[string]string{"rule": `metadata.labels["helm.sh/chart"]`}), 2},
		{"ignored by image rule", got.sum("tallyman.changes.ignored", map[string]string{"rule": "spec.template.spec.containers[name=*].image"}), 2},
		{"no leaks", got.sum("tallyman.leaks.redacted", app), 0},
		{"no stage errors", got.sum("tallyman.stage.errors", nil), 0},
	} {
		if c.got != c.want {
			t.Errorf("%s: got %d, want %d", c.name, c.got, c.want)
		}
	}
	if n := got.count("tallyman.validation.duration", map[string]string{"result": "review"}); n != 1 {
		t.Errorf("validation.duration review: %d observations, want 1", n)
	}
	for _, stage := range []string{telemetry.StageGitSync, telemetry.StageRules, telemetry.StageRenderBase,
		telemetry.StageRenderCandidate, telemetry.StageCompare, telemetry.StageScan} {
		if n := got.count("tallyman.stage.duration", map[string]string{"stage": stage}); n != 2 {
			t.Errorf("stage %s: %d observations, want 2", stage, n)
		}
	}
}

func TestMetricsForFailure(t *testing.T) {
	o, base := setup(t, formatcfg.SHA1)
	s := service(t, o)
	reader := metered(t, s)
	if _, err := s.Run(context.Background(), Request{App: "app-test", Candidate: strings.Repeat("a", len(base.String()))}); err == nil {
		t.Fatal("want error")
	}
	got := collect(t, reader)
	if n := got.sum("tallyman.validations", map[string]string{"result": "error"}); n != 1 {
		t.Errorf("validations error: got %d, want 1", n)
	}
	if n := got.sum("tallyman.stage.errors", map[string]string{"stage": telemetry.StageGitSync}); n != 1 {
		t.Errorf("git_sync errors: got %d, want 1", n)
	}
	if n := got.sum("tallyman.validations.active", nil); n != 0 {
		t.Errorf("active: got %d, want 0", n)
	}
}

// A candidate that is not its branch's tip is a refused request, not a
// validator failure: it must not show up as an error.
func TestMetricsForNotBranchTip(t *testing.T) {
	o, base := setup(t, formatcfg.SHA1)
	o.branch("candidate/app/m3", base)
	o.commit("bump", map[string]string{"apps/app.yaml": manifest("app-1.0.1", "ghcr.io/x/app:1.0.1", 80)})
	o.checkout("main")
	s := service(t, o)
	reader := metered(t, s)
	if _, err := s.Run(context.Background(), Request{App: "app-test", Candidate: base.String(), Branch: "candidate/app/m3"}); err == nil {
		t.Fatal("want refusal")
	}
	got := collect(t, reader)
	if n := got.sum("tallyman.validations", nil); n != 0 {
		t.Errorf("validations: got %d, want 0", n)
	}
	if n := got.sum("tallyman.stage.errors", nil); n != 0 {
		t.Errorf("stage errors: got %d, want 0", n)
	}
	if n := got.sum("tallyman.validations.active", nil); n != 0 {
		t.Errorf("active: got %d, want 0", n)
	}
}

func TestNilMetricsRecordNothing(t *testing.T) {
	var m *telemetry.Metrics
	m.Started(context.Background(), "a")("pass")
	m.Stage(context.Background(), "s", 0, nil)
	m.Reason(context.Background(), "a", "r")
	m.Refused(context.Background(), "r")
}
