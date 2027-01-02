// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package clustersync

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/mod/semver"

	"github.com/a-h-i/autark8s/cli/internal/access"
	"github.com/a-h-i/autark8s/cli/internal/clusterhealth"
	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/tofu"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/upgrade"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// BeforePlan is what a sync reads before OpenTofu may change the lock file, each answer with its own error.
type BeforePlan struct {
	DNS    dns.Plan
	DNSErr error
	// CA is the certificate of the cluster's Kubernetes CA.
	CA    []byte
	CAErr error
}

// GatherBeforePlan reads the DNS and the Kubernetes CA at once.
func GatherBeforePlan(ctx context.Context, env tool.Env, cluster string, d dns.Cluster) BeforePlan {
	var found BeforePlan
	var wait sync.WaitGroup
	wait.Go(func() { found.DNS, found.DNSErr = gatherDNS(ctx, env, cluster, d) })
	wait.Go(func() { found.CA, found.CAErr = access.KubernetesCA(ctx, env, cluster) })
	wait.Wait()
	return found
}

// gatherDNS lists what the cluster's DNS providers hold and what would change; a cluster with no DNS has an empty plan.
func gatherDNS(ctx context.Context, env tool.Env, cluster string, d dns.Cluster) (dns.Plan, error) {
	if !d.Stated() {
		return dns.Plan{}, nil
	}
	plan, err := d.Plan(ctx, env)
	if err != nil {
		return plan, err
	}
	if !d.MakesInfra() {
		if rel, ok := tofu.DNSFileRel(env.Root(), cluster); ok {
			plan = plan.HeldBy(rel)
		}
	}
	return plan, nil
}

// GatherVMs saves OpenTofu's plan for the cluster to file and reads its changes; it refuses one that deletes DNS. Without verbose
// only OpenTofu's warnings are shown, and the plan where it fails.
func GatherVMs(ctx context.Context, root tofu.Root, cluster, file string, verbose bool, out, errOut io.Writer) (bool, tofu.Plan, error) {
	root, err := root.WithCertificate(ctx)
	if err != nil {
		return false, tofu.Plan{}, err
	}
	plan := tofu.Root.PlanQuietly
	if verbose {
		plan = tofu.Root.Plan
	}
	changes, err := plan(root, ctx, file, out, errOut)
	if err != nil || !changes {
		return false, tofu.Plan{}, err
	}
	saved, err := root.ReadPlan(ctx, file)
	if err != nil {
		return false, tofu.Plan{}, err
	}
	if err := keepsDNS(cluster, saved.DeletedDNS()); err != nil {
		return false, tofu.Plan{}, err
	}
	return true, saved, nil
}

// GatherVersions is the facts with what the nodes run, each asked once and all at once; dir takes what it needs to reach them.
func GatherVersions(ctx context.Context, env tool.Env, cluster topology.Cluster, dir string, f Facts) (Facts, error) {
	f.Cluster, f.File = cluster.Name, upgrade.WithV(cluster.KubernetesVersion)
	if f.Machines.NewCluster {
		return f, nil
	}
	certificate, err := access.Mint(ctx, env, cluster.Name, access.AdminRole, 1)
	if err != nil {
		return f, err
	}
	talosconfig, err := certificate.Talosconfig(cluster, dir)
	if err != nil {
		return f, err
	}
	var asked []topology.Node
	for _, n := range cluster.Nodes {
		if !slices.Contains(f.Machines.Made, n.Name) {
			asked = append(asked, n)
		} else if n.ControlPlane {
			f.madeControlPlanes = append(f.madeControlPlanes, n.Name)
		}
	}
	answers := make([]Running, len(asked))
	answered := make([]bool, len(asked))
	var wait sync.WaitGroup
	for i, n := range asked {
		wait.Go(func() {
			limited, cancel := context.WithTimeout(ctx, clusterhealth.AnswerLimit)
			defer cancel()
			raw, err := env.Output(limited, nil, "talosctl", "--talosconfig", talosconfig, "--nodes", cluster.Address(n), "get", "machineconfig", "v1alpha1", "--output", "yaml")
			if err == nil {
				answers[i], answered[i] = running(raw, n.ControlPlane)
				answers[i].Name = n.Name
			}
		})
	}
	wait.Wait()
	for i, n := range asked {
		if answered[i] {
			f.Nodes = append(f.Nodes, answers[i])
		} else {
			f.Silent = append(f.Silent, Silent{n.Name, cluster.Address(n)})
		}
	}
	if f.due() && len(f.Machines.Lost) == 0 {
		f.NoQuorum = !quorum(ctx, env, talosconfig, cluster, f.Machines.Added)
	}
	return f, ctx.Err()
}

