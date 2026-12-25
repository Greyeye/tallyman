package diff

import "testing"

func deploy(image, chartLabel, port string) Object {
	return Object{
		"apiVersion": "apps/v1", "kind": "Deployment",
		"metadata": map[string]any{
			"name": "app", "namespace": "test",
			"labels": map[string]any{"helm.sh/chart": chartLabel, "app": "app"},
		},
		"spec": map[string]any{"template": map[string]any{"spec": map[string]any{
			"containers": []any{
				map[string]any{"name": "app", "image": image, "ports": []any{map[string]any{"containerPort": port}}},
			},
		}}},
	}
}

const rules = `
ignore:
  - path: metadata.labels["helm.sh/chart"]
  - path: spec.template.spec.containers[name=*].image
    allow: tagOnly
`

func mustRules(t *testing.T) *Rules {
	t.Helper()
	r, err := ParseRules([]byte(rules))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestTagBumpPasses(t *testing.T) {
	res := Compare(
		[]Object{deploy("ghcr.io/x/app:1.0.0", "app-1.0.0", "80")},
		[]Object{deploy("ghcr.io/x/app:1.0.1", "app-1.0.1", "80")},
		Options{Rules: mustRules(t)})
	if res.Review {
		t.Fatalf("want pass, got %+v", res)
	}
	if len(res.Ignored) != 2 {
		t.Fatalf("want 2 ignored, got %d", len(res.Ignored))
	}
}

func TestRepoChangeNeedsReview(t *testing.T) {
	res := Compare(
		[]Object{deploy("ghcr.io/x/app:1.0.0", "app-1.0.0", "80")},
		[]Object{deploy("evil.io/x/app:1.0.0", "app-1.0.0", "80")},
		Options{Rules: mustRules(t)})
	if !res.Review || len(res.Changes) != 1 {
		t.Fatalf("want review with 1 change, got %+v", res)
	}
}

func TestPortChangeNeedsReview(t *testing.T) {
	res := Compare(
		[]Object{deploy("a:1", "c-1", "80")},
		[]Object{deploy("a:2", "c-2", "9898")},
		Options{Rules: mustRules(t)})
	if !res.Review {
		t.Fatal("want review")
	}
}

func TestAddedRemovedAndSecrets(t *testing.T) {
	secret := func(v string) Object {
		return Object{"apiVersion": "v1", "kind": "Secret",
			"metadata": map[string]any{"name": "s", "namespace": "test"}, "data": map[string]any{"k": v}}
	}
	res := Compare([]Object{secret("a")}, []Object{secret("b")}, Options{})
	if res.Review || len(res.Excluded) != 1 || res.Excluded[0] != "Secret/test/s" {
		t.Fatalf("secret should be excluded: %+v", res)
	}
	res = Compare(nil, []Object{deploy("a:1", "c", "80")}, Options{})
	if !res.Review {
		t.Fatal("added object must need review")
	}
}

func TestContainerReorderIsNotAChange(t *testing.T) {
	mk := func(names ...string) Object {
		var cs []any
		for _, n := range names {
			cs = append(cs, map[string]any{"name": n, "image": n + ":1"})
		}
		return Object{"apiVersion": "apps/v1", "kind": "Deployment",
			"metadata": map[string]any{"name": "a"},
			"spec":     map[string]any{"containers": cs}}
	}
	res := Compare([]Object{mk("a", "b")}, []Object{mk("b", "a")}, Options{})
	if res.Review {
		t.Fatalf("reorder flagged: %+v", res)
	}
}

func TestParsePath(t *testing.T) {
	got, err := ParsePath(`metadata.labels["helm.sh/chart"]`)
	if err != nil || len(got) != 3 || got[2] != "helm.sh/chart" {
		t.Fatalf("%v %v", got, err)
	}
	got, _ = ParsePath(`spec.containers[name=*].image`)
	if len(got) != 4 || got[2] != "[name=*]" {
		t.Fatalf("%v", got)
	}
}

func TestImageRepo(t *testing.T) {
	for in, want := range map[string]string{
		"a/b:1": "a/b", "a/b": "a/b", "localhost:5000/b:1": "localhost:5000/b", "a/b@sha256:abc": "a/b", "a/b:1@sha256:abc": "a/b",
	} {
		if got := imageRepo(in); got != want {
			t.Errorf("%s: got %s want %s", in, got, want)
		}
	}
}
