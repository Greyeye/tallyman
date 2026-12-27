package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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
