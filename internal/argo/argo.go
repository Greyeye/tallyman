// Package argo reads rendered manifests from the Argo CD API.
package argo

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// Client calls the Argo CD API server with a read-only token.
type Client struct {
	BaseURL  string
	Token    string
	HTTP     *http.Client
}

// New returns a client with a request timeout.
func New(baseURL, token string, timeout time.Duration) *Client {
	return &Client{BaseURL: baseURL, Token: token, HTTP: &http.Client{Timeout: timeout}}
}

// Manifests returns the app's rendered manifests, one JSON document each, at a
// git revision.
func (c *Client) Manifests(ctx context.Context, app, revision string) ([]string, error) {
	u := fmt.Sprintf("%s/api/v1/applications/%s/manifests?revision=%s",
		c.BaseURL, url.PathEscape(app), url.QueryEscape(revision))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("argocd: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("argocd: manifests %s@%.8s: %s: %s", app, revision, resp.Status, truncate(string(body), 300))
	}
	var out struct {
		Manifests []string `json:"manifests"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("argocd: decode: %w", err)
	}
	if len(out.Manifests) == 0 {
		// An empty render is more likely a mistake than a real result.
		return nil, fmt.Errorf("argocd: %s@%.8s rendered no manifests", app, revision)
	}
	return out.Manifests, nil
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}
