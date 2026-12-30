// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
		p.Cluster = "ci"
		path, err := p.Write(root)
		if err != nil {
			t.Fatalf("%+v: %v", p, err)
		}
		if rel, _ := filepath.Rel(filepath.Join(root, "talos", "ci", "patches"), path); rel != want {
			t.Errorf("%+v went to %s, want %s", p, rel, want)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(string(raw), "# A Talos config patch for ") || !strings.Contains(string(raw), "https://autark8s.org/docs/latest/project/talos/") || !strings.HasSuffix(string(raw), "\nmachine: {}\n") {
			t.Errorf("%s:\n%s", want, raw)
		}
	}
}

func TestAPatchForWhatTheTopologyLacksIsRefusedAndWritesNothing(t *testing.T) {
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
		p.Cluster = "ci"
		if _, err := p.Write(root); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: %v, want %q", p, err, want)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "talos")); !os.IsNotExist(err) {
		t.Errorf("a refused patch wrote talos/: %v", err)
	}
	if _, err := (Patch{Cluster: "nope", Name: "x"}).Write(root); err == nil {
		t.Error("a patch for a cluster with no topology file was written")
	}
}

func TestAPatchThatExistsIsLeftAsItIs(t *testing.T) {
	root := patchProject(t)
	path, err := Patch{Cluster: "ci", Name: "sysctls"}.Write(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := (Patch{Cluster: "ci", Name: "sysctls"}).Write(root); err == nil || !strings.Contains(err.Error(), "exists: edit it") {
		t.Errorf("got %v", err)
	}
	if raw, _ := os.ReadFile(path); string(raw) != "mine\n" {
		t.Errorf("the patch was replaced: %s", raw)
	}
}
