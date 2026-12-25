package diff

import (
	"fmt"
	"strings"
)

// A path is a list of segments. Map keys are plain segments; list items that
// are keyed by their "name" field are "[name=<value>]"; other list items are
// "[<index>]".

// ParsePath turns a rule path such as
//
//	spec.template.spec.containers[name=*].image
//	metadata.labels["helm.sh/chart"]
//
// into segments. A segment may contain '*' wildcards.
func ParsePath(s string) ([]string, error) {
	var segs []string
	i := 0
	for i < len(s) {
		switch s[i] {
		case '.':
			i++
		case '[':
			end := strings.IndexByte(s[i:], ']')
			if end < 0 {
				return nil, fmt.Errorf("path %q: unclosed '['", s)
			}
			inner := s[i+1 : i+end]
			if len(inner) >= 2 && inner[0] == '"' && inner[len(inner)-1] == '"' {
				segs = append(segs, inner[1:len(inner)-1])
			} else {
				segs = append(segs, "["+inner+"]")
			}
			i += end + 1
		default:
			j := i
			for j < len(s) && s[j] != '.' && s[j] != '[' {
				j++
			}
			segs = append(segs, s[i:j])
			i = j
		}
	}
	if len(segs) == 0 {
		return nil, fmt.Errorf("empty path")
	}
	return segs, nil
}

// matchPath reports whether the concrete path matches the pattern. The two
// must have the same number of segments; '*' in a pattern segment matches any
// run of characters within that segment.
func matchPath(pattern, path []string) bool {
	if len(pattern) != len(path) {
		return false
	}
	for i := range pattern {
		if !glob(pattern[i], path[i]) {
			return false
		}
	}
	return true
}

func glob(pat, s string) bool {
	parts := strings.Split(pat, "*")
	if len(parts) == 1 {
		return pat == s
	}
	if !strings.HasPrefix(s, parts[0]) {
		return false
	}
	s = s[len(parts[0]):]
	last := parts[len(parts)-1]
	for _, p := range parts[1 : len(parts)-1] {
		idx := strings.Index(s, p)
		if idx < 0 {
			return false
		}
		s = s[idx+len(p):]
	}
	return strings.HasSuffix(s, last)
}

func formatPath(p []string) string {
	var b strings.Builder
	for i, s := range p {
		switch {
		case strings.HasPrefix(s, "["):
			b.WriteString(s)
		case strings.ContainsAny(s, "./[]"):
			fmt.Fprintf(&b, "[%q]", s)
		default:
			if i > 0 {
				b.WriteByte('.')
			}
			b.WriteString(s)
		}
	}
	return b.String()
}
