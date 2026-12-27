package cmd

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/greyeye/tallyman/internal/kargo"
	"github.com/greyeye/tallyman/internal/server"
	"github.com/greyeye/tallyman/internal/telemetry"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

func newServe() *cobra.Command {
	c := &cobra.Command{
		Use:     "serve",
		Short:   "Run the HTTP service Kargo calls",
		PreRunE: func(c *cobra.Command, _ []string) error { return bind(c) },
		RunE: func(c *cobra.Command, _ []string) error {
			v := viper.GetViper()
			if v.GetString("token") == "" {
				return errors.New("token is required (set TALLYMAN_TOKEN)")
			}
			log := logger()
			// Off unless OTEL_METRICS_EXPORTER is set; see internal/telemetry.
			mp, shutdownMetrics, err := telemetry.Setup(c.Context(), Version)
			if err != nil {
				return err
			}
			defer func() {
				sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				if err := shutdownMetrics(sctx); err != nil {
					log.Warn("flushing metrics", "err", err)
				}
			}()
			if telemetry.Enabled() {
				log.Info("metrics on", "exporter", os.Getenv("OTEL_METRICS_EXPORTER"))
			}
			svc, err := buildService(mp)
			if err != nil {
				return err
			}
			timeout := v.GetDuration("timeout")
			opts := server.Options{Token: v.GetString("token"), Timeout: timeout, Log: log, Metrics: svc.Metrics}
			if v.GetBool("kargo-verify") {
				if opts.Promotions, err = promotionChecker(v); err != nil {
					return err
				}
				log.Info("kargo promotion check on", "app", v.GetString("kargo-app"), "branch", v.GetString("kargo-branch"),
					"max_age", v.GetDuration("kargo-max-age").String())
			}
			srv := &http.Server{
				Addr:              v.GetString("listen"),
				Handler:           server.Instrumented(server.Handler(svc, opts), mp),
				ReadHeaderTimeout: 5 * time.Second,
				ReadTimeout:       10 * time.Second,
				WriteTimeout:      timeout + 10*time.Second,
			}
			certFile, keyFile := v.GetString("tls-cert-file"), v.GetString("tls-key-file")
			if certFile != "" || keyFile != "" {
				cfg, err := server.TLSConfig(certFile, keyFile, 30*time.Second)
				if err != nil {
					return err
				}
				srv.TLSConfig = cfg
			}
			ctx, stop := signal.NotifyContext(c.Context(), syscall.SIGINT, syscall.SIGTERM)
			defer stop()
			go func() {
				<-ctx.Done()
				sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				if err := srv.Shutdown(sctx); err != nil {
					log.Warn("shutdown", "err", err)
				}
			}()
			if srv.TLSConfig != nil {
				log.Info("listening", "addr", srv.Addr, "tls", true)
				err = srv.ListenAndServeTLS("", "")
			} else {
				log.Info("listening", "addr", srv.Addr, "tls", false)
				err = srv.ListenAndServe()
			}
			if !errors.Is(err, http.ErrServerClosed) {
				return err
			}
			return nil
		},
	}
	serviceFlags(c)
	c.Flags().String("listen", ":8080", "listen address")
	c.Flags().String("tls-cert-file", "", "serve HTTPS with this certificate (PEM, may include the chain); reloaded when it changes")
	c.Flags().String("tls-key-file", "", "private key for --tls-cert-file")
	c.Flags().String("token", "", "token callers must send in X-Tallyman-Token (prefer TALLYMAN_TOKEN)")
	c.Flags().Bool("kargo-verify", false, "accept only requests that name a Kargo promotion running now; reads Promotions through the Kubernetes API")
	c.Flags().Duration("kargo-max-age", time.Hour, "refuse promotions that started longer ago than this (0: no limit)")
	c.Flags().String("kargo-app", kargo.DefaultApp, "Argo CD app of a promotion, from {project}, {stage} and {promotion}")
	c.Flags().String("kargo-branch", kargo.DefaultBranch, "branch the promotion pushes its candidate to, from {project}, {stage} and {promotion}")
	return c
}

func promotionChecker(v *viper.Viper) (*kargo.Checker, error) {
	app, branch := v.GetString("kargo-app"), v.GetString("kargo-branch")
	if err := kargo.CheckTemplates(app, branch); err != nil {
		return nil, err
	}
	client, err := kargo.NewClient()
	if err != nil {
		return nil, err
	}
	return &kargo.Checker{Promotions: client, MaxAge: v.GetDuration("kargo-max-age"), App: app, Branch: branch}, nil
}
