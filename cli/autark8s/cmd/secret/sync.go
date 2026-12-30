// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package secret

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/project"
)

func syncCommand() *cobra.Command {
	var check bool
	cmd := &cobra.Command{
		Use:     "sync",
		Short:   "Write .sops.yaml from autark8s.yaml, and re-encrypt the secrets to match",
		Long:    "Writes `.sops.yaml` from the admins' and the clusters' age keys in `autark8s.yaml`: a rule per cluster that has a key, and one for what only admins read. Then it re-encrypts each secret git lists whose recipients are not its rule's, with the age key of the admin who runs it. A secret that loses a recipient gets a new data key. It names each file it could not re-encrypt, and run again it does only what is left.\n\nWith `--check` it writes nothing, needs no age key, and fails naming what it would change.",
		Example: "  autark8s secret sync\n  autark8s secret sync --check",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			env, err := flags.ProjectEnv(cmd)
			if err != nil {
				return err
			}
			p := model.Open(env.Root())
			settings, err := p.Settings()
			if err != nil {
				return err
			}
			keys, err := settings.Keys()
			if err != nil {
				return err
			}
			report.Elsewhere(cmd.ErrOrStderr(), p)
			if !check {
				synced, err := project.SyncSecrets(cmd.Context(), env, keys)
				if err != nil && cmd.Context().Err() != nil {
					return fmt.Errorf("%w; run the command again to finish", err)
				}
				if err != nil {
					return err
				}
				return report.Secrets(cmd.OutOrStdout(), synced)
			}
			problems, err := project.CheckSecrets(cmd.Context(), env, keys)
			if err != nil {
				return err
			}
			if len(problems) > 0 {
				return fmt.Errorf("the secrets are not in line with %s:\n  %s", project.File, strings.Join(problems, "\n  "))
			}
			return report.Secrets(cmd.OutOrStdout(), project.SecretsSync{})
		},
	}
	cmd.Flags().BoolVar(&check, "check", false, "write nothing; fail when .sops.yaml or a secret's recipients are not current")
	return cmd
}
