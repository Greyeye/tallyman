package validate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v6"
	"github.com/go-git/go-git/v6/plumbing"
	formatcfg "github.com/go-git/go-git/v6/plumbing/format/config"
	"github.com/go-git/go-git/v6/plumbing/object"
	"github.com/greyeye/tallyman/internal/git"
	"github.com/greyeye/tallyman/internal/leak"
	"sigs.k8s.io/yaml"
)

const rules = `
ignore:
  - path: metadata.labels["helm.sh/chart"]
  - path: spec.template.spec.containers[name=*].image
    allow: tagOnly
`

// origin is a throwaway GitOps repo.
type origin struct {
	t    *testing.T
	repo *gogit.Repository
	wt   *gogit.Worktree
	dir  string
}

// formats lists the object formats every pipeline test runs against.
var formats = []formatcfg.ObjectFormat{formatcfg.SHA1, formatcfg.SHA256}

// eachFormat runs fn once per object format.
func eachFormat(t *testing.T, fn func(t *testing.T, of formatcfg.ObjectFormat)) {
	for _, of := range formats {
		t.Run(string(of), func(t *testing.T) { fn(t, of) })
	}
}

func newOrigin(t *testing.T, of formatcfg.ObjectFormat) *origin {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary needed for go-git file transport")
	}
	dir := t.TempDir()
	repo, err := gogit.PlainInit(dir, false,
		gogit.WithDefaultBranch(plumbing.NewBranchReferenceName("main")),
		gogit.WithObjectFormat(of))
	if err != nil {
		t.Fatal(err)
	}
	wt, _ := repo.Worktree()
	return &origin{t, repo, wt, dir}
}

// commit writes files and commits on the current branch.
func (o *origin) commit(msg string, files map[string]string) string {
	o.t.Helper()
	for p, c := range files {
		full := filepath.Join(o.dir, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			o.t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(c), 0o644); err != nil {
			o.t.Fatal(err)
		}
		if _, err := o.wt.Add(p); err != nil {
			o.t.Fatal(err)
		}
	}
	h, err := o.wt.Commit(msg, &gogit.CommitOptions{Author: &object.Signature{Name: "t", Email: "t@t"}})
	if err != nil {
		o.t.Fatal(err)
	}
	return h.String()
}

func (o *origin) branch(name string, from plumbing.Hash) {
	o.t.Helper()
	if err := o.wt.Checkout(&gogit.CheckoutOptions{Branch: plumbing.NewBranchReferenceName(name), Hash: from, Create: true}); err != nil {
		o.t.Fatal(err)
	}
}

func (o *origin) checkout(name string) {
	o.t.Helper()
	if err := o.wt.Checkout(&gogit.CheckoutOptions{Branch: plumbing.NewBranchReferenceName(name)}); err != nil {
		o.t.Fatal(err)
	}
}

func (o *origin) head() plumbing.Hash { h, _ := o.repo.Head(); return h.Hash() }

func manifest(chart, image string, port int, extra ...string) string {
	docs := []string{fmt.Sprintf(`apiVersion: apps/v1
kind: Deployment
metadata:
  name: app
  labels: {helm.sh/chart: %s}
spec:
  template:
    spec:
      containers:
        - name: app
          image: %s
          ports: [{containerPort: %d}]
`, chart, image, port)}
	return strings.Join(append(docs, extra...), "---\n")
}

// gitRenderer plays Argo CD: it "renders" apps/app.yaml as it is at a commit.
type gitRenderer struct{ repo *gogit.Repository }

func (g gitRenderer) Manifests(_ context.Context, _, rev string) ([]string, error) {
	c, err := g.repo.CommitObject(plumbing.NewHash(rev))
	if err != nil {
		return nil, err
	}
	f, err := c.File("apps/app.yaml")
	if err != nil {
		return nil, err
	}
	s, _ := f.Contents()
	var out []string
	for _, d := range strings.Split(s, "---\n") {
		j, err := yaml.YAMLToJSON([]byte(d))
		if err != nil {
			return nil, err
		}
		out = append(out, string(j))
	}
	return out, nil
}

