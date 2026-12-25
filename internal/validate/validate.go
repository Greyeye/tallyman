// Package validate runs one validation: fetch, render both commits, diff, scan.
package validate

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/greyeye/tallyman/internal/diff"
	"github.com/greyeye/tallyman/internal/git"
	"github.com/greyeye/tallyman/internal/leak"
)

// Renderer returns the rendered manifests of an app at a revision.
type Renderer interface {
	Manifests(ctx context.Context, app, revision string) ([]string, error)
}

// Syncer fetches the repo and resolves the candidate.
type Syncer interface {
	Sync(ctx context.Context, candidate string) (*git.Snapshot, error)
}

// Service holds everything a validation needs.
type Service struct {
	Git       Syncer
	Argo      Renderer
	Scanner   leak.Scanner
	RulesPath string // path of the rules file inside the repo
	DefaultNS string
}

// Response is the API result.
type Response struct {
	Result    string        `json:"result"` // pass | review
	Base      string        `json:"base"`
	Candidate string        `json:"candidate"`
	Reasons   []string      `json:"reasons"`
	Diff      []diff.Change `json:"diff"`
	Ignored   []diff.Change `json:"ignored"`
	Excluded  []string      `json:"excluded"`
}

// Run validates the candidate commit of app. A returned error means the
// validator itself failed; it is never a verdict.
func (s *Service) Run(ctx context.Context, app, candidate string) (*Response, error) {
	snap, err := s.Git.Sync(ctx, candidate)
	if err != nil {
		return nil, err
	}
	var rules *diff.Rules
	if s.RulesPath != "" {
		data, err := snap.ReadFile(snap.Head, s.RulesPath)
		if err != nil {
			return nil, fmt.Errorf("rules: %w", err)
		}
		if rules, err = diff.ParseRules(data); err != nil {
			return nil, err
		}
	}

	baseDocs, err := s.Argo.Manifests(ctx, app, snap.Head)
	if err != nil {
		return nil, err
	}
	candDocs, err := s.Argo.Manifests(ctx, app, snap.Candidate)
	if err != nil {
		return nil, err
	}
	base, err := diff.ParseManifests(baseDocs)
	if err != nil {
		return nil, fmt.Errorf("base: %w", err)
	}
	cand, err := diff.ParseManifests(candDocs)
	if err != nil {
		return nil, fmt.Errorf("candidate: %w", err)
	}

	res := diff.Compare(base, cand, diff.Options{DefaultNamespace: s.DefaultNS, Rules: rules})
	out := &Response{
		Base: snap.Head, Candidate: snap.Candidate,
		Reasons: res.Reasons, Diff: res.Changes, Ignored: res.Ignored, Excluded: res.Excluded,
	}
	if !snap.CandidateOnHead {
		out.Reasons = append(out.Reasons, "main has moved since the candidate was made")
	}
	s.scan(out)
	out.Result = "pass"
	if len(out.Reasons) > 0 {
		out.Result = "review"
	}
	return out, nil
}

// scan checks every value that will leave the service. Each value is scanned
// together with its path, so keyword rules such as "password: ..." apply. On a
// hit the whole value is replaced, and the change needs review.
func (s *Service) scan(r *Response) {
	for _, list := range [][]diff.Change{r.Diff, r.Ignored} {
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
				r.Reasons = append(r.Reasons, fmt.Sprintf("possible secret in %s %s", ch.Object, ch.Path))
			}
		}
	}
}

func (s *Service) leaks(path string, v any) bool {
	if v == nil {
		return false
	}
	b, _ := json.Marshal(v)
	_, found := s.Scanner.Redact(path + ": " + string(b))
	return found
}
