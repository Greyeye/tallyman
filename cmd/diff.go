package cmd

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/greyeye/tallyman/internal/diff"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// newDiff compares two rendered manifest files. It needs no network, so it is
// the quickest way to try ignore rules on `helm template` output.
func newDiff() *cobra.Command {
	c := &cobra.Command{
		Use:   "diff",
		Short: "Compare two rendered manifest files (YAML streams) with the ignore rules",
		Example: "  helm template x chart --version 1.0.0 > old.yaml\n" +
			"  helm template x chart --version 1.0.1 > new.yaml\n" +
			"  tallyman diff --base old.yaml --candidate new.yaml --rules rules.yaml",
		PreRunE: func(c *cobra.Command, _ []string) error { return bind(c) },
		RunE: func(c *cobra.Command, _ []string) error {
			v := viper.GetViper()
			base, err := load(v.GetString("base"))
			if err != nil {
				return err
			}
			cand, err := load(v.GetString("candidate"))
			if err != nil {
				return err
			}
			var rules *diff.Rules
			if p := v.GetString("rules"); p != "" {
				data, err := os.ReadFile(p) //nolint:gosec // reads the file the user named
				if err != nil {
					return err
				}
				if rules, err = diff.ParseRules(data); err != nil {
					return err
				}
			}
			res := diff.Compare(base, cand, diff.Options{
				DefaultNamespace: v.GetString("namespace"),
				Rules:            rules,
			})
			verdict := "pass"
			if res.Review {
				verdict = "review"
			}
			out := struct {
				Verdict string `json:"result"`
				*diff.Result
			}{verdict, res}
			enc := json.NewEncoder(c.OutOrStdout())
			enc.SetIndent("", "  ")
			if err := enc.Encode(out); err != nil {
				return err
			}
			if res.Review {
				return fmt.Errorf("review needed")
			}
			return nil
		},
	}
	c.Flags().String("base", "", "rendered manifests of the current version")
	c.Flags().String("candidate", "", "rendered manifests of the new version")
	c.Flags().String("rules", "", "ignore rules file")
	c.Flags().String("namespace", "", "namespace for objects that render without one")
	_ = c.MarkFlagRequired("base")
	_ = c.MarkFlagRequired("candidate")
	return c
}

func load(path string) ([]diff.Object, error) {
	data, err := os.ReadFile(path) //nolint:gosec // reads the file the user named
	if err != nil {
		return nil, err
	}
	objs, err := diff.ParseYAMLStream(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return objs, nil
}
