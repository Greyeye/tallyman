// Package leak finds secrets in text with Betterleaks and redacts them.
package leak

import (
	"github.com/betterleaks/betterleaks/v2/redact"
)

// Redacted replaces a value that holds a secret.
const Redacted = redact.DefaultReplacement

// Scanner redacts secrets from strings.
type Scanner interface {
	// Redact returns s with every finding replaced, and whether any was found.
	Redact(s string) (string, bool)
}

type betterleaks struct {
	r *redact.Redactor
}

// New returns a scanner using the default Betterleaks rules. It also finds
// secrets inside encoded text (base64, hex, URL encoding), up to Betterleaks'
// default depth.
func New() (Scanner, error) {
	r, err := redact.New(redact.WithReplacement(Redacted), redact.WithPrecompile())
	if err != nil {
		return nil, err
	}
	return &betterleaks{r: r}, nil
}

// Redact fails closed: if the scan errors, the whole value counts as a secret.
// A Redactor is safe for concurrent use, so no lock is needed.
func (b *betterleaks) Redact(s string) (string, bool) {
	out, err := b.r.String(s)
	if err != nil {
		return Redacted, true
	}
	return out, out != s
}

// Noop never finds anything.
type Noop struct{}

func (Noop) Redact(s string) (string, bool) { return s, false }
