// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package declare

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/filechange"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/output"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// Cluster is a new cluster of the project at Root.
type Cluster struct {
	Root string
	Spec project.NewCluster
	// DNSProvider is dns.infra.provider, empty where the project states none.
	DNSProvider string
}

// Part states the cluster that planned holds, and makes the keys and secrets that no sync can work out again. saved gets what was
// written.
func (c Cluster) Part(env tool.Env, planned *model.NewCluster, saved func(model.ClusterAdded)) syncplan.Part {
	s := stated{title: "Cluster " + c.Spec.Topology.Name, changes: c.changes(planned)}
	if c.Spec.Kubernetes.Signer() == nil {
		s.messages = []syncplan.Message{{Warning: true, Stderr: true, Text: c.Spec.Kubernetes.Artifact + " is not oci://ghcr.io/<owner>/<repo>/kubernetes: neither Flux nor the autark8s tools verify its signature"}}
	}
	files := &clusterFiles{NewCluster: planned, env: env}
	return s.part(c.Spec.Topology.Name, true, files, func(model.Saved) { saved(files.added) })
}

// clusterFiles are the files of a new cluster, whose secrets are made with the tools of env as they are saved.
type clusterFiles struct {
	*model.NewCluster
	env   tool.Env
	added model.ClusterAdded
}

func (f *clusterFiles) Save(ctx context.Context) (model.Saved, error) {
	var err error
	f.added, err = f.NewCluster.Save(ctx, f.env)
	return f.added.Saved, err
}

func (c Cluster) changes(planned *model.NewCluster) []output.Change {
	spec := c.Spec.Topology
	changes := filechange.Of(c.Root, planned.Changes(), c.Folders()...).
		With(filepath.ToSlash(topology.ClusterFile("", spec.Name)),
			output.Field{Name: "API", Is: output.Known(spec.APIHostname)}, output.Field{Name: "control plane", Is: output.Known(spec.Hosts[0])}).
		With(filepath.ToSlash(topology.KubernetesDir("", spec.Name))+"/", output.Field{Name: "platform", Is: output.Known(c.Spec.Kubernetes.Tag)})
	changes = append(changes, output.Change{Action: output.Add, Kind: output.Setting, Name: "clusters." + spec.Name + ".age_key"})
	if planned.StateDefault() {
		changes = append(changes, output.Change{Action: output.Add, Kind: output.Setting, Name: "state.default", Fields: []output.Field{{Name: "s3.bucket", Is: output.Known(c.Spec.Tofu.State.S3.Bucket)}}})
	}
	return changes
}

// Folders are the cluster's own folders, from the project's root.
func (c Cluster) Folders() []string {
	name := c.Spec.Topology.Name
	return []string{
		filepath.ToSlash(topology.TalosDir("", name)),
		filepath.ToSlash(topology.TofuDir("", name)),
		filepath.ToSlash(topology.KubernetesDir("", name)),
	}
}

// Next is what a person does once the cluster is stated, added being what was written.
func (c Cluster) Next(added model.ClusterAdded) output.Next {
	name := c.Spec.Topology.Name
	next := output.Next{{Action: "add this public key to the project's Git repository as a read-only deploy key named flux-" + name, Copy: added.DeployKey}}
	for _, path := range added.Skeletons {
		next = append(next, output.Instruction{Action: "fill in the state bucket's credentials, as an admin", Command: "sops edit " + project.FromRoot(c.Root, path)})
	}
	next = append(next, output.Instruction{Action: "add its workers in " + filepath.ToSlash(topology.ClusterFile("", name))})
	if len(c.Spec.Topology.Hosts) > 1 {
		next = append(next, output.Instruction{Condition: "if its VMs are on more than one host", Action: "put it on a vSwitch", Command: "autark8s vswitch add <vswitch> --cluster " + name})
	}
	if c.DNSProvider == "" {
		next = append(next, output.Instruction{
			Action:  "at your DNS provider, add an A record for " + c.Spec.Topology.APIHostname + " with the IPv4 address of its control plane's host, or have autark8s make the records",
			Command: "autark8s dns provider add <provider> --driver <driver> --set-infra",
		})
	} else {
		next = append(next,
			output.Instruction{Action: "let " + name + " write DNS for its API, Grafana and Radar", Command: "autark8s cluster dns writer add " + name + " " + c.DNSProvider},
			output.Instruction{Condition: "for an app zone", Command: "autark8s cluster dns add " + name + " <zone>"})
	}
	return append(next,
		output.Instruction{Action: "make the files that follow", Command: "autark8s cluster sync " + name + " --files-only"},
		output.Instruction{Action: "check the project", Command: "mise run check"},
		output.Instruction{Action: "commit and push"},
		output.Instruction{Condition: "once its hosts are installed", Action: "configure them, which makes the cluster's bridge", Command: "autark8s host configure " + strings.Join(c.Spec.Topology.Hosts, " ")})
}
