// Package argo reads rendered manifests from the Argo CD API over gRPC, with
// Argo CD's own Go client.
package argo

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/url"
	"strings"
	"sync"

	"github.com/argoproj/argo-cd/v3/pkg/apiclient"
	applicationpkg "github.com/argoproj/argo-cd/v3/pkg/apiclient/application"
)

// Options says how to reach the Argo CD API server.
type Options struct {
	// URL of the API server: https://host[:port], or http://host[:port] for a
	// server running with --insecure. Without a port, 443 or 80.
	URL   string
	Token string
	// Insecure skips TLS certificate verification.
	Insecure bool
	// GRPCWeb tunnels gRPC over HTTP/1.1, for proxies that cannot pass HTTP/2.
	GRPCWeb bool
}

// Client calls the Argo CD API server with a read-only token. It keeps one
// connection open and reuses it for every call.
type Client struct {
	opts Options

	mu     sync.Mutex
	closer io.Closer
	apps   applicationpkg.ApplicationServiceClient
}

// New checks the options and returns a client. It connects on first use.
func New(opts Options) (*Client, error) {
	if _, _, err := serverAddr(opts.URL); err != nil {
		return nil, err
	}
	return &Client{opts: opts}, nil
}

// serverAddr turns the URL into the host:port the gRPC client dials, and says
// whether the connection is plain text.
func serverAddr(raw string) (addr string, plain bool, err error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", false, fmt.Errorf("argocd url %q: want https://host[:port] or http://host[:port]", raw)
	}
	switch u.Scheme {
	case "https":
	case "http":
		plain = true
	default:
		return "", false, fmt.Errorf("argocd url %q: scheme must be http or https", raw)
	}
	if strings.Trim(u.Path, "/") != "" {
		return "", false, fmt.Errorf("argocd url %q: a path is not supported", raw)
	}
	port := u.Port()
	if port == "" {
		port = "443"
		if plain {
			port = "80"
		}
	}
	return net.JoinHostPort(u.Hostname(), port), plain, nil
}

func (c *Client) appClient(ctx context.Context) (applicationpkg.ApplicationServiceClient, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.apps != nil {
		return c.apps, nil
	}
	addr, plain, err := serverAddr(c.opts.URL)
	if err != nil {
		return nil, err
	}
	// The empty ConfigPath means no argocd CLI config file is read; these
	// options override ARGOCD_SERVER and ARGOCD_AUTH_TOKEN too. Creating the
	// client calls the server once, to see whether plain gRPC gets through or
	// gRPC-web is needed, so it is bounded by ctx.
	api, err := apiclient.NewClientWithContext(ctx, &apiclient.ClientOptions{
		ServerAddr: addr,
		PlainText:  plain,
		Insecure:   c.opts.Insecure,
		GRPCWeb:    c.opts.GRPCWeb,
		AuthToken:  c.opts.Token,
		UserAgent:  "tallyman",
	})
	if err != nil {
		return nil, fmt.Errorf("argocd: %w", err)
	}
	closer, apps, err := api.NewApplicationClient()
	if err != nil {
		return nil, fmt.Errorf("argocd: %w", err)
	}
	c.closer, c.apps = closer, apps
	return apps, nil
}

// Manifests returns the app's rendered manifests, one JSON document each, at a
// git revision.
func (c *Client) Manifests(ctx context.Context, app, revision string) ([]string, error) {
	apps, err := c.appClient(ctx)
	if err != nil {
		return nil, err
	}
	res, err := apps.GetManifests(ctx, &applicationpkg.ApplicationManifestQuery{Name: &app, Revision: &revision})
	if err != nil {
		return nil, fmt.Errorf("argocd: manifests %s@%.8s: %w", app, revision, err)
	}
	if len(res.Manifests) == 0 {
		// An empty render is more likely a mistake than a real result.
		return nil, fmt.Errorf("argocd: %s@%.8s rendered no manifests", app, revision)
	}
	return res.Manifests, nil
}

// Close closes the connection, if one was opened.
func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closer == nil {
		return nil
	}
	err := c.closer.Close()
	c.closer, c.apps = nil, nil
	return err
}
