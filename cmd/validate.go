package cmd

import (
	"encoding/json"
	"fmt"

	"github.com/greyeye/tallyman/internal/validate"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"go.opentelemetry.io/otel/metric/noop"
)

func newValidate() *cobra.Command {
	c := &cobra.Command{
		Use:     "validate",
		Short:   "Validate one candidate commit and print the verdict",
		PreRunE: func(c *cobra.Command, _ []string) error { return bind(c) },
		RunE: func(c *cobra.Command, _ []string) error {
			v := viper.GetViper()
			// A one-off run: nothing would scrape or flush its metrics.
			svc, err := buildService(noop.NewMeterProvider())
			if err != nil {
				return err
			}
			ctx, cancel := contextWithTimeout(c, v)
			defer cancel()
			res, err := svc.Run(ctx, validate.Request{App: v.GetString("app"), Candidate: v.GetString("candidate")})
			if err != nil {
				return err
			}
			enc := json.NewEncoder(c.OutOrStdout())
			enc.SetIndent("", "  ")
			if err := enc.Encode(res); err != nil {
				return err
			}
			if res.Result != "pass" {
				return fmt.Errorf("review needed")
			}
			return nil
		},
	}
	serviceFlags(c)
	c.Flags().String("app", "", "Argo CD application name")
	c.Flags().String("candidate", "", "candidate commit sha")
	_ = c.MarkFlagRequired("app")
	_ = c.MarkFlagRequired("candidate")
	return c
}