func service(t *testing.T, o *origin) *Service {
	sc, err := leak.New()
	if err != nil {
		t.Fatal(err)
	}
	return &Service{
		Git:       &git.Repo{URL: o.dir, Branch: "main", Dir: t.TempDir()},
		Argo:      gitRenderer{o.repo},
		Scanner:   sc,
		RulesPath: "rules.yaml",
	}
}

// setup makes main with v1 and returns its hash.
func setup(t *testing.T, of formatcfg.ObjectFormat) (*origin, plumbing.Hash) {
	o := newOrigin(t, of)
	o.commit("v1", map[string]string{"rules.yaml": rules, "apps/app.yaml": manifest("app-1.0.0", "ghcr.io/x/app:1.0.0", 80)})
	return o, o.head()
}

func run(t *testing.T, s *Service, sha string) *Response {
	t.Helper()
	r, err := s.Run(context.Background(), Request{App: "app-test", Candidate: sha})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestSafeBumpPasses(t *testing.T) {
	eachFormat(t, func(t *testing.T, of formatcfg.ObjectFormat) {
		o, base := setup(t, of)
		o.branch("candidate/app/p1", base)
		sha := o.commit("bump", map[string]string{"apps/app.yaml": manifest("app-1.0.1", "ghcr.io/x/app:1.0.1", 80)})
		o.checkout("main")

		r := run(t, service(t, o), sha)
		if r.Result != "pass" || len(r.Ignored) != 2 {
			b, _ := json.MarshalIndent(r, "", " ")
			t.Fatalf("want pass:\n%s", b)
		}
		if r.Base != base.String() {
			t.Fatalf("base %s want %s", r.Base, base)
		}
	})
}

func TestRiskyChangeNeedsReview(t *testing.T) {
	eachFormat(t, func(t *testing.T, of formatcfg.ObjectFormat) {
		o, base := setup(t, of)
		o.branch("candidate/app/p2", base)
		sha := o.commit("port", map[string]string{"apps/app.yaml": manifest("app-1.0.1", "ghcr.io/x/app:1.0.1", 9898)})
		o.checkout("main")

		r := run(t, service(t, o), sha)
		if r.Result != "review" || len(r.Diff) != 1 || !strings.Contains(r.Diff[0].Path, "containerPort") {
			b, _ := json.MarshalIndent(r, "", " ")
			t.Fatalf("want review on port:\n%s", b)
		}
		// The reason says what changed, from what to what.
		if len(r.Reasons) != 1 || !strings.Contains(r.Reasons[0], "containerPort: 80 → 9898") {
			t.Fatalf("reason does not explain the change: %q", r.Reasons)
		}
		if !strings.Contains(r.Markdown, "#### Unexpected changes") || !strings.Contains(r.Markdown, "`9898`") ||
			!strings.Contains(r.Markdown, "expected change(s), each matched an ignore rule") {
			t.Fatalf("markdown misses the change:\n%s", r.Markdown)
		}
	})
}

func TestMainMovedNeedsReview(t *testing.T) {
	eachFormat(t, func(t *testing.T, of formatcfg.ObjectFormat) {
		o, base := setup(t, of)
		o.branch("candidate/app/p3", base)
		sha := o.commit("bump", map[string]string{"apps/app.yaml": manifest("app-1.0.1", "ghcr.io/x/app:1.0.1", 80)})
		o.checkout("main")
		o.commit("unrelated", map[string]string{"README.md": "x"}) // main moves on

		r := run(t, service(t, o), sha)
		if r.Result != "review" || !strings.Contains(strings.Join(r.Reasons, ";"), "main has moved") {
			t.Fatalf("want review for moved main: %+v", r)
		}
	})
}

// Promoting what main already has makes no commit: the candidate is main's
// HEAD. Nothing changes, so it passes; main has not moved.
func TestCandidateIsMainPasses(t *testing.T) {
	eachFormat(t, func(t *testing.T, of formatcfg.ObjectFormat) {
		o, base := setup(t, of)
		o.branch("candidate/app/p6", base)
		o.checkout("main")

		r, err := service(t, o).Run(context.Background(), Request{App: "app-test", Candidate: base.String(), Branch: "candidate/app/p6"})
		if err != nil {
			t.Fatal(err)
		}
		if r.Result != "pass" || len(r.Reasons) != 0 {
			t.Fatalf("want pass with no reasons: %+v", r)
		}
	})
}

func TestSecretsExcludedAndLeaksRedacted(t *testing.T) {
	eachFormat(t, func(t *testing.T, of formatcfg.ObjectFormat) {
		o, _ := setup(t, of)
		secret := func(v string) string {
			return "apiVersion: v1\nkind: Secret\nmetadata: {name: s}\ndata: {k: " + v + "}\n"
		}
		o.commit("with secret", map[string]string{"apps/app.yaml": manifest("app-1.0.0", "ghcr.io/x/app:1.0.0", 80, secret("YQ=="))})
		base := o.head()
		o.branch("candidate/app/p4", base)
		// Change the secret and add an AWS-style key to an env var.
		leaky := manifest("app-1.0.0", "ghcr.io/x/app:1.0.0", 80, secret("Yg=="))
		leaky = strings.Replace(leaky, "          ports:", "          env: [{name: AWS_KEY, value: AKIAZ7XQ3MBN5TWC2ERP}]\n          ports:", 1)
		sha := o.commit("leak", map[string]string{"apps/app.yaml": leaky})
		o.checkout("main")

		r := run(t, service(t, o), sha)
		b, _ := json.Marshal(r)
		if strings.Contains(string(b), "AKIAZ7XQ3MBN5TWC2ERP") || strings.Contains(string(b), "Yg==") {
			t.Fatalf("secret leaked in response: %s", b)
		}
		if !strings.Contains(strings.Join(r.Reasons, ";"), "possible secret") {
			t.Fatalf("leak not flagged: %s", b)
		}
		if r.Result != "review" || len(r.Excluded) != 1 {
			t.Fatalf("want review + 1 excluded: %s", b)
		}
	})
}

func TestCandidateMustBeBranchTip(t *testing.T) {
	eachFormat(t, func(t *testing.T, of formatcfg.ObjectFormat) {
		o, base := setup(t, of)
		o.branch("candidate/app/p5", base)
		first := o.commit("bump", map[string]string{"apps/app.yaml": manifest("app-1.0.1", "ghcr.io/x/app:1.0.1", 80)})
		tip := o.commit("bump again", map[string]string{"apps/app.yaml": manifest("app-1.0.2", "ghcr.io/x/app:1.0.2", 80)})
		o.checkout("main")
		s := service(t, o)

		if _, err := s.Run(context.Background(), Request{App: "app-test", Candidate: tip, Branch: "candidate/app/p5"}); err != nil {
			t.Fatalf("tip of its branch: %v", err)
		}
		for label, req := range map[string]Request{
			"older commit":   {App: "app-test", Candidate: first, Branch: "candidate/app/p5"},
			"main's commit":  {App: "app-test", Candidate: base.String(), Branch: "candidate/app/p5"},
			"missing branch": {App: "app-test", Candidate: tip, Branch: "candidate/app/nope"},
		} {
			if _, err := s.Run(context.Background(), req); !errors.Is(err, git.ErrNotBranchTip) {
				t.Errorf("%s: got %v, want ErrNotBranchTip", label, err)
			}
		}
	})
}

func TestUnknownCandidateIsAnError(t *testing.T) {
	eachFormat(t, func(t *testing.T, of formatcfg.ObjectFormat) {
		o, base := setup(t, of)
		_, err := service(t, o).Run(context.Background(), Request{App: "app-test", Candidate: strings.Repeat("a", len(base.String()))})
		if err == nil {
			t.Fatal("want error, not a verdict")
		}
	})
}
