package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/greyeye/tallyman/internal/git"
	"github.com/greyeye/tallyman/internal/kargo"
	"github.com/greyeye/tallyman/internal/telemetry"
	"github.com/greyeye/tallyman/internal/validate"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func TestInstrumentedRecordsRouteAndStatus(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := Instrumented(Handler(fake{res: &validate.Response{Result: "pass"}}, Options{Token: "tok", Timeout: time.Second, Log: log}), mp)

	srv := httptest.NewServer(h)
	defer srv.Close()
	body := `{"app":"a","candidate":"` + strings.Repeat("a", 40) + `"}`
	for _, tok := range []string{"tok", "wrong"} {
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/validate", strings.NewReader(body))
		req.Header.Set("X-Tallyman-Token", tok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}

	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	seen := map[string]uint64{} // "route status" -> requests
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != "http.server.request.duration" {
				continue
			}
			for _, dp := range m.Data.(metricdata.Histogram[float64]).DataPoints {
				route, _ := dp.Attributes.Value("http.route")
				status, _ := dp.Attributes.Value("http.response.status_code")
				seen[route.AsString()+" "+status.String()] += dp.Count
			}
		}
	}
	if seen["/validate 200"] != 1 || seen["/validate 401"] != 1 {
		t.Fatalf("want one 200 and one 401 on /validate, got %v", seen)
	}
}

func TestRefusalsCountedByReason(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	m, err := telemetry.NewMetrics(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	sha := strings.Repeat("a", 40)
	promo := `{"candidate":"` + sha + `","project":"httpbin","promotion":"test.p1"`

	for _, c := range []struct {
		token, body string
		runErr      error
	}{
		{"wrong", promo + `}`, nil},         // unauthorized
		{"tok", `{"candidate":"abc"}`, nil}, // bad_request
		{"tok", `{"candidate":"` + sha + `","project":"httpbin","promotion":"test.old"}`, nil}, // promotion_not_found
		{"tok", promo + `,"app":"podinfo-prod"}`, nil},                                         // app_mismatch
		{"tok", promo + `}`, fmt.Errorf("sync: %w", git.ErrNotBranchTip)},                      // not_branch_tip
		{"tok", promo + `}`, errors.New("argo down")},                                          // not a refusal
		{"tok", promo + `}`, nil},                                                              // validated
	} {
		h := Handler(&recorder{err: c.runErr}, Options{Token: "tok", Timeout: time.Second, Log: log, Promotions: promos{}, Metrics: m})
		post(h, c.token, c.body)
	}

	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	got := map[string]int64{}
	for _, sm := range rm.ScopeMetrics {
		for _, mt := range sm.Metrics {
			if mt.Name != "tallyman.requests.refused" {
				continue
			}
			for _, dp := range mt.Data.(metricdata.Sum[int64]).DataPoints {
				reason, _ := dp.Attributes.Value(telemetry.AttrReason)
				got[reason.AsString()] += dp.Value
			}
		}
	}
	want := map[string]int64{
		telemetry.RefusedUnauthorized: 1, telemetry.RefusedBadRequest: 1, kargo.ReasonNotFound: 1,
		telemetry.RefusedAppMismatch: 1, telemetry.RefusedNotBranchTip: 1,
	}
	if !maps.Equal(got, want) {
		t.Fatalf("refusals: got %v, want %v", got, want)
	}
}
