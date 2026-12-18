// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package secret

import (
	"fmt"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

func newCommand() *cobra.Command {
	var s project.NewSecret
	cmd := &cobra.Command{
		Use:   "new <path> <key>...",
		Short: "Make an encrypted secrets file with empty values to fill in",
		Long: "Writes a new `*.sops.yaml` at `<path>`, relative to the project's root, holding each key with an empty value, encrypted by its rule in `.sops.yaml`. " +
			"Fill in the values with the `sops edit` command it prints: no value passes through this command.\n\n" +
			"Under `kubernetes/` the file is a Kubernetes Secret, named by `--k8s-secret`, with the keys under `stringData`, and it must sit in a cluster's own folder. Elsewhere the keys sit at the top of the file.\n\n" +
			"It refuses a file that exists, and a path no rule in `.sops.yaml` matches. The `sops-encrypted` check fails on the file until every key has a value.",
		Example: "  autark8s secret new kubernetes/production/apps/zot/s3.sops.yaml access_key secret_key --k8s-secret zot/s3\n" +
			"  autark8s secret new tofu/clusters/production/dns.sops.yaml access_key secret_key",
		Args: cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := flags.ProjectRoot(cmd)
			if err != nil {
				return err
			}
			env, err := tool.For(root)
			if err != nil {
				return err
			}
			s.Rel, s.Keys = args[0], args[1:]
			file, err := s.Write(cmd.Context(), env)
			if err != nil {
				return err
			}
			report.Created(cmd.OutOrStdout(), root, file)
			fmt.Fprintf(cmd.OutOrStdout(), "fill in its values with: mise exec -- sops edit %s\n", filepath.ToSlash(report.Path(root, file)))
			return nil
		},
	}
	cmd.Flags().StringVar(&s.Secret, "k8s-secret", "", "the Kubernetes Secret's <namespace>/<name>; needed under kubernetes/, and only there")
	cmd.Flags().StringVar(&s.Type, "type", "", "the Kubernetes Secret's type, such as kubernetes.io/dockerconfigjson (Opaque)")
	return cmd
}
