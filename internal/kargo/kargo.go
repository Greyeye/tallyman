// Package kargo checks that a validation request belongs to a Kargo promotion
// that is running now. It reads the Promotion through the Kubernetes API and
// works out the app and candidate branch from it, so a caller cannot pick
// another app, another project or an old commit.
package kargo

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	kargoapi "github.com/akuity/kargo/api/v1alpha1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/tools/clientcmd"
)

// ErrRejected marks a request that does not match a running promotion. It is
// the caller's fault, so it is never retried. Every such error is a
// *RejectedError.
var ErrRejected = errors.New("rejected")

// Why a request was rejected: a fixed set, safe as a metric attribute.
const (
	ReasonNotFound       = "promotion_not_found"
	ReasonNotAllowed     = "project_not_allowed" // no RBAC to read the project's promotions
	ReasonFinished       = "promotion_finished"
	ReasonTooOld         = "promotion_too_old"
	ReasonNoStage        = "promotion_without_stage"
	ReasonCommitMismatch = "commit_mismatch" // the promotion pushed another commit
)

// RejectedError says why a request was rejected.
type RejectedError struct {
	Reason string // one of the Reason constants
	msg    string
}

func (e *RejectedError) Error() string        { return "rejected: " + e.msg }
func (e *RejectedError) Is(target error) bool { return target == ErrRejected }

func reject(reason, format string, args ...any) error {
	return &RejectedError{Reason: reason, msg: fmt.Sprintf(format, args...)}
}

// Defaults for Checker.App and Checker.Branch: the names the Tallyman example
// promotion task uses.
const (
	DefaultApp    = "{project}-{stage}"
	DefaultBranch = "candidate/{project}-{stage}/{promotion}"
)

// Getter reads one Promotion.
type Getter interface {
	Get(ctx context.Context, namespace, name string) (*kargoapi.Promotion, error)
}

// Checker accepts a request only for a promotion that is pending or running,
// and started no longer than MaxAge ago.
type Checker struct {
	Promotions Getter
	// MaxAge bounds how long one promotion's name can be used; 0 means no limit.
	MaxAge time.Duration
	// App and Branch are templates for the Argo CD app and the candidate branch,
	// with {project}, {stage} and {promotion}.
	App, Branch string
	Now         func() time.Time // nil means time.Now
}

// CheckTemplates reports a template that cannot work: Tallyman only fetches
// candidate/* branches, and a branch without {promotion} would not tie the
// commit to one promotion.
func CheckTemplates(app, branch string) error {
	if !strings.Contains(app, "{stage}") {
		return fmt.Errorf("kargo app template %q needs {stage}", app)
	}
	if !strings.HasPrefix(branch, "candidate/") || !strings.Contains(branch, "{promotion}") {
		return fmt.Errorf("kargo branch template %q must start with candidate/ and contain {promotion}", branch)
	}
	return nil
}

// Check returns the app and candidate branch of the promotion, or an error
// wrapping ErrRejected when the request must be refused. candidate is the
// commit the caller wants validated.
func (c *Checker) Check(ctx context.Context, project, name, candidate string) (app, branch string, err error) {
	p, err := c.Promotions.Get(ctx, project, name)
	switch {
	case apierrors.IsNotFound(err):
		return "", "", reject(ReasonNotFound, "no promotion %s in project %s", name, project)
	case apierrors.IsForbidden(err):
		return "", "", reject(ReasonNotAllowed, "tallyman may not read promotions in project %s", project)
	case err != nil:
		return "", "", fmt.Errorf("read promotion %s/%s: %w", project, name, err)
	}

	switch p.Status.Phase {
	case "", kargoapi.PromotionPhasePending, kargoapi.PromotionPhaseRunning:
	default:
		return "", "", reject(ReasonFinished, "promotion %s is %s", name, p.Status.Phase)
	}
	if c.MaxAge > 0 {
		started := p.CreationTimestamp.Time
		if p.Status.StartedAt != nil {
			started = p.Status.StartedAt.Time
		}
		now := time.Now
		if c.Now != nil {
			now = c.Now
		}
		if age := now().Sub(started); age > c.MaxAge {
			return "", "", reject(ReasonTooOld, "promotion %s started %s ago, more than %s", name, age.Round(time.Second), c.MaxAge)
		}
	}
	stage := p.Spec.Stage
	if stage == "" {
		return "", "", reject(ReasonNoStage, "promotion %s names no stage", name)
	}

	r := strings.NewReplacer("{project}", project, "{stage}", stage, "{promotion}", name)
	app, branch = r.Replace(c.App), r.Replace(c.Branch)

	// Kargo may not have written the push step's output yet, so it is not
	// required; when it is there, it must name the same commit.
	if got, ok := pushedCommit(p, branch); ok && got != candidate {
		return "", "", reject(ReasonCommitMismatch, "promotion %s pushed %s to %s, not %s", name, got, branch, candidate)
	}
	return app, branch, nil
}

// pushedCommit finds the output of the step that pushed branch: a git-push
// step records {branch, commit}. Step aliases are the user's choice, so every
// output is checked.
func pushedCommit(p *kargoapi.Promotion, branch string) (string, bool) {
	if p.Status.State == nil {
		return "", false
	}
	for _, out := range p.Status.GetState() {
		m, ok := out.(map[string]any)
		if !ok || m["branch"] != branch {
			continue
		}
		if commit, ok := m["commit"].(string); ok {
			return commit, true
		}
	}
	return "", false
}

var promotions = kargoapi.GroupVersion.WithResource("promotions")

// Client reads Promotions through the Kubernetes API.
type Client struct{ dyn dynamic.Interface }

// NewClient uses the pod's ServiceAccount, or the local kubeconfig when run
// outside a cluster.
func NewClient() (*Client, error) {
	cfg, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(
		clientcmd.NewDefaultClientConfigLoadingRules(), nil).ClientConfig()
	if err != nil {
		return nil, fmt.Errorf("kubernetes config: %w", err)
	}
	dyn, err := dynamic.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	return &Client{dyn: dyn}, nil
}

// Get implements Getter.
func (c *Client) Get(ctx context.Context, namespace, name string) (*kargoapi.Promotion, error) {
	u, err := c.dyn.Resource(promotions).Namespace(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	p := &kargoapi.Promotion{}
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, p); err != nil {
		return nil, fmt.Errorf("decode promotion %s/%s: %w", namespace, name, err)
	}
	return p, nil
}
