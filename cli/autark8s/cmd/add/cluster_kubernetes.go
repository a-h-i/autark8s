// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package add

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/project"
)

func clusterKubernetesCommand() *cobra.Command {
	var k project.KubernetesFolder
	cmd := &cobra.Command{
		Use:     "cluster:kubernetes <name>",
		Short:   "Add a cluster's folder under kubernetes/",
		Long:    "Writes `kubernetes/<name>/`: the cluster's Flux entry, `<name>.autark8s.yaml` with the platform's release, and `controllers/`, `configs/` and `apps/` with the parts every cluster runs. The cluster must be in the topology.\n\n`cluster-vars.yaml` and `lb-pools.yaml` are not written: `autark8s-render-cluster-vars` makes them.",
		Example: "  autark8s add cluster:kubernetes production --artifact oci://ghcr.io/a-h-i/autark8s/kubernetes --tag v0.0.1",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := flags.ProjectRoot(cmd)
			if err != nil {
				return err
			}
			k.Cluster = args[0]
			paths, err := project.AddClusterKubernetes(root, k)
			report.Created(cmd.OutOrStdout(), root, paths...)
			if err == nil && k.Signer() == nil {
				fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s is not oci://ghcr.io/<owner>/<repo>/kubernetes: neither Flux nor the autark8s tools verify its signature\n", k.Artifact)
			}
			return err
		},
	}
	cmd.Flags().StringVar(&k.Artifact, "artifact", "", "the oci:// address of the platform's Kubernetes artifact")
	cmd.Flags().StringVar(&k.Tag, "tag", "", "the release's tag")
	cmd.Flags().StringVar(&k.Digest, "digest", "", "the release's digest (sha256:...), to pin it")
	cmd.Flags().BoolVar(&k.Insecure, "insecure", false, "the registry has no TLS")
	_ = cmd.MarkFlagRequired("artifact")
	_ = cmd.MarkFlagRequired("tag")
	return cmd
}
