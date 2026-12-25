// Package cmd holds the tallyman command line.
package cmd

import (
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// Version is set at build time with -ldflags.
var Version = "dev"

func newRoot() *cobra.Command {
	root := &cobra.Command{
		Use:           "tallyman",
		Short:         "Validate Kargo auto-promotions by diffing rendered Helm manifests",
		SilenceUsage:  true,
		SilenceErrors: false,
	}
	root.PersistentFlags().String("log-level", "info", "log level: debug, info, warn, error")
	root.AddCommand(newVersion(), newDiff(), newServe(), newValidate())
	return root
}

// Execute runs the CLI.
func Execute() error { return newRoot().Execute() }

// bind lets every flag also be set as TALLYMAN_<FLAG> (dashes become underscores).
func bind(cmd *cobra.Command) error {
	v := viper.GetViper()
	v.SetEnvPrefix("TALLYMAN")
	v.SetEnvKeyReplacer(strings.NewReplacer("-", "_"))
	v.AutomaticEnv()
	return v.BindPFlags(cmd.Flags())
}
