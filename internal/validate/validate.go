// Package validate runs one validation: fetch, render both commits, diff, scan.
package validate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/greyeye/tallyman/internal/diff"
	"github.com/greyeye/tallyman/internal/git"
	"github.com/greyeye/tallyman/internal/leak"
	"github.com/greyeye/tallyman/internal/telemetry"
)

// Renderer returns the rendered manifests of an app at a revision.
type Renderer interface {
	Manifests(ctx context.Context, app, revision string) ([]string, error)
}

// Syncer fetches the repo and resolves the candidate.
type Syncer interface {
	Sync(ctx context.Context, candidate, onBranch string) (*git.Snapshot, error)
}

// Request names what to validate.
type Request struct {
	App       string // Argo CD application
	Candidate string // commit id
	// Branch, when set, must point at Candidate; otherwise the request is
	// refused with an error wrapping git.ErrNotBranchTip.
	Branch string
}

// Service holds everything a validation needs.
type Service struct {
	Git       Syncer
	Argo      Renderer
	Scanner   leak.Scanner
	RulesPath string // path of the rules file inside the repo
	DefaultNS string
	Metrics   *telemetry.Metrics // nil records nothing
}

// Response is the API result.
type Response struct {
	Result    string `json:"result"` // pass | review
	Base      string `json:"base"`
	Candidate string `json:"candidate"`
	// Reasons says why a review is needed, one line each; empty on pass.
	Reasons  []string      `json:"reasons"`
	Added    []string      `json:"added"`
	Removed  []string      `json:"removed"`
	Diff     []diff.Change `json:"diff"`
	Ignored  []diff.Change `json:"ignored"`
	Excluded []string      `json:"excluded"`
	// Markdown is the whole result for people, e.g. as a PR description.
	Markdown string `json:"markdown"`
}

// Run validates the candidate commit of the app. A returned error means the
// validator itself failed, or the request was refused; it is never a verdict.
func (s *Service) Run(ctx context.Context, req Request) (*Response, error) {
	done := s.Metrics.Started(ctx, req.App)
	out, err := s.run(ctx, req)
	if errors.Is(err, git.ErrNotBranchTip) {
		done(telemetry.ResultRefused) // counted by the caller as a refusal
		return nil, err
	}
	if err != nil {
		done("error")
		return nil, err
	}
	done(out.Result)
	return out, nil
}

func (s *Service) run(ctx context.Context, req Request) (*Response, error) {
	app := req.App
	var snap *git.Snapshot
	err := s.stage(ctx, telemetry.StageGitSync, func() (err error) {
		snap, err = s.Git.Sync(ctx, req.Candidate, req.Branch)
		return err
	})
	if err != nil {
		return nil, err
	}

	var rules *diff.Rules
	if s.RulesPath != "" {
		err := s.stage(ctx, telemetry.StageRules, func() error {
			data, err := snap.ReadFile(snap.Head, s.RulesPath)
			if err != nil {
				return fmt.Errorf("rules: %w", err)
			}
			rules, err = diff.ParseRules(data)
			return err
		})
		if err != nil {
			return nil, err
		}
	}

	var baseDocs, candDocs []string
	if err := s.stage(ctx, telemetry.StageRenderBase, func() (err error) {
		baseDocs, err = s.Argo.Manifests(ctx, app, snap.Head)
		return err
	}); err != nil {
		return nil, err
	}
	if err := s.stage(ctx, telemetry.StageRenderCandidate, func() (err error) {
		candDocs, err = s.Argo.Manifests(ctx, app, snap.Candidate)
		return err
	}); err != nil {
		return nil, err
	}

	var res *diff.Result
	if err := s.stage(ctx, telemetry.StageCompare, func() error {
		base, err := diff.ParseManifests(baseDocs)
		if err != nil {
			return fmt.Errorf("base: %w", err)
		}
		cand, err := diff.ParseManifests(candDocs)
		if err != nil {
			return fmt.Errorf("candidate: %w", err)
		}
		res = diff.Compare(base, cand, diff.Options{DefaultNamespace: s.DefaultNS, Rules: rules})
		return nil
	}); err != nil {
		return nil, err
	}

	// Redact first: the reasons quote values, so they are built afterwards.
	var secrets []string
	_ = s.stage(ctx, telemetry.StageScan, func() error {
		secrets = s.scan(res)
		return nil
	})
	reasons := append(res.Summarize(), secrets...)
	if !snap.CandidateOnHead {
		reasons = append(reasons, "main has moved since the candidate was made")
	}
	out := &Response{
		Result: "pass", Base: snap.Head, Candidate: snap.Candidate,
		Reasons: reasons, Added: res.Added, Removed: res.Removed,
		Diff: res.Changes, Ignored: res.Ignored, Excluded: res.Excluded,
	}
	if len(out.Reasons) > 0 {
		out.Result = "review"
	}
	out.Markdown = markdown(out)
	s.record(ctx, app, res, len(secrets), snap.CandidateOnHead)
	return out, nil
}

// stage runs f and records how long it took and whether it failed.
func (s *Service) stage(ctx context.Context, name string, f func() error) error {
	start := time.Now()
	err := f()
	failed := err
	if errors.Is(err, git.ErrNotBranchTip) {
		failed = nil // a refused request, not a failed stage
	}
	s.Metrics.Stage(ctx, name, time.Since(start), failed)
	return err
}

// record counts what a finished comparison found.
func (s *Service) record(ctx context.Context, app string, res *diff.Result, redacted int, onHead bool) {
	m := s.Metrics
	if m == nil {
		return
	}
	for reason, hit := range map[string]bool{
		telemetry.ReasonUnexpectedChange: len(res.Changes) > 0,
		telemetry.ReasonObjectAdded:      len(res.Added) > 0,
		telemetry.ReasonObjectRemoved:    len(res.Removed) > 0,
		telemetry.ReasonPossibleSecret:   redacted > 0,
		telemetry.ReasonMainMoved:        !onHead,
	} {
		if hit {
			m.Reason(ctx, app, reason)
		}
	}
	byKind := map[string]int64{}
	for _, ch := range res.Changes {
		byKind[ch.Kind]++
	}
	for kind, n := range byKind {
		m.Unexpected(ctx, app, kind, n)
	}
	byRule := map[string]int64{}
	for _, ch := range res.Ignored {
		byRule[ch.Rule]++
	}
	for rule, n := range byRule {
		m.Ignored(ctx, rule, n)
	}
	m.SecretsExcluded(ctx, app, int64(len(res.Excluded)))
	m.LeaksRedacted(ctx, app, int64(redacted))
}

// scan checks every value that will leave the service. Each value is scanned
// together with its path, so keyword rules such as "password: ..." apply. On a
// hit the whole value is replaced, and the change needs review. It returns one
// reason per redacted change.
func (s *Service) scan(r *diff.Result) []string {
	var reasons []string
	for _, list := range [][]diff.Change{r.Changes, r.Ignored} {
		for i := range list {
			ch := &list[i]
			oldHit, newHit := s.leaks(ch.Path, ch.Old), s.leaks(ch.Path, ch.New)
			if oldHit {
				ch.Old = leak.Redacted
			}
			if newHit {
				ch.New = leak.Redacted
			}
			if oldHit || newHit {
				reasons = append(reasons, fmt.Sprintf("possible secret in %s %s", ch.Object, ch.Path))
			}
		}
	}
	return reasons
}

func (s *Service) leaks(path string, v any) bool {
	if v == nil {
		return false
	}
	b, _ := json.Marshal(v)
	_, found := s.Scanner.Redact(path + ": " + string(b))
	return found
}
