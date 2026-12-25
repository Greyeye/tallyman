// Package leak finds secrets in text with gitleaks and redacts them.
package leak

import (
	"strings"
	"sync"

	"github.com/zricethezav/gitleaks/v8/detect"
)

const Redacted = "[REDACTED]"

// Scanner redacts secrets from strings.
type Scanner interface {
	// Redact returns s with every finding replaced, and whether any was found.
	Redact(s string) (string, bool)
}

type gitleaks struct {
	mu sync.Mutex
	d  *detect.Detector
}

// New returns a scanner using the default gitleaks rules.
func New() (Scanner, error) {
	d, err := detect.NewDetectorDefaultConfig()
	if err != nil {
		return nil, err
	}
	return &gitleaks{d: d}, nil
}

func (g *gitleaks) Redact(s string) (string, bool) {
	g.mu.Lock()
	findings := g.d.DetectString(s)
	g.mu.Unlock()
	found := false
	for _, f := range findings {
		if f.Secret == "" {
			continue
		}
		found = true
		s = strings.ReplaceAll(s, f.Secret, Redacted)
	}
	return s, found
}

// Noop never finds anything.
type Noop struct{}

func (Noop) Redact(s string) (string, bool) { return s, false }
