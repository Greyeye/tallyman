// Package diff compares two sets of rendered manifests and decides whether the
// difference is one of the expected kinds listed in the ignore rules.
package diff

import (
	"encoding/json"
	"fmt"
	"sort"
)

// Change is one differing field.
type Change struct {
	Object string `json:"object"`
	Kind   string `json:"kind"` // the object's kind, e.g. Deployment
	Path   string `json:"path"`
	Old    any    `json:"old,omitempty"`
	New    any    `json:"new,omitempty"`
	Rule   string `json:"rule,omitempty"` // set on ignored changes

	segs []string
}

// String describes the change in one line: object, path, old and new value.
func (c Change) String() string {
	return fmt.Sprintf("%s %s: %s → %s", c.Object, c.Path, FormatValue(c.Old), FormatValue(c.New))
}

// FormatValue renders a leaf value compactly for people: JSON, cut to a
// readable length, "(none)" when the field is absent.
func FormatValue(v any) string {
	if v == nil {
		return "(none)"
	}
	b, err := json.Marshal(v)
	if err != nil {
		b = []byte(fmt.Sprint(v))
	}
	s := string(b)
	if r := []rune(s); len(r) > maxValueLen {
		s = string(r[:maxValueLen]) + "…"
	}
	return s
}

const (
	maxValueLen = 60
	// maxChangeReasons caps the per-change lines in Reasons; the full list is
	// always in Changes.
	maxChangeReasons = 10
)

// Result is the outcome of comparing two renders.
type Result struct {
	Review   bool     `json:"-"`
	Reasons  []string `json:"reasons"`
	Added    []string `json:"added"`    // objects only in the candidate
	Removed  []string `json:"removed"`  // objects only in the base
	Changes  []Change `json:"diff"`     // need review
	Ignored  []Change `json:"ignored"`  // matched a rule
	Excluded []string `json:"excluded"` // Secrets, never compared
}

// Summarize rebuilds Reasons and Review from the added and removed objects and
// the unexpected changes. Call it again after changing values (redaction), so
// the reasons never show a value the changes no longer hold.
func (r *Result) Summarize() []string {
	reasons := []string{}
	for _, id := range r.Added {
		reasons = append(reasons, "added "+id)
	}
	for _, id := range r.Removed {
		reasons = append(reasons, "removed "+id)
	}
	for i, ch := range r.Changes {
		if i == maxChangeReasons {
			reasons = append(reasons, fmt.Sprintf("and %d more unexpected change(s)", len(r.Changes)-i))
			break
		}
		reasons = append(reasons, ch.String())
	}
	r.Reasons = reasons
	r.Review = len(reasons) > 0
	return reasons
}

// Options tunes a comparison.
type Options struct {
	// DefaultNamespace is used for objects that render without a namespace.
	DefaultNamespace string
	Rules            *Rules
}

// Compare diffs base against candidate.
func Compare(base, cand []Object, opt Options) *Result {
	res := &Result{Reasons: []string{}, Added: []string{}, Removed: []string{}, Changes: []Change{}, Ignored: []Change{}, Excluded: []string{}}
	bm := index(base, opt, res)
	cm := index(cand, opt, res)

	ids := map[ID]bool{}
	for id := range bm {
		ids[id] = true
	}
	for id := range cm {
		ids[id] = true
	}
	sorted := make([]ID, 0, len(ids))
	for id := range ids {
		sorted = append(sorted, id)
	}
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].String() < sorted[j].String() })

	for _, id := range sorted {
		b, inB := bm[id]
		c, inC := cm[id]
		switch {
		case !inB:
			res.Added = append(res.Added, id.String())
		case !inC:
			res.Removed = append(res.Removed, id.String())
		default:
			for _, ch := range objectChanges(id, b, c) {
				if ru := opt.Rules.match(id.Kind, ch); ru != nil {
					ch.Rule = ru.Path
					res.Ignored = append(res.Ignored, ch)
				} else {
					res.Changes = append(res.Changes, ch)
				}
			}
		}
	}
	sort.Strings(res.Excluded)
	res.Summarize()
	return res
}

// index keys objects by ID and drops Secrets, recording only their identity.
func index(objs []Object, opt Options, res *Result) map[ID]Object {
	m := map[ID]Object{}
	for _, o := range objs {
		id := o.ID(opt.DefaultNamespace)
		if id.Kind == "Secret" && id.APIVersion == "v1" {
			res.Excluded = appendUnique(res.Excluded, id.String())
			continue
		}
		m[id] = o
	}
	return m
}

func appendUnique(s []string, v string) []string {
	for _, x := range s {
		if x == v {
			return s
		}
	}
	return append(s, v)
}

func objectChanges(id ID, b, c Object) []Change {
	fb, fc := map[string]leaf{}, map[string]leaf{}
	flatten(map[string]any(b), nil, fb)
	flatten(map[string]any(c), nil, fc)

	keys := map[string]bool{}
	for k := range fb {
		keys[k] = true
	}
	for k := range fc {
		keys[k] = true
	}
	sorted := make([]string, 0, len(keys))
	for k := range keys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)

	var out []Change
	for _, k := range sorted {
		lb, inB := fb[k]
		lc, inC := fc[k]
		if inB && inC && equal(lb.value, lc.value) {
			continue
		}
		segs := lb.path
		if !inB {
			segs = lc.path
		}
		ch := Change{Object: id.String(), Kind: id.Kind, Path: k, segs: segs}
		if inB {
			ch.Old = lb.value
		}
		if inC {
			ch.New = lc.value
		}
		out = append(out, ch)
	}
	return out
}

func equal(a, b any) bool { return fmt.Sprintf("%T:%v", a, a) == fmt.Sprintf("%T:%v", b, b) }
