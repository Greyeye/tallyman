// Package server exposes the validator over HTTP.
package server

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"time"

	"github.com/greyeye/tallyman/internal/git"
	"github.com/greyeye/tallyman/internal/kargo"
	"github.com/greyeye/tallyman/internal/telemetry"
	"github.com/greyeye/tallyman/internal/validate"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/metric"
)

// Runner runs a validation.
type Runner interface {
	Run(ctx context.Context, req validate.Request) (*validate.Response, error)
}

// PromotionChecker ties a request to a Kargo promotion. It returns the app and
// candidate branch of the promotion, or an error wrapping kargo.ErrRejected.
type PromotionChecker interface {
	Check(ctx context.Context, project, promotion, candidate string) (app, branch string, err error)
}

// Options configures the handler.
type Options struct {
	Token   string        // callers send it in X-Tallyman-Token; empty refuses all
	Timeout time.Duration // bounds one validation
	Log     *slog.Logger
	// Promotions, when set, accepts only requests that name a Kargo promotion
	// running now, and takes the app and candidate branch from it. Nil accepts
	// any app the caller names.
	Promotions PromotionChecker
	// Metrics counts refused requests; nil records nothing.
	Metrics *telemetry.Metrics
}

type request struct {
	App       string `json:"app"`
	Candidate string `json:"candidate"`
	// Kargo project (its namespace) and promotion name. Needed when
	// Options.Promotions is set, ignored otherwise.
	Project   string `json:"project"`
	Promotion string `json:"promotion"`
}

// Handler returns the HTTP handler.
func Handler(r Runner, o Options) http.Handler {
	log := o.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	mux.HandleFunc("POST /validate", func(w http.ResponseWriter, req *http.Request) {
		got := req.Header.Get("X-Tallyman-Token")
		if o.Token == "" || subtle.ConstantTimeCompare([]byte(got), []byte(o.Token)) != 1 {
			o.Metrics.Refused(req.Context(), telemetry.RefusedUnauthorized)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var in request
		dec := json.NewDecoder(http.MaxBytesReader(w, req.Body, 4096))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&in); err != nil || !shaRE.MatchString(in.Candidate) ||
			(in.App != "" && !nameRE.MatchString(in.App)) {
			o.Metrics.Refused(req.Context(), telemetry.RefusedBadRequest)
			http.Error(w, "bad request: need app and a full candidate commit id (40 or 64 hex)", http.StatusBadRequest)
			return
		}
		ctx, cancel := context.WithTimeout(req.Context(), o.Timeout)
		defer cancel()

		vr := validate.Request{App: in.App, Candidate: in.Candidate}
		if o.Promotions != nil {
			if !nameRE.MatchString(in.Project) || !nameRE.MatchString(in.Promotion) {
				o.Metrics.Refused(req.Context(), telemetry.RefusedBadRequest)
				http.Error(w, "bad request: need the Kargo project and promotion", http.StatusBadRequest)
				return
			}
			app, branch, err := o.Promotions.Check(ctx, in.Project, in.Promotion, in.Candidate)
			if err == nil && in.App != "" && in.App != app {
				err = &appMismatch{fmt.Sprintf("promotion %s is for %s, not %s", in.Promotion, app, in.App)}
			}
			if err != nil {
				refuse(w, log, o.Metrics, err, "project", in.Project, "promotion", in.Promotion, "app", in.App)
				return
			}
			vr.App, vr.Branch = app, branch
		} else if vr.App == "" {
			o.Metrics.Refused(req.Context(), telemetry.RefusedBadRequest)
			http.Error(w, "bad request: need app and a full candidate commit id (40 or 64 hex)", http.StatusBadRequest)
			return
		}

		res, err := r.Run(ctx, vr)
		if err != nil {
			refuse(w, log, o.Metrics, err, "app", vr.App, "candidate", vr.Candidate, "branch", vr.Branch)
			return
		}
		log.Info("validated", "app", vr.App, "candidate", vr.Candidate, "promotion", in.Promotion, "result", res.Result)
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(res); err != nil {
			log.Warn("writing response", "app", vr.App, "err", err)
		}
	})
	return mux
}

// refuse answers a failed request. A request that does not match its
// promotion is the caller's fault (403, final); anything else is the
// validator's (502, so Kargo retries and never reads it as a verdict).
func refuse(w http.ResponseWriter, log *slog.Logger, m *telemetry.Metrics, err error, attrs ...any) {
	if reason := refusal(err); reason != "" {
		m.Refused(context.Background(), reason)
		log.Warn("request refused", append(attrs, "reason", reason, "err", err)...)
		http.Error(w, "forbidden: "+err.Error(), http.StatusForbidden)
		return
	}
	log.Error("validation failed", append(attrs, "err", err)...)
	http.Error(w, "validator error", http.StatusBadGateway)
}

// Instrumented wraps h with the standard HTTP server metrics
// (http.server.request.duration and friends), labelled by route and status.
func Instrumented(h http.Handler, mp metric.MeterProvider) http.Handler {
	return otelhttp.NewHandler(h, "tallyman", otelhttp.WithMeterProvider(mp))
}

// refusal returns why err refuses the request, or "" when it is the
// validator's own failure.
func refusal(err error) string {
	var re *kargo.RejectedError
	var am *appMismatch
	switch {
	case errors.As(err, &re):
		return re.Reason
	case errors.As(err, &am):
		return telemetry.RefusedAppMismatch
	case errors.Is(err, git.ErrNotBranchTip):
		return telemetry.RefusedNotBranchTip
	}
	return ""
}

// appMismatch: the request names another app than its promotion's.
type appMismatch struct{ msg string }

func (e *appMismatch) Error() string { return "rejected: " + e.msg }

var (
	// Kubernetes object names: Argo CD apps, Kargo projects and promotions.
	nameRE = regexp.MustCompile(`^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$`)
	shaRE  = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)
)