// quorum says whether etcd is healthy on more than half of the control planes not added; one alone has none to lose.
func quorum(ctx context.Context, env tool.Env, talosconfig string, cluster topology.Cluster, added []string) bool {
	var addresses []string
	for _, n := range cluster.Nodes {
		if n.ControlPlane && !slices.Contains(added, n.Name) {
			addresses = append(addresses, cluster.Address(n))
		}
	}
	if len(addresses) < 2 {
		return true
	}
	healthy := 0
	for _, etcd := range clusterhealth.EtcdHealth(ctx, env, talosconfig, addresses) {
		if etcd.Healthy {
			healthy++
		}
	}
	return 2*healthy > len(addresses)
}

// running reads the Kubernetes images' tags in what `talosctl get` printed, and whether it found each the node has.
func running(raw []byte, controlPlane bool) (Running, bool) {
	var resource struct{ Spec string }
	printed, err := yamledit.Parse(raw)
	if err != nil || printed.Docs()[0].Decode(&resource) != nil {
		return Running{}, false
	}
	config, err := yamledit.Parse([]byte(resource.Spec))
	if err != nil {
		return Running{}, false
	}
	tags := map[string]string{}
	for _, part := range config.Docs() {
		var document struct {
			Kind  string
			Image any
		}
		if part.Decode(&document) != nil {
			return Running{}, false
		}
		if image, ok := document.Image.(string); ok {
			tags[document.Kind] = tag(image)
		}
	}
	r := Running{Kubelet: tags["KubeletConfig"]}
	if controlPlane {
		r.APIServer, r.ControllerManager, r.Scheduler = tags["KubeAPIServerConfig"], tags["KubeControllerManagerConfig"], tags["KubeSchedulerConfig"]
		return r, r.Kubelet != "" && r.APIServer != "" && r.ControllerManager != "" && r.Scheduler != ""
	}
	return r, r.Kubelet != ""
}

// tag is an image's tag with a leading v, or "" when it has none that is a version.
func tag(image string) string {
	image, _, _ = strings.Cut(image, "@")
	_, t, _ := strings.Cut(image[strings.LastIndex(image, "/")+1:], ":")
	if v := upgrade.WithV(t); semver.IsValid(v) {
		return v
	}
	return ""
}

// volumesLimit is how long the cluster has for each answer about its volumes.
const volumesLimit = 20 * time.Second

// Volumes are the TopoLVM volumes that a cluster holds, each with its node, or why they can't be listed.
type Volumes struct {
	Held []string
	Err  error
}

// GatherVolumes lists the cluster's TopoLVM volumes.
func GatherVolumes(ctx context.Context, env tool.Env, cluster topology.Cluster, dir string) Volumes {
	held, err := topoLVMVolumes(ctx, env, cluster, dir)
	return Volumes{held, err}
}

func topoLVMVolumes(ctx context.Context, env tool.Env, cluster topology.Cluster, dir string) ([]string, error) {
	kubeconfig, err := access.Kubeconfig(ctx, env, cluster, dir, access.Once(volumesLimit))
	if err != nil {
		return nil, err
	}
	get := func(args ...string) ([]byte, error) {
		limited, cancel := context.WithTimeout(ctx, volumesLimit)
		defer cancel()
		return env.Output(limited, nil, "kubectl", append([]string{"--kubeconfig", kubeconfig, "get"}, args...)...)
	}
	const kind = "logicalvolumes.topolvm.io"
	crd, err := get("crd", kind, "--ignore-not-found", "-o", "name")
	if err != nil || strings.TrimSpace(string(crd)) == "" {
		return nil, err
	}
	raw, err := get(kind, "-o", "json")
	if err != nil {
		return nil, err
	}
	var list struct {
		Items *[]struct {
			Metadata struct{ Name string }
			Spec     struct{ NodeName string }
		}
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("kubectl get %s: %w", kind, err)
	}
	if list.Items == nil {
		return nil, fmt.Errorf("kubectl get %s: no list in its answer", kind)
	}
	var volumes []string
	for _, v := range *list.Items {
		volumes = append(volumes, v.Metadata.Name+" on "+v.Spec.NodeName)
	}
	return volumes, nil
}
