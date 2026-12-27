package kargo

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynfake "k8s.io/client-go/dynamic/fake"
	k8stesting "k8s.io/client-go/testing"
	"sigs.k8s.io/yaml"
)

const (
	name   = "test.01mar9s9cw8ntvcdy5htze8csw.b49b74e"
	branch = "candidate/httpbin-test/" + name
	commit = "a46a97925a93b722164a0248a79275e2484459a1"
)

var now = time.Date(2026, 12, 26, 4, 30, 0, 0, time.UTC)

// promotion is a trimmed copy of a real one, while its validate step runs.
func promotion(t *testing.T, phase, state string) *unstructured.Unstructured {
	t.Helper()
	doc := `
apiVersion: kargo.akuity.io/v1alpha1
kind: Promotion
metadata:
  name: ` + name + `
  namespace: httpbin
  creationTimestamp: "2026-12-26T04:29:45Z"
spec:
  freight: b49b74e8a739cb43eac5cccfa0026701c2239891
  stage: test
  steps:
    - {as: "promote::candidate", uses: git-push}
status:
  phase: ` + phase + `
  startedAt: "2026-12-26T04:29:45Z"
  currentStep: 4
` + state
	u := &unstructured.Unstructured{}
	if err := yaml.Unmarshal([]byte(doc), &u.Object); err != nil {
		t.Fatal(err)
	}
	return u
}

func checker(t *testing.T, objs ...runtime.Object) (*Checker, *dynfake.FakeDynamicClient) {
	t.Helper()
	dyn := dynfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
		map[schema.GroupVersionResource]string{promotions: "PromotionList"}, objs...)
	return &Checker{
		Promotions: &Client{dyn: dyn},
		MaxAge:     time.Hour,
		App:        DefaultApp,
		Branch:     DefaultBranch,
		Now:        func() time.Time { return now },
	}, dyn
}

func TestCheckAcceptsRunningPromotion(t *testing.T) {
	pushed := `  state:
    "promote::candidate": {branch: ` + branch + `, commit: ` + commit + `}
`
	for label, state := range map[string]string{"before outputs are written": "", "with the push output": pushed} {
		for _, phase := range []string{"Running", "Pending", `""`} {
			c, _ := checker(t, promotion(t, phase, state))
			app, br, err := c.Check(context.Background(), "httpbin", name, commit)
			if err != nil {
				t.Fatalf("%s, %s: %v", label, phase, err)
			}
			if app != "httpbin-test" || br != branch {
				t.Fatalf("%s, %s: got app %q branch %q", label, phase, app, br)
			}
		}
	}
}

func TestCheckRejects(t *testing.T) {
	other := `  state:
    "promote::candidate": {branch: ` + branch + `, commit: ` + strings.Repeat("b", 40) + `}
`
	running := promotion(t, "Running", "")
	noStage := promotion(t, "Running", "")
	unstructured.RemoveNestedField(noStage.Object, "spec", "stage")

	for label, c := range map[string]struct {
		obj       runtime.Object
		project   string
		promotion string
		now       time.Time
		want      string
		reason    string
	}{
		"finished":         {promotion(t, "Succeeded", ""), "httpbin", name, now, "is Succeeded", ReasonFinished},
		"aborted":          {promotion(t, "Aborted", ""), "httpbin", name, now, "is Aborted", ReasonFinished},
		"unknown name":     {running, "httpbin", "test.other", now, "no promotion", ReasonNotFound},
		"other project":    {running, "podinfo", name, now, "no promotion", ReasonNotFound},
		"too old":          {running, "httpbin", name, now.Add(2 * time.Hour), "more than 1h0m0s", ReasonTooOld},
		"no stage":         {noStage, "httpbin", name, now, "names no stage", ReasonNoStage},
		"different commit": {promotion(t, "Running", other), "httpbin", name, now, "not " + commit, ReasonCommitMismatch},
	} {
		ch, _ := checker(t, c.obj)
		ch.Now = func() time.Time { return c.now }
		_, _, err := ch.Check(context.Background(), c.project, c.promotion, commit)
		var re *RejectedError
		if !errors.Is(err, ErrRejected) || !errors.As(err, &re) || re.Reason != c.reason || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want rejected (%s) with %q", label, err, c.reason, c.want)
		}
	}
}

func TestCheckAPIErrors(t *testing.T) {
	ch, dyn := checker(t)
	dyn.PrependReactor("get", "promotions", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(promotions.GroupResource(), name, errors.New("rbac"))
	})
	var re *RejectedError
	if _, _, err := ch.Check(context.Background(), "httpbin", name, commit); !errors.As(err, &re) || re.Reason != ReasonNotAllowed {
		t.Fatalf("forbidden: got %v, want rejected", err)
	}

	ch, dyn = checker(t)
	dyn.PrependReactor("get", "promotions", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewServiceUnavailable("down")
	})
	_, _, err := ch.Check(context.Background(), "httpbin", name, commit)
	if err == nil || errors.Is(err, ErrRejected) {
		t.Fatalf("API down: got %v, want a plain error to retry", err)
	}
}

func TestCheckTemplates(t *testing.T) {
	if err := CheckTemplates(DefaultApp, DefaultBranch); err != nil {
		t.Fatal(err)
	}
	for _, c := range [][2]string{
		{"{project}", DefaultBranch},
		{DefaultApp, "release/{promotion}"},
		{DefaultApp, "candidate/{project}-{stage}"},
	} {
		if CheckTemplates(c[0], c[1]) == nil {
			t.Errorf("%q, %q: want an error", c[0], c[1])
		}
	}
}
