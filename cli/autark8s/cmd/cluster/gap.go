// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"golang.org/x/mod/semver"

	"github.com/a-h-i/autark8s/cli/internal/access"
	"github.com/a-h-i/autark8s/cli/internal/tofu"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/upgrade"
)

// guardGap refuses a plan that would send a node the file's Kubernetes version outside cluster upgrade. For a plan that
// carries only the version while the nodes run another, it returns the line that says so.
func (s sync) guardGap(ctx context.Context, private string, machines tofu.Machines) (string, error) {
	if machines.NewCluster || !machines.Touched {
		return "", nil
	}
	cluster, err := topology.ReadCluster(s.env.Root(), s.cluster)
	if err != nil {
		return "", err
	}
	certificate, err := access.Mint(ctx, s.env, s.cluster, access.AdminRole, 1)
	if err != nil {
		return "", err
	}
	talosconfig, err := certificate.Talosconfig(s.env.Root(), s.cluster, private)
	if err != nil {
		return "", err
	}
	var asked []topology.Node
	var nodes []upgrade.Node
	for _, n := range cluster.Nodes {
		if !slices.Contains(machines.Created, n.Name) {
			asked = append(asked, n)
			nodes = append(nodes, upgrade.Node{Address: cluster.Address(n), ControlPlane: n.ControlPlane})
		}
	}
	answers := upgrade.Running(ctx, s.env, talosconfig, nodes)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}

	var runs, silent []string
	var controlPlane bool
	var reason error
	for i, a := range answers {
		n := asked[i]
		if a.Err != nil {
			silent = append(silent, fmt.Sprintf("could not read the Kubernetes version of %s: %v", n.Name, a.Err))
			if n.ControlPlane && reason == nil {
				reason = a.Err
			}
			continue
		}
		controlPlane = controlPlane || n.ControlPlane
		runs = append(runs, a.Versions...)
	}
	if !controlPlane {
		if reason == nil {
			reason = errors.New("the plan makes every control plane of the file")
		}
		unknown := fmt.Sprintf("could not read which Kubernetes version %s runs: %v", s.cluster, reason)
		if len(machines.Changed) == 0 {
			return unknown, nil
		}
		whose := "its"
		if len(machines.Changed) > 1 {
			whose = "their"
		}
		return "", fmt.Errorf("%s. This plan changes the machine config of %s, which could change %s Kubernetes version: sync again when a control plane answers", unknown, list(machines.Changed), whose)
	}
	for _, line := range silent {
		fmt.Fprintln(s.cmd.OutOrStdout(), line)
	}

	file := "v" + strings.TrimPrefix(cluster.KubernetesVersion, "v")
	for i := range runs {
		runs[i] = "v" + runs[i]
	}
	slices.SortFunc(runs, semver.Compare)
	runs = slices.Compact(runs)
	if slices.Equal(runs, []string{file}) {
		return "", nil
	}
	differs := fmt.Sprintf("%s runs Kubernetes %s and its file says %s", s.cluster, list(runs), file)
	ways := fmt.Sprintf("`autark8s cluster upgrade %s` to bring the cluster to the file's version, or, where every node runs the same version, set kubernetes_version to it", s.cluster)
	if len(machines.Changed) > 0 {
		return "", fmt.Errorf("%s. This plan would give %s %s at once, outside `autark8s cluster upgrade`. Before you sync, run %s", differs, list(machines.Changed), file, ways)
	}
	return differs + ", and a sync does not change what it runs. Run " + ways, nil
}

// list names the items in a sentence: "a", "a and b", "a, b and c".
func list(items []string) string {
	last := len(items) - 1
	if last < 1 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:last], ", ") + " and " + items[last]
}
