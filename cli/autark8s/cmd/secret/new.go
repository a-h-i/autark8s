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
)

func newCommand() *cobra.Command {
	var s project.NewSecret
	cmd := &cobra.Command{
		Use:   "new <path> [<key>...]",
		Short: "Make an encrypted secrets file, its values empty to fill in or generated",
		Long: "Writes a new `*.sops.yaml` at `<path>`, relative to the project's root, encrypted by its rule in `.sops.yaml`. " +
			"Each `<key>` gets an empty value, to fill in with the `sops edit` command it prints. " +
			"Each `--generate <key>` gets a random value of its own, 64 characters of `0-9a-f`, which the command does not print. " +
			"Name a key once, one way or the other; with `--generate`, a `<key>` is not needed.\n\n" +
			"Under `kubernetes/` the file is a Kubernetes Secret, named by `--k8s-secret`, with the keys under `stringData`, and it must sit in a cluster's own folder. Elsewhere the keys sit at the top of the file.\n\n" +
			"It refuses a file that exists, a path no rule in `.sops.yaml` matches, and a `--generate` key that SOPS would leave in plain text, such as one ending in `_unencrypted` outside `kubernetes/`. " +
			"The `sops-encrypted` check fails on the file until every key has a value.",
		Example: "  autark8s secret new kubernetes/production/apps/zot/s3.sops.yaml access_key secret_key --k8s-secret zot/s3\n" +
			"  autark8s secret new dns/main.sops.yaml access_key_id secret_access_key\n" +
			"  autark8s secret new --k8s-secret my-app/admin kubernetes/production/apps/my-app/admin.sops.yaml username --generate password",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(s.Generate) > 0 {
				return cobra.MinimumNArgs(1)(cmd, args)
			}
			return cobra.MinimumNArgs(2)(cmd, args)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			env, err := flags.ProjectEnv(cmd)
			if err != nil {
				return err
			}
			s.Rel, s.Keys = args[0], args[1:]
			file, err := s.Write(cmd.Context(), env)
			if err != nil {
				return err
			}
			report.Created(cmd.OutOrStdout(), env.Root(), file)
			if len(s.Keys) > 0 {
				fmt.Fprintf(cmd.OutOrStdout(), "fill in its values with: mise exec -- sops edit %s\n", filepath.ToSlash(report.Path(env.Root(), file)))
			}
			return nil
		},
	}
	cmd.Flags().StringArrayVar(&s.Generate, "generate", nil, "a key that gets a random value, which is not printed; repeat it")
	cmd.Flags().StringVar(&s.Secret, "k8s-secret", "", "the Kubernetes Secret's <namespace>/<name>; needed under kubernetes/, and only there")
	cmd.Flags().StringVar(&s.Type, "type", "", "the Kubernetes Secret's type, such as kubernetes.io/dockerconfigjson (Opaque)")
	return cmd
}
