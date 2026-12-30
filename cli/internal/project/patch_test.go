// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// patchOf is the patch's file for the cluster ci.
func patchOf(t *testing.T, root string, p Patch) (FileText, error) {
	t.Helper()
	c, err := topology.ReadCluster(root, "ci")
	if err != nil {
		t.Fatal(err)
	}
	return p.File(root, c)
}

// patchProject is a project whose cluster ci has the pools cp (control plane, ci-cp-1) and runners (worker, ci-r-1).
func patchProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "topology", "clusters")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	cluster := "name: ci\nid: 5\nkubernetes_version: v1.37.4\napi_hostname: api.ci.example.com\nhosts: [h]\nrequirements: { data: internal }\ntalos_version: v1.15.0\nextensions: []\nnode_pools:\n" +
		"  cp:\n    role: controlplane\n    nodes:\n      ci-cp-1: { host: h, ip_last_octet: 10, vcpu: 1, cpu_pool: shared, cpu_shares: 1024, memory_mib: 1024, storage_pool: vms, system_disk_gib: 10 }\n" +
		"  runners:\n    role: worker\n    nodes:\n      ci-r-1: { host: h, ip_last_octet: 11, vcpu: 1, cpu_pool: shared, cpu_shares: 1024, memory_mib: 1024, storage_pool: vms, system_disk_gib: 10 }\n"
	if err := os.WriteFile(filepath.Join(dir, "ci.yaml"), []byte(cluster), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestAPatchGoesInTheFolderOfTheNodesItIsFor(t *testing.T) {
	root := patchProject(t)
	for want, p := range map[string]Patch{
		"all/sysctls.yaml":        {Name: "sysctls"},
		"worker/kubelet.yaml":     {Name: "kubelet", Role: "worker"},
		"controlplane/audit.yaml": {Name: "audit", Role: "controlplane"},
		"pools/runners/disk.yaml": {Name: "disk", Pool: "runners"},
		"nodes/ci-r-1.yaml":       {Node: "ci-r-1"},
	} {
		file, err := patchOf(t, root, p)
		if err != nil {
			t.Fatalf("%+v: %v", p, err)
		}
		if rel, _ := filepath.Rel(filepath.Join(root, "talos", "ci", "patches"), file.Path); rel != want {
			t.Errorf("%+v went to %s, want %s", p, rel, want)
		}
		raw := file.Text
		if !strings.HasPrefix(string(raw), "# A Talos config patch for ") || !strings.Contains(string(raw), "https://autark8s.org/docs/latest/project/talos/") || !strings.HasSuffix(string(raw), "\nmachine: {}\n") {
			t.Errorf("%s:\n%s", want, raw)
		}
	}
}

func TestAPatchForWhatTheTopologyLacksIsRefused(t *testing.T) {
	root := patchProject(t)
	for p, want := range map[Patch]string{
		{Name: "x", Pool: "gpu"}:                "ci has no node pool gpu (pools: cp, runners)",
		{Node: "ci-w-9"}:                        "ci has no node ci-w-9 (nodes: ci-cp-1, ci-r-1)",
		{Name: "x", Role: "infra"}:              `a role is controlplane or worker: "infra"`,
		{Name: "X Y"}:                           `a patch's name is lower-case letters, digits and hyphens: "X Y"`,
		{}:                                      "give the patch a name, or --node <vm>",
		{Name: "x", Node: "ci-r-1"}:             "a patch for one node is named after it",
		{Name: "x", Role: "worker", Pool: "cp"}: "give --role or --pool, not both",
	} {
		if _, err := patchOf(t, root, p); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: %v, want %q", p, err, want)
		}
	}
}

func TestAPatchThatExistsIsRefused(t *testing.T) {
	root := patchProject(t)
	if err := writeNew(filepath.Join(root, "talos/ci/patches/all/sysctls.yaml"), []byte("mine\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := patchOf(t, root, Patch{Name: "sysctls"}); err == nil || !strings.Contains(err.Error(), "exists: edit it") {
		t.Errorf("got %v", err)
	}
}
