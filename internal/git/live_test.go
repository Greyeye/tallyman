package git

import (
	"context"
	"os"
	"testing"
	"time"
)

// Opt-in: TALLYMAN_LIVE_REPO=https://github.com/you/repo go test ./internal/git -run Live -v
// Optional TALLYMAN_LIVE_TOKEN for private repos. Fetches the branch and treats
// its HEAD as the candidate, so it checks format detection and fetch only.
func TestLiveFetch(t *testing.T) {
	url := os.Getenv("TALLYMAN_LIVE_REPO")
	if url == "" {
		t.Skip("TALLYMAN_LIVE_REPO not set")
	}
	r := &Repo{URL: url, Branch: "main", Dir: t.TempDir()}
	if tok := os.Getenv("TALLYMAN_LIVE_TOKEN"); tok != "" {
		r.Auth = basicAuth("git", tok)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// First sync with a placeholder to learn HEAD, then use it as the candidate.
	_, err := r.Sync(ctx, "0000000000000000000000000000000000000000", "")
	if err == nil {
		t.Fatal("placeholder candidate should not exist")
	}
	head, herr := r.repo.ResolveRevision("refs/heads/main")
	if herr != nil {
		t.Fatalf("fetch failed (%v), then: %v", err, herr)
	}
	s, err := r.Sync(ctx, head.String(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("format ok: head %s (%d chars)", s.Head, len(s.Head))
	if _, err := s.ReadFile(s.Head, "go.mod"); err != nil {
		t.Logf("go.mod not readable (fine for other repos): %v", err)
	}
}
