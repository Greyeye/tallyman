package telemetry

import (
	"context"
	"errors"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// Attribute keys. All have a small, fixed set of values: Argo CD app names,
// rules from the rules file, Kubernetes kinds. Object names, field paths and
// commit ids are never attributes: each new value would be a new time series.
const (
	AttrApp    = "app"
	AttrResult = "result"
	AttrReason = "reason"
	AttrStage  = "stage"
	AttrKind   = "object.kind"
	AttrRule   = "rule"
)

// Review reasons, as counted by tallyman.review.reasons.
const (
	ReasonUnexpectedChange = "unexpected_change"
	ReasonObjectAdded      = "object_added"
	ReasonObjectRemoved    = "object_removed"
	ReasonPossibleSecret   = "possible_secret"
	ReasonMainMoved        = "main_moved"
)

// ResultRefused ends a validation that was refused rather than run: it is
// counted by tallyman.requests.refused, not tallyman.validations.
const ResultRefused = "refused"

// Refusal reasons for requests turned away before any verdict, as counted by
// tallyman.requests.refused. The Kargo check adds its own (see package kargo).
const (
	RefusedUnauthorized = "unauthorized"   // missing or wrong token
	RefusedBadRequest   = "bad_request"    // malformed body
	RefusedAppMismatch  = "app_mismatch"   // app is not the promotion's
	RefusedNotBranchTip = "not_branch_tip" // candidate is not its branch's tip
)

// Validation stages, as timed by tallyman.stage.duration.
const (
	StageGitSync         = "git_sync"
	StageRules           = "rules"
	StageRenderBase      = "render_base"
	StageRenderCandidate = "render_candidate"
	StageCompare         = "compare"
	StageScan            = "scan"
)

// Metrics records what validations do. A nil *Metrics records nothing.
type Metrics struct {
	validations     metric.Int64Counter
	duration        metric.Float64Histogram
	active          metric.Int64UpDownCounter
	reasons         metric.Int64Counter
	stageDuration   metric.Float64Histogram
	stageErrors     metric.Int64Counter
	unexpected      metric.Int64Counter
	ignored         metric.Int64Counter
	secretsExcluded metric.Int64Counter
	leaksRedacted   metric.Int64Counter
	refused         metric.Int64Counter
}

// NewMetrics creates Tallyman's instruments on mp.
func NewMetrics(mp metric.MeterProvider) (*Metrics, error) {
	m := mp.Meter("github.com/greyeye/tallyman")
	var errs []error
	check := func(err error) {
		if err != nil {
			errs = append(errs, err)
		}
	}
	var (
		out Metrics
		err error
	)

	// A validation renders twice through Argo CD and may fetch the repo:
	// seconds to a minute or two.
	validationBuckets := metric.WithExplicitBucketBoundaries(0.25, 0.5, 1, 2.5, 5, 10, 20, 30, 60, 120)
	stageBuckets := metric.WithExplicitBucketBoundaries(0.005, 0.01, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60)

	out.validations, err = m.Int64Counter("tallyman.validations",
		metric.WithUnit("{validation}"),
		metric.WithDescription("Validations by app and result: pass, review, or error (no verdict)."))
	check(err)
	out.duration, err = m.Float64Histogram("tallyman.validation.duration",
		metric.WithUnit("s"),
		metric.WithDescription("Time from request to verdict: how long Kargo waits."),
		validationBuckets)
	check(err)
	out.active, err = m.Int64UpDownCounter("tallyman.validations.active",
		metric.WithUnit("{validation}"),
		metric.WithDescription("Validations in progress."))
	check(err)
	out.reasons, err = m.Int64Counter("tallyman.review.reasons",
		metric.WithUnit("{validation}"),
		metric.WithDescription("Validations that needed review, by reason. One validation can count under several reasons."))
	check(err)
	out.stageDuration, err = m.Float64Histogram("tallyman.stage.duration",
		metric.WithUnit("s"),
		metric.WithDescription("Time spent in each stage of a validation."),
		stageBuckets)
	check(err)
	out.stageErrors, err = m.Int64Counter("tallyman.stage.errors",
		metric.WithUnit("{error}"),
		metric.WithDescription("Stage failures, which end a validation with no verdict (HTTP 502)."))
	check(err)
	out.unexpected, err = m.Int64Counter("tallyman.changes.unexpected",
		metric.WithUnit("{change}"),
		metric.WithDescription("Changed fields that matched no ignore rule, by object kind."))
	check(err)
	out.ignored, err = m.Int64Counter("tallyman.changes.ignored",
		metric.WithUnit("{change}"),
		metric.WithDescription("Changed fields that an ignore rule let through, by rule."))
	check(err)
	out.secretsExcluded, err = m.Int64Counter("tallyman.secrets.excluded",
		metric.WithUnit("{object}"),
		metric.WithDescription("Secret objects left out of the comparison."))
	check(err)
	out.leaksRedacted, err = m.Int64Counter("tallyman.leaks.redacted",
		metric.WithUnit("{change}"),
		metric.WithDescription("Changes whose values Betterleaks flagged and redacted."))
	check(err)

	out.refused, err = m.Int64Counter("tallyman.requests.refused",
		metric.WithUnit("{request}"),
		metric.WithDescription("Requests refused before any verdict (HTTP 401, 400 or 403), by reason."))
	check(err)

	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return &out, nil
}

func app(a string) metric.MeasurementOption {
	return metric.WithAttributes(attribute.String(AttrApp, a))
}

// Started counts a validation as in progress. Call the returned function with
// the result ("pass", "review" or "error") when it ends, or ResultRefused when
// the request was refused: then only the in-progress count changes.
func (m *Metrics) Started(ctx context.Context, appName string) func(result string) {
	if m == nil {
		return func(string) {}
	}
	start := time.Now()
	m.active.Add(ctx, 1)
	return func(result string) {
		m.active.Add(ctx, -1)
		if result == ResultRefused {
			return
		}
		opt := metric.WithAttributes(attribute.String(AttrApp, appName), attribute.String(AttrResult, result))
		m.validations.Add(ctx, 1, opt)
		m.duration.Record(ctx, time.Since(start).Seconds(), opt)
	}
}

// Stage records how long a stage took, and whether it failed.
func (m *Metrics) Stage(ctx context.Context, stage string, d time.Duration, err error) {
	if m == nil {
		return
	}
	opt := metric.WithAttributes(attribute.String(AttrStage, stage))
	m.stageDuration.Record(ctx, d.Seconds(), opt)
	if err != nil {
		m.stageErrors.Add(ctx, 1, opt)
	}
}

// Reason counts one validation that needed review for reason.
func (m *Metrics) Reason(ctx context.Context, appName, reason string) {
	if m == nil {
		return
	}
	m.reasons.Add(ctx, 1, metric.WithAttributes(attribute.String(AttrApp, appName), attribute.String(AttrReason, reason)))
}

// Unexpected counts n changed fields of kind that matched no ignore rule.
func (m *Metrics) Unexpected(ctx context.Context, appName, kind string, n int64) {
	if m == nil || n == 0 {
		return
	}
	m.unexpected.Add(ctx, n, metric.WithAttributes(attribute.String(AttrApp, appName), attribute.String(AttrKind, kind)))
}

// Ignored counts n changed fields that rule let through.
func (m *Metrics) Ignored(ctx context.Context, rule string, n int64) {
	if m == nil || n == 0 {
		return
	}
	m.ignored.Add(ctx, n, metric.WithAttributes(attribute.String(AttrRule, rule)))
}

// SecretsExcluded counts n Secret objects left out of a comparison.
func (m *Metrics) SecretsExcluded(ctx context.Context, appName string, n int64) {
	if m == nil || n == 0 {
		return
	}
	m.secretsExcluded.Add(ctx, n, app(appName))
}

// LeaksRedacted counts n changes whose values Betterleaks redacted.
func (m *Metrics) LeaksRedacted(ctx context.Context, appName string, n int64) {
	if m == nil || n == 0 {
		return
	}
	m.leaksRedacted.Add(ctx, n, app(appName))
}

// Refused counts one request refused for reason. reason must come from a
// fixed set, never from the request.
func (m *Metrics) Refused(ctx context.Context, reason string) {
	if m == nil {
		return
	}
	m.refused.Add(ctx, 1, metric.WithAttributes(attribute.String(AttrReason, reason)))
}
