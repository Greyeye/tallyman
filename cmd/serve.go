package cmd

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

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
			srv := &http.Server{
				Addr:              v.GetString("listen"),
				Handler:           server.Instrumented(server.Handler(svc, v.GetString("token"), timeout, log), mp),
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
	return c
}
