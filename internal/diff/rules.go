package diff

import (
	"fmt"
	"strings"

	"sigs.k8s.io/yaml"
)

// Rule says that a change at Path (optionally only on Kind) is expected.
type Rule struct {
	Kind  string `json:"kind,omitempty"`
	Path  string `json:"path"`
	Allow string `json:"allow,omitempty"` // "" (any change) or "tagOnly"

	segs []string
}

// Rules is the content of the ignore rules file.
type Rules struct {
	Ignore []Rule `json:"ignore"`
}

// ParseRules reads and validates a rules file.
func ParseRules(data []byte) (*Rules, error) {
	var r Rules
	if err := yaml.UnmarshalStrict(data, &r); err != nil {
		return nil, fmt.Errorf("parse rules: %w", err)
	}
	for i := range r.Ignore {
		ru := &r.Ignore[i]
		segs, err := ParsePath(ru.Path)
		if err != nil {
			return nil, fmt.Errorf("rule %d: %w", i, err)
		}
		ru.segs = segs
		switch ru.Allow {
		case "", "tagOnly":
		default:
			return nil, fmt.Errorf("rule %d: unknown allow %q", i, ru.Allow)
		}
	}
	return &r, nil
}

// match returns the first rule that covers the change.
func (r *Rules) match(kind string, c Change) *Rule {
	if r == nil {
		return nil
	}
	for i := range r.Ignore {
		ru := &r.Ignore[i]
		if ru.Kind != "" && ru.Kind != kind {
			continue
		}
		if !matchPath(ru.segs, c.segs) {
			continue
		}
		if ru.Allow == "tagOnly" && !tagOnly(c.Old, c.New) {
			continue
		}
		return ru
	}
	return nil
}

// tagOnly reports whether two image references differ only in tag or digest.
func tagOnly(oldV, newV any) bool {
	o, ok1 := oldV.(string)
	n, ok2 := newV.(string)
	if !ok1 || !ok2 {
		return false
	}
	return imageRepo(o) == imageRepo(n)
}

func imageRepo(s string) string {
	if i := strings.IndexByte(s, '@'); i >= 0 {
		s = s[:i]
	}
	slash := strings.LastIndexByte(s, '/')
	if colon := strings.LastIndexByte(s, ':'); colon > slash {
		s = s[:colon]
	}
	return s
}
