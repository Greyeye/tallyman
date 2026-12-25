// Package git keeps a read-only bare mirror of the GitOps repo with go-git.
package git

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/transport/http"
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
	// CandidateOnHead is true when the candidate's only parent is Head.
	CandidateOnHead bool
	repo            *gogit.Repository
}

// Sync fetches the branch and candidate/* and resolves the candidate commit.
func (r *Repo) Sync(ctx context.Context, candidate string) (*Snapshot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.repo == nil {
		repo, err := gogit.PlainOpen(r.Dir)
		if errors.Is(err, gogit.ErrRepositoryNotExists) {
			repo, err = gogit.PlainInit(r.Dir, true)
			if err == nil {
				_, err = repo.CreateRemote(&config.RemoteConfig{Name: "origin", URLs: []string{r.URL}})
			}
		}
		if err != nil {
			return nil, fmt.Errorf("open mirror: %w", err)
		}
		r.repo = repo
	}
	opts := &gogit.FetchOptions{
		RemoteName: "origin",
		RefSpecs: []config.RefSpec{
			config.RefSpec(fmt.Sprintf("+refs/heads/%s:refs/heads/%s", r.Branch, r.Branch)),
			"+refs/heads/candidate/*:refs/heads/candidate/*",
		},
		Force: true,
		Prune: true,
	}
	if r.Auth != nil {
		opts.Auth = r.Auth
	}
	err := r.repo.FetchContext(ctx, opts)
	if err != nil && !errors.Is(err, gogit.NoErrAlreadyUpToDate) {
		return nil, fmt.Errorf("fetch: %w", err)
	}

	head, err := r.repo.ResolveRevision(plumbing.Revision("refs/heads/" + r.Branch))
	if err != nil {
		return nil, fmt.Errorf("resolve %s: %w", r.Branch, err)
	}
	cand, err := r.repo.CommitObject(plumbing.NewHash(candidate))
	if err != nil {
		return nil, fmt.Errorf("candidate %s not found after fetch (is it on a candidate/* branch?): %w", candidate, err)
	}
	s := &Snapshot{Head: head.String(), Candidate: cand.Hash.String(), repo: r.repo}
	s.CandidateOnHead = len(cand.ParentHashes) == 1 && cand.ParentHashes[0] == *head
	return s, nil
}

// ReadFile returns a file as it is at the commit.
func (s *Snapshot) ReadFile(commit, path string) ([]byte, error) {
	c, err := s.repo.CommitObject(plumbing.NewHash(commit))
	if err != nil {
		return nil, err
	}
	f, err := c.File(path)
	if err != nil {
		return nil, fmt.Errorf("%s at %s: %w", path, commit[:8], err)
	}
	rd, err := f.Reader()
	if err != nil {
		return nil, err
	}
	defer rd.Close()
	return io.ReadAll(rd)
}
