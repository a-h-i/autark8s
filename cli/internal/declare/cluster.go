// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package declare

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// Cluster states the new cluster c, and makes the keys and secrets that no sync can work out again. saved gets what was written, once all
// of it is.
func Cluster(env tool.Env, c project.NewCluster, planned *model.NewCluster, saved func(model.ClusterAdded)) syncplan.Part {
	name := c.Topology.Name
	step := syncplan.Step{
		Title: "New cluster: " + shown(topology.ClusterFile("", name)),
		Lines: []string{
			"a control plane node on " + c.Topology.Hosts[0],
			fmt.Sprintf("the API of %s is at %s", name, c.Topology.APIHostname),
			shown(topology.TalosDir("", name)) + "/: its keys, its Talos secrets and its patch folders",
			shown(topology.TofuDir("", name)) + "/: its OpenTofu root and the state's passphrase",
			fmt.Sprintf("%s/: its layers and its Flux entry, at the platform's %s", shown(topology.KubernetesDir("", name)), c.Kubernetes.Tag),
			fmt.Sprintf("%s and %s: its age key", project.File, project.SOPSFile),
		},
		Preview: func(context.Context) error { return planned.Check() },
		Run: func(ctx context.Context) error {
			added, err := planned.Save(ctx, env)
			if err != nil {
				return err
			}
			saved(added)
			return nil
		},
	}
	if planned.StateDefault() {
		step.Lines = append(step.Lines, project.File+": its state's bucket, as the default of the next clusters")
	}
	if c.Kubernetes.Signer() == nil {
		step.Messages = []syncplan.Message{{Warning: true, Stderr: true, Text: "warning: " + c.Kubernetes.Artifact + " is not oci://ghcr.io/<owner>/<repo>/kubernetes: neither Flux nor the autark8s tools verify its signature"}}
	}
	return syncplan.Part{Name: name, Steps: []syncplan.Step{step}}
}

// NextForCluster says what a person does once the cluster is stated, in order; dnsProvider is dns.infra.provider.
func NextForCluster(root string, c project.NewCluster, dnsProvider string, added model.ClusterAdded) []syncplan.Message {
	name := c.Topology.Name
	lines := []string{"  fill in the credentials, as an admin:"}
	for _, path := range added.Skeletons {
		rel, err := filepath.Rel(root, path)
		if err != nil {
			rel = path
		}
		lines = append(lines, "    sops edit "+filepath.ToSlash(rel))
	}
	lines = append(lines, "  add this public key to the project's Git repository as a read-only deploy key named flux-"+name+":", "    "+added.DeployKey)
	if dnsProvider == "" {
		lines = append(lines, "  configure DNS: autark8s dns provider add <provider> --driver <driver> --set-infra (or make the API record that `autark8s cluster sync "+name+"` prints yourself)")
	} else {
		lines = append(lines,
			fmt.Sprintf("  give %s DNS for its API, Grafana, and Radar: autark8s cluster dns writer add %s %s", name, name, dnsProvider),
			"  add an app zone (and set up its writer at the same time): autark8s cluster dns add "+name+" <zone>")
	}
	lines = append(lines,
		"  add its workers in "+shown(topology.ClusterFile("", name))+", then make the files that follow, check, and commit and push:",
		"    autark8s cluster sync "+name+" --files-only",
		"    mise run check",
		"  once its hosts are installed, configure them, which makes the cluster's bridge: autark8s host configure "+strings.Join(c.Topology.Hosts, " "))
	return []syncplan.Message{{Text: "next:", Lines: lines}}
}

func shown(path string) string { return filepath.ToSlash(path) }
