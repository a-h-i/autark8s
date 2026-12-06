// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package state holds the state command and its subcommands.
package state

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/internal/project"
)

// Command returns the state command.
func Command() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "state",
		Short: "Manage where the clusters' OpenTofu state is kept",
	}
	cmd.AddCommand(setCommand())
	return cmd
}

func setCommand() *cobra.Command {
	var bucket, region, endpoint string
	cmd := &cobra.Command{
		Use:     "set",
		Short:   "Set the bucket that holds every cluster's OpenTofu state",
		Long:    "Writes `state` in `" + project.File + "`: an S3-compatible bucket, its region and its endpoint. `autark8s add cluster:tofu` writes them into each root it adds; a root already there keeps what it has. The bucket is not created.",
		Example: "  autark8s state set --bucket example-tofu-state --region region-1 --endpoint https://s3.region-1.example.com",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := flags.ProjectRoot(cmd)
			if err != nil {
				return err
			}
			if err := project.SetState(root, bucket, region, endpoint); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "changed %s: state\n", project.File)
			return nil
		},
	}
	cmd.Flags().StringVar(&bucket, "bucket", "", "the bucket's name")
	cmd.Flags().StringVar(&region, "region", "", "the bucket's region")
	cmd.Flags().StringVar(&endpoint, "endpoint", "", "the https URL of the bucket's S3 endpoint")
	for _, name := range []string{"bucket", "region", "endpoint"} {
		_ = cmd.MarkFlagRequired(name)
	}
	return cmd
}
