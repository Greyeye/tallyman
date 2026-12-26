package argo

import (
	"context"
	"os"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// TestLiveServer reaches a real Argo CD API server over gRPC. It is skipped
// unless TALLYMAN_LIVE_ARGOCD is set to the server's URL, e.g.
// https://argocd.example. With TALLYMAN_LIVE_ARGOCD_TOKEN and
// TALLYMAN_LIVE_ARGOCD_APP it renders that app; without a token it expects
// the server to refuse the call, which still proves gRPC gets through.
func TestLiveServer(t *testing.T) {
	url := os.Getenv("TALLYMAN_LIVE_ARGOCD")
	if url == "" {
		t.Skip("set TALLYMAN_LIVE_ARGOCD to run")
	}
	token, app := os.Getenv("TALLYMAN_LIVE_ARGOCD_TOKEN"), os.Getenv("TALLYMAN_LIVE_ARGOCD_APP")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	c := client(t, url, token)
	if app == "" {
		app = "tallyman-live-test"
	}
	got, err := c.Manifests(ctx, app, "HEAD")
	if token == "" {
		if s, ok := status.FromError(unwrap(err)); !ok || s.Code() != codes.Unauthenticated {
			t.Fatalf("want a gRPC Unauthenticated error without a token, got %v", err)
		}
		t.Logf("server refused the call as expected: %v", err)
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s rendered %d manifests", app, len(got))
}

func unwrap(err error) error {
	for {
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return err
		}
		if next := u.Unwrap(); next != nil {
			err = next
		} else {
			return err
		}
	}
}
