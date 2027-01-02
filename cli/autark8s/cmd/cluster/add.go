// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"errors"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/planrun"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/buildinfo"
	"github.com/a-h-i/autark8s/cli/internal/declare"
	"github.com/a-h-i/autark8s/cli/internal/homepath"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/output"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
)

// stateFlags are the flags of the S3 state backend, with their prompts.
var stateFlags = []struct{ name, prompt string }{
	{"state-s3-bucket", "the S3-compatible bucket that holds the state"},
	{"state-s3-endpoint", "the https URL of the bucket's S3 endpoint"},
	{"state-s3-region", "the bucket's region"},
}

func addCommand(build buildinfo.Build, verify func(root string) release.Verifier) *cobra.Command {
	var c project.NewCluster
	var s3 project.S3State
	var defaultModules string
	if build.Tag() != "" {
		defaultModules = release.ModuleArtifact + "?tag=" + build.Tag()
	}
	cmd := &cobra.Command{
		Use:   "add <name>",
		Short: "Add a cluster: its files, its keys and its secrets",
		Long: "Writes every part of a new cluster that is made once: `topology/clusters/<name>.yaml` with one control plane node on the first host; `talos/<name>/` with its patch folders, its Talos secrets and the Kubernetes CA certificate; " +
			"`tofu/clusters/<name>/`, the OpenTofu root, with its state passphrase; and `kubernetes/<name>/`, the cluster's Flux entry pinned to the platform's release. " +
			"It makes the cluster's age key and Flux deploy key into `talos/<name>/bootstrap.sops.yaml`, sets `clusters.<name>.age_key` in `autark8s.yaml` and rewrites `.sops.yaml`, so the cluster can decrypt its own secrets under `kubernetes/<name>/`.\n\n" +
			"Every secret is made in memory and encrypted to the admins; none is printed. A cluster that has any part already is refused, and a run that fails leaves nothing behind.\n\n" +
			"`autark8s cluster sync <name> --files-only` then writes the files that follow from the topology, and until it has, `autark8s check` fails and names it. Run it once the topology file says what you want, such as its workers.\n\n" +
			"The OpenTofu state is kept where the `--state-s3-*` flags say, all three together, or else where `state.default` in `autark8s.yaml` says. The first cluster's state becomes the default when the project has none.\n\n" +
			"The state bucket's credentials are left empty in `backend.sops.yaml`, and the command prints how to fill them in.\n\n" +
			"Without `--modules` and `--tag` it takes this CLI's release. Given the modules on `ghcr.io` by `?tag=`, it verifies their signature with `cosign` and writes the sources by `?digest=`. It pins autark8s's own Kubernetes artifact by its verified digest too; one on a mirror or of a fork needs `--digest`.\n\n" +
			"The root makes no DNS: `autark8s cluster sync` makes the cluster's zone and API record from `dns` in `autark8s.yaml`, and without it the root only outputs the records.\n\n" +
			"Without `--api-hostname` the API's name is `k8s.<name>.<dns.infra.zone>`.\n\n" +
			"In a terminal, what is missing is asked for, and a blank answer to the API's name takes that one. Elsewhere the API's name takes it, and the command fails and names everything else that is missing. In a terminal it also asks before it writes; elsewhere it writes nothing without `--apply`.",
		Example: "  autark8s cluster add production --host xeon-w2145 --host ryzen-8700 --api-hostname k8s.production.infra.example.com\n" +
			"  autark8s cluster add ci --host xeon-w2145 --api-hostname k8s.ci.infra.example.com \\\n" +
			"    --state-s3-bucket example-tofu-state --state-s3-endpoint https://s3.region-1.example.com --state-s3-region region-1 --apply",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			env, err := flags.ProjectEnv(cmd)
			if err != nil {
				return err
			}
			root := env.Root()
			p := model.Open(root)
			if len(args) > 0 {
				c.Topology.Name = args[0]
			}
			settings, err := p.Settings()
			if err != nil {
				return err
			}
			if _, err := settings.Ingest(); err != nil {
				return err
			}
			if _, err := settings.Repo(); err != nil {
				return err
			}
			state, err := settings.DefaultState()
			if err != nil {
				return err
			}
			dns, err := settings.DNS()
			if err != nil {
				return err
			}
			apiHostname := interact.Flag(cmd, "api-hostname", "the DNS name of the cluster's API")
			if zone := dns.Infra.Zone; zone != "" {
				apiHostname = apiHostname.WithDefault(func() string { return "k8s." + c.Topology.Name + "." + zone })
			}
			required := []interact.Value{
				interact.Arg("name", "the cluster's name", &c.Topology.Name),
				interact.Flag(cmd, "host", "the hosts the cluster may run VMs on, comma-separated; the first gets the control plane node"),
				apiHostname,
			}
			if state == nil || stateGiven(cmd) {
				for _, f := range stateFlags {
					required = append(required, interact.Flag(cmd, f.name, f.prompt))
				}
			}
			if err := interact.New(cmd).Fill(required, nil); err != nil {
				return err
			}
			if stateGiven(cmd) {
				c.Tofu.State.S3 = &s3
			}
			if c.Tofu.Modules == "" {
				return errors.New("this build of autark8s is not a release: pass --modules <oci:// address | folder>")
			}
			c.Tofu.Modules = homepath.Expand(c.Tofu.Modules)
			if err := defaultRelease(build, &c.Kubernetes); err != nil {
				return err
			}
			planned, err := p.AddCluster(c, verify(root))
			if err != nil {
				return err
			}
			var added model.ClusterAdded
			plan, err := syncplan.New(declare.Cluster(env, c, planned, func(saved model.ClusterAdded) {
				added = saved
				report.Created(cmd.OutOrStdout(), root, added.Created...)
				report.Changed(cmd.OutOrStdout(), root, filepath.Join(root, project.File), filepath.Join(root, project.SOPSFile))
			}))
			if err != nil {
				return err
			}
			warn(cmd, p)
			name := c.Topology.Name
			return planrun.Run{
				Plan: plan, Subject: name, Question: "add " + name + "?", Unchanged: "nothing changed",
				Closing: func(ended syncplan.Results) []output.Part {
					if ended.Err() != nil {
						return nil
					}
					return planrun.Messages(declare.NextForCluster(root, c, dns.Infra.Provider, added)...)
				},
			}.Do(cmd)
		},
	}
	interact.AddApply(cmd)
	f := cmd.Flags()
	f.StringSliceVar(&c.Topology.Hosts, "host", nil, "a host the cluster may run VMs on; repeat it, the first gets the control plane node")
	f.StringVar(&c.Topology.APIHostname, "api-hostname", "", "the DNS name of the cluster's API (default: k8s.<name>.<dns.infra.zone>)")
	f.IntVar(&c.Topology.ID, "id", 0, "the cluster's ID, 1 to 127 (default: the lowest no cluster has)")
	f.StringVar(&c.Topology.Data, "data", "internal", "the data the cluster may hold: internal or customer")
	f.StringVar(&c.Topology.StoragePool, "storage-pool", "vms", "the first host's volume group for the node's disk")
	f.StringVar(&c.Topology.TalosVersion, "talos-version", project.DefaultTalosVersion, "the Talos version")
	f.StringVar(&c.Topology.KubernetesVersion, "kubernetes-version", project.DefaultKubernetesVersion, "the Kubernetes version")
	f.StringVar(&s3.Bucket, "state-s3-bucket", "", "the S3-compatible bucket that holds the cluster's OpenTofu state (default: state.default.s3 in autark8s.yaml)")
	f.StringVar(&s3.Endpoint, "state-s3-endpoint", "", "the https URL of the bucket's S3 endpoint")
	f.StringVar(&s3.Region, "state-s3-region", "", "the bucket's region")
	f.StringVar(&c.Tofu.Modules, "modules", defaultModules, "where the autark8s modules are: an oci:// address of the module package, with ?tag=<release> for one release, or a folder (an absolute one is written relative to the cluster's OpenTofu root); by default this CLI's release, on ghcr.io")
	f.StringVar(&c.Kubernetes.Artifact, "artifact", "", "the oci:// address of the platform's Kubernetes artifact; by default this CLI's release, on ghcr.io")
	f.StringVar(&c.Kubernetes.Tag, "tag", "", "the platform release's tag; by default this CLI's")
	f.StringVar(&c.Kubernetes.Digest, "digest", "", "the platform release's digest (sha256:...); needed with --artifact, by default the verified digest of autark8s's own release")
	f.BoolVar(&c.Kubernetes.Insecure, "insecure", false, "the platform's registry has no TLS")
	_ = cmd.RegisterFlagCompletionFunc("host", completion.Unused("host", completion.Value(completion.Host)))
	_ = cmd.RegisterFlagCompletionFunc("data", completion.Words(project.DataClasses...))
	return cmd
}

// stateGiven says whether any state flag is given.
func stateGiven(cmd *cobra.Command) bool {
	for _, f := range stateFlags {
		if cmd.Flags().Changed(f.name) {
			return true
		}
	}
	return false
}

// defaultRelease fills the artifact and the tag the flags left out from the build's release.
func defaultRelease(build buildinfo.Build, k *project.KubernetesFolder) error {
	if k.Artifact == "" {
		k.Artifact = release.PlatformArtifact
	}
	if k.Tag == "" {
		k.Tag = build.Tag()
	}
	if k.Tag == "" {
		return errors.New("this build of autark8s is not a release: pass --tag <release tag>")
	}
	return nil
}
