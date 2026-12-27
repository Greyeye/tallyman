package cmd

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	gohttp "github.com/go-git/go-git/v6/plumbing/transport/http"
	"github.com/greyeye/tallyman/internal/argo"
	"github.com/greyeye/tallyman/internal/git"
	"github.com/greyeye/tallyman/internal/leak"
	"github.com/greyeye/tallyman/internal/telemetry"
	"github.com/greyeye/tallyman/internal/validate"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"go.opentelemetry.io/otel/metric"
)

// serviceFlags are shared by serve and validate. Tokens are read from the
// environment (TALLYMAN_ARGOCD_TOKEN, TALLYMAN_GIT_TOKEN, TALLYMAN_TOKEN) so
// they stay out of process listings; the flags exist for local testing only.
func serviceFlags(c *cobra.Command) {
	f := c.Flags()
	f.String("repo-url", "", "GitOps repo URL (https://..., or a local path for tests)")
	f.String("branch", "main", "branch that holds the live state")
	f.String("git-dir", "", "directory for the cached bare clone (default: a temp dir)")
	f.String("git-username", "git", "username for HTTPS git auth")
	f.String("git-token", "", "token for HTTPS git auth (prefer TALLYMAN_GIT_TOKEN)")
	f.String("argocd-url", "", "Argo CD API server: https://host[:port], or http://host[:port] for plain text")
	f.String("argocd-token", "", "Argo CD API token (prefer TALLYMAN_ARGOCD_TOKEN)")
	f.Bool("argocd-insecure", false, "skip TLS certificate verification for the Argo CD API server")
	f.Bool("argocd-grpc-web", false, "use gRPC-web, for proxies in front of Argo CD that cannot pass HTTP/2")
	f.String("rules-path", "", "path of the ignore rules file inside the repo")
	f.String("namespace", "", "namespace for objects that render without one")
	f.Duration("timeout", 60*time.Second, "time limit for one validation")
	f.Bool("no-leak-scan", false, "skip the Betterleaks scan (not for production)")
}

// buildService wires a validation service. mp receives its metrics; pass a
// no-op provider when there is nowhere to send them.
func buildService(mp metric.MeterProvider) (*validate.Service, error) {
	v := viper.GetViper()
	for _, k := range []string{"repo-url", "argocd-url", "argocd-token"} {
		if v.GetString(k) == "" {
			return nil, fmt.Errorf("%s is required", k)
		}
	}
	dir := v.GetString("git-dir")
	if dir == "" {
		d, err := os.MkdirTemp("", "tallyman-git-")
		if err != nil {
			return nil, err
		}
		dir = d
	}
	repo := &git.Repo{URL: v.GetString("repo-url"), Branch: v.GetString("branch"), Dir: dir}
	if tok := v.GetString("git-token"); tok != "" {
		repo.Auth = &gohttp.BasicAuth{Username: v.GetString("git-username"), Password: tok}
	}
	var sc leak.Scanner = leak.Noop{}
	if !v.GetBool("no-leak-scan") {
		s, err := leak.New()
		if err != nil {
			return nil, fmt.Errorf("betterleaks: %w", err)
		}
		sc = s
	}
	metrics, err := telemetry.NewMetrics(mp)
	if err != nil {
		return nil, fmt.Errorf("metrics: %w", err)
	}
	ac, err := argo.New(argo.Options{
		URL:      v.GetString("argocd-url"),
		Token:    v.GetString("argocd-token"),
		Insecure: v.GetBool("argocd-insecure"),
		GRPCWeb:  v.GetBool("argocd-grpc-web"),
	})
	if err != nil {
		return nil, err
	}
	return &validate.Service{
		Git:       repo,
		Argo:      ac,
		Scanner:   sc,
		RulesPath: v.GetString("rules-path"),
		DefaultNS: v.GetString("namespace"),
		Metrics:   metrics,
	}, nil
}

func logger() *slog.Logger {
	var lvl slog.Level
	_ = lvl.UnmarshalText([]byte(viper.GetString("log-level")))
	return slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: lvl}))
}

func contextWithTimeout(c *cobra.Command, v *viper.Viper) (context.Context, context.CancelFunc) {
	return context.WithTimeout(c.Context(), v.GetDuration("timeout"))
}
