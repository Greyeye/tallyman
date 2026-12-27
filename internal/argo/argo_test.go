package argo

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	applicationpkg "github.com/argoproj/argo-cd/v3/pkg/apiclient/application"
	repoapiclient "github.com/argoproj/argo-cd/v3/reposerver/apiclient"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// fakeArgo plays the Argo CD API server's ApplicationService over gRPC.
type fakeArgo struct {
	applicationpkg.UnimplementedApplicationServiceServer
}

func (*fakeArgo) GetManifests(ctx context.Context, q *applicationpkg.ApplicationManifestQuery) (*repoapiclient.ManifestResponse, error) {
	md, _ := metadata.FromIncomingContext(ctx)
	if tok := md.Get("token"); len(tok) != 1 || tok[0] != "tok" {
		return nil, status.Error(codes.Unauthenticated, "no session information")
	}
	switch {
	case q.GetName() == "empty":
		return &repoapiclient.ManifestResponse{}, nil
	case q.GetName() != "podinfo-test":
		return nil, status.Errorf(codes.NotFound, "applications.argoproj.io %q not found", q.GetName())
	case q.GetRevision() != "abc":
		return nil, status.Errorf(codes.InvalidArgument, "unexpected revision %q", q.GetRevision())
	}
	return &repoapiclient.ManifestResponse{Manifests: []string{`{"kind":"Service"}`}}, nil
}

func serve(t *testing.T) string {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := grpc.NewServer()
	applicationpkg.RegisterApplicationServiceServer(srv, &fakeArgo{})
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	return "http://" + lis.Addr().String()
}

func client(t *testing.T, url, token string) *Client {
	t.Helper()
	c, err := New(Options{URL: url, Token: token})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func TestManifests(t *testing.T) {
	url := serve(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	c := client(t, url, "tok")
	got, err := c.Manifests(ctx, "podinfo-test", "abc")
	if err != nil || len(got) != 1 || got[0] != `{"kind":"Service"}` {
		t.Fatalf("got %v, %v", got, err)
	}
	// The connection is kept and reused.
	if _, err := c.Manifests(ctx, "podinfo-test", "abc"); err != nil {
		t.Fatal(err)
	}

	for name, call := range map[string]func() error{
		"bad token": func() error {
			_, err := client(t, url, "bad").Manifests(ctx, "podinfo-test", "abc")
			return err
		},
		"unknown app":  func() error { _, err := c.Manifests(ctx, "other", "abc"); return err },
		"empty render": func() error { _, err := c.Manifests(ctx, "empty", "abc"); return err },
	} {
		if err := call(); err == nil || !strings.HasPrefix(err.Error(), "argocd:") {
			t.Errorf("%s: want an argocd error, got %v", name, err)
		}
	}
}

func TestServerAddr(t *testing.T) {
	for _, c := range []struct {
		url, addr string
		plain     bool
		bad       bool
	}{
		{url: "https://argocd.example", addr: "argocd.example:443"},
		{url: "https://argocd.example:8443", addr: "argocd.example:8443"},
		{url: "http://argocd-server.argocd.svc", addr: "argocd-server.argocd.svc:80", plain: true},
		{url: "https://argocd.example/", addr: "argocd.example:443"},
		{url: "argocd.example:443", bad: true},
		{url: "grpc://argocd.example", bad: true},
		{url: "https://argocd.example/argo", bad: true},
	} {
		addr, plain, err := serverAddr(c.url)
		if c.bad {
			if err == nil {
				t.Errorf("%s: want error", c.url)
			}
			continue
		}
		if err != nil || addr != c.addr || plain != c.plain {
			t.Errorf("%s: got %s plain=%v err=%v, want %s plain=%v", c.url, addr, plain, err, c.addr, c.plain)
		}
	}
}
