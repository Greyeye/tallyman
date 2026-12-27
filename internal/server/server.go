// Package server exposes the validator over HTTP.
package server

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"log/slog"
	"net/http"
	"regexp"
	"time"

	"github.com/greyeye/tallyman/internal/validate"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/metric"
)

// Runner runs a validation.
type Runner interface {
	Run(ctx context.Context, app, candidate string) (*validate.Response, error)
}

// Handler returns the HTTP handler. timeout bounds one validation.
func Handler(r Runner, token string, timeout time.Duration, log *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	mux.HandleFunc("POST /validate", func(w http.ResponseWriter, req *http.Request) {
		got := req.Header.Get("X-Tallyman-Token")
		if token == "" || subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var in struct {
			App       string `json:"app"`
			Candidate string `json:"candidate"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, req.Body, 4096))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&in); err != nil || !appRE.MatchString(in.App) || !shaRE.MatchString(in.Candidate) {
			http.Error(w, "bad request: need app and a full candidate commit id (40 or 64 hex)", http.StatusBadRequest)
			return
		}
		ctx, cancel := context.WithTimeout(req.Context(), timeout)
		defer cancel()
		res, err := r.Run(ctx, in.App, in.Candidate)
		if err != nil {
			// Not a verdict: Kargo must not promote.
			log.Error("validation failed", "app", in.App, "candidate", in.Candidate, "err", err)
			http.Error(w, "validator error", http.StatusBadGateway)
			return
		}
		log.Info("validated", "app", in.App, "candidate", in.Candidate, "result", res.Result)
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(res); err != nil {
			log.Warn("writing response", "app", in.App, "err", err)
		}
	})
	return mux
}

// Instrumented wraps h with the standard HTTP server metrics
// (http.server.request.duration and friends), labelled by route and status.
func Instrumented(h http.Handler, mp metric.MeterProvider) http.Handler {
	return otelhttp.NewHandler(h, "tallyman", otelhttp.WithMeterProvider(mp))
}

var (
	appRE = regexp.MustCompile(`^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$`)
	shaRE = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)
)
