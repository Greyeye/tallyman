// Package git keeps a read-only bare mirror of the GitOps repo with go-git v6.
// It supports SHA-1 and SHA-256 repositories; the format is read from the
// remote the first time the mirror is created.
package git

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"

	gogit "github.com/go-git/go-git/v6"
	"github.com/go-git/go-git/v6/config"
	"github.com/go-git/go-git/v6/plumbing"
	"github.com/go-git/go-git/v6/plumbing/client"
	formatcfg "github.com/go-git/go-git/v6/plumbing/format/config"
	"github.com/go-git/go-git/v6/plumbing/transport/http"
	"github.com/go-git/go-git/v6/storage/memory"
)

// Repo is a cached bare clone. It only fetches; it never pushes.
type Repo struct {
	URL    string
	Branch string // usually "main"
	Dir    string
	Auth   *http.BasicAuth // nil for public or file repos

	mu   sync.Mutex
	repo *gogit.Repository
}

// Snapshot is the state of the repo after a fetch.
type Snapshot struct {
	Head      string // commit of Branch
	Candidate string
	// CandidateOnHead is true when the candidate's only parent is Head, or
	// the candidate is Head itself (a promotion that changed nothing).
	CandidateOnHead bool
	repo            *gogit.Repository
}

func (r *Repo) clientOpts() []client.Option {
	if r.Auth == nil {
		return nil
	}
	return []client.Option{client.WithHTTPAuth(r.Auth)}
}

// detectFormat asks the remote which object format it uses.
func (r *Repo) detectFormat(ctx context.Context) (formatcfg.ObjectFormat, error) {
	rem := gogit.NewRemote(memory.NewStorage(), &config.RemoteConfig{Name: "origin", URLs: []string{r.URL}})
	refs, err := rem.ListContext(ctx, &gogit.ListOptions{ClientOptions: r.clientOpts()})
	if err != nil {
		return formatcfg.UnsetObjectFormat, fmt.Errorf("list remote: %w", err)
	}
	for _, ref := range refs {
		if h := ref.Hash(); !h.IsZero() {
			return h.Format(), nil
		}
	}
	return formatcfg.DefaultObjectFormat, nil // empty remote
}

func (r *Repo) open(ctx context.Context) error {
	if r.repo != nil {
		return nil
	}
	repo, err := gogit.PlainOpen(r.Dir)
	if errors.Is(err, gogit.ErrRepositoryNotExists) {
		var of formatcfg.ObjectFormat
		if of, err = r.detectFormat(ctx); err != nil {
			return err
		}
		repo, err = gogit.PlainInit(r.Dir, true, gogit.WithObjectFormat(of))
		if err == nil {
			_, err = repo.CreateRemote(&config.RemoteConfig{Name: "origin", URLs: []string{r.URL}})
		}
	}
	if err != nil {
		return fmt.Errorf("open mirror: %w", err)
	}
	r.repo = repo
	return nil
}

// ErrNotBranchTip means the candidate is not the commit its branch points to.
var ErrNotBranchTip = errors.New("candidate is not the tip of its branch")

// Sync fetches the branch and candidate/* and resolves the candidate commit.
// When onBranch is set, the candidate must be the tip of that branch, or Sync
// returns an error wrapping ErrNotBranchTip.
func (r *Repo) Sync(ctx context.Context, candidate, onBranch string) (*Snapshot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if err := r.open(ctx); err != nil {
		return nil, err
	}
	err := r.repo.FetchContext(ctx, &gogit.FetchOptions{
		RemoteName: "origin",
		RefSpecs: []config.RefSpec{
			config.RefSpec(fmt.Sprintf("+refs/heads/%s:refs/heads/%s", r.Branch, r.Branch)),
			"+refs/heads/candidate/*:refs/heads/candidate/*",
		},
		ClientOptions: r.clientOpts(),
		Force:         true,
		Prune:         true,
	})
	if err != nil && !errors.Is(err, gogit.NoErrAlreadyUpToDate) {
		return nil, fmt.Errorf("fetch: %w", err)
	}

	head, err := r.repo.ResolveRevision(plumbing.Revision("refs/heads/" + r.Branch))
	if err != nil {
		return nil, fmt.Errorf("resolve %s: %w", r.Branch, err)
	}
	id, ok := plumbing.FromHex(candidate)
	if !ok {
		return nil, fmt.Errorf("candidate %q is not a commit id", candidate)
	}
	if onBranch != "" {
		ref, err := r.repo.Reference(plumbing.NewBranchReferenceName(onBranch), true)
		if err != nil {
			return nil, fmt.Errorf("%w: branch %s: %w", ErrNotBranchTip, onBranch, err)
		}
		if !ref.Hash().Equal(id) {
			return nil, fmt.Errorf("%w: %s is at %s, not %s", ErrNotBranchTip, onBranch, ref.Hash(), candidate)
		}
	}
	cand, err := r.repo.CommitObject(id)
	if err != nil {
		return nil, fmt.Errorf("candidate %s not found after fetch (is it on a candidate/* branch?): %w", candidate, err)
	}
	s := &Snapshot{Head: head.String(), Candidate: cand.Hash.String(), repo: r.repo}
	s.CandidateOnHead = cand.Hash.Equal(*head) ||
		(len(cand.ParentHashes) == 1 && cand.ParentHashes[0].Equal(*head))
	return s, nil
}

// ReadFile returns a file as it is at the commit.
func (s *Snapshot) ReadFile(commit, path string) ([]byte, error) {
	id, ok := plumbing.FromHex(commit)
	if !ok {
		return nil, fmt.Errorf("bad commit id %q", commit)
	}
	c, err := s.repo.CommitObject(id)
	if err != nil {
		return nil, err
	}
	f, err := c.File(path)
	if err != nil {
		return nil, fmt.Errorf("%s at %.8s: %w", path, commit, err)
	}
	rd, err := f.Reader()
	if err != nil {
		return nil, err
	}
	defer rd.Close()
	return io.ReadAll(rd)
}

// basicAuth builds HTTPS credentials.
func basicAuth(user, token string) *http.BasicAuth {
	return &http.BasicAuth{Username: user, Password: token}
}
