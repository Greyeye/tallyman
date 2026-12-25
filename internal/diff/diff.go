// Package diff compares two sets of rendered manifests and decides whether the
// difference is one of the expected kinds listed in the ignore rules.
package diff

import (
	"fmt"
	"sort"
)

// Change is one differing field.
type Change struct {
	Object string `json:"object"`
	Path   string `json:"path"`
	Old    any    `json:"old,omitempty"`
	New    any    `json:"new,omitempty"`
	Rule   string `json:"rule,omitempty"` // set on ignored changes

	segs []string
}

// Result is the outcome of comparing two renders.
type Result struct {
	Review   bool     `json:"-"`
	Reasons  []string `json:"reasons"`
	Changes  []Change `json:"diff"`     // need review
	Ignored  []Change `json:"ignored"`  // matched a rule
	Excluded []string `json:"excluded"` // Secrets, never compared
}

// Options tunes a comparison.
type Options struct {
	// DefaultNamespace is used for objects that render without a namespace.
	DefaultNamespace string
	Rules            *Rules
}

// Compare diffs base against candidate.
func Compare(base, cand []Object, opt Options) *Result {
	res := &Result{Reasons: []string{}, Changes: []Change{}, Ignored: []Change{}, Excluded: []string{}}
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
			res.Reasons = append(res.Reasons, "added: "+id.String())
		case !inC:
			res.Reasons = append(res.Reasons, "removed: "+id.String())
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
	if len(res.Changes) > 0 {
		res.Reasons = append(res.Reasons, fmt.Sprintf("%d change(s) match no ignore rule", len(res.Changes)))
	}
	sort.Strings(res.Excluded)
	res.Review = len(res.Reasons) > 0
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
		ch := Change{Object: id.String(), Path: k, segs: segs}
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
