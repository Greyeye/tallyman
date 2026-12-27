package diff

import (
	"strings"

	"encoding/json"
	"fmt"
	"strconv"

	"sigs.k8s.io/yaml"
)

// Object is one rendered Kubernetes manifest.
type Object map[string]any

// ID identifies an object across the two renders.
type ID struct {
	APIVersion string
	Kind       string
	Namespace  string
	Name       string
}

func (id ID) String() string {
	if id.Namespace == "" {
		return fmt.Sprintf("%s/%s", id.Kind, id.Name)
	}
	return fmt.Sprintf("%s/%s/%s", id.Kind, id.Namespace, id.Name)
}

// ParseManifests decodes the JSON documents returned by the Argo CD manifests
// endpoint. Documents that are empty or not objects are skipped.
func ParseManifests(docs []string) ([]Object, error) {
	var out []Object
	for i, d := range docs {
		if d == "" {
			continue
		}
		var o Object
		if err := json.Unmarshal([]byte(d), &o); err != nil {
			return nil, fmt.Errorf("manifest %d: %w", i, err)
		}
		if len(o) == 0 {
			continue
		}
		out = append(out, o)
	}
	return out, nil
}

func (o Object) str(path ...string) string {
	var cur any = map[string]any(o)
	for _, p := range path {
		m, ok := cur.(map[string]any)
		if !ok {
			return ""
		}
		cur = m[p]
	}
	s, _ := cur.(string)
	return s
}

// ID returns the object's identity; defaultNS fills a missing namespace.
func (o Object) ID(defaultNS string) ID {
	ns := o.str("metadata", "namespace")
	if ns == "" {
		ns = defaultNS
	}
	return ID{o.str("apiVersion"), o.str("kind"), ns, o.str("metadata", "name")}
}

// flatten turns an object into leaf paths. Lists whose items all have a string
// "name" (and no duplicates) are keyed by name, so reordering is not a change.
func flatten(v any, prefix []string, out map[string]leaf) {
	switch t := v.(type) {
	case map[string]any:
		if len(t) == 0 {
			out[key(prefix)] = leaf{prefix, t}
			return
		}
		for k, c := range t {
			flatten(c, appendSeg(prefix, k), out)
		}
	case []any:
		if len(t) == 0 {
			out[key(prefix)] = leaf{prefix, t}
			return
		}
		names := listNames(t)
		for i, c := range t {
			seg := "[" + strconv.Itoa(i) + "]"
			if names != nil {
				seg = "[name=" + names[i] + "]"
			}
			flatten(c, appendSeg(prefix, seg), out)
		}
	default:
		out[key(prefix)] = leaf{prefix, v}
	}
}

type leaf struct {
	path  []string
	value any
}

func listNames(l []any) []string {
	seen := map[string]bool{}
	names := make([]string, len(l))
	for i, it := range l {
		m, ok := it.(map[string]any)
		if !ok {
			return nil
		}
		n, ok := m["name"].(string)
		if !ok || seen[n] {
			return nil
		}
		seen[n] = true
		names[i] = n
	}
	return names
}

func appendSeg(p []string, s string) []string {
	n := make([]string, len(p)+1)
	copy(n, p)
	n[len(p)] = s
	return n
}

func key(p []string) string { return formatPath(p) }

// ParseYAMLStream decodes a multi-document YAML stream, such as the output of
// `helm template`.
func ParseYAMLStream(data []byte) ([]Object, error) {
	var docs []string
	for _, part := range splitDocs(string(data)) {
		j, err := yaml.YAMLToJSON([]byte(part))
		if err != nil {
			return nil, err
		}
		if string(j) == "null" {
			continue
		}
		docs = append(docs, string(j))
	}
	return ParseManifests(docs)
}

func splitDocs(s string) []string {
	var out []string
	var cur strings.Builder
	for _, line := range strings.Split(s, "\n") {
		if strings.HasPrefix(line, "---") {
			out = append(out, cur.String())
			cur.Reset()
			continue
		}
		cur.WriteString(line + "\n")
	}
	return append(out, cur.String())
}
