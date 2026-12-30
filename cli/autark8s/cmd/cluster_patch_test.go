// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPatchAddWritesThePatchWhereItsFlagsSay(t *testing.T) {
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "topology", "clusters", "ci.yaml"),
		"name: ci\nid: 1\nkubernetes_version: v1.37.4\napi_hostname: api.ci.example.com\nhosts: [a]\nrequirements: { data: internal }\ntalos_version: v1.15.0\nextensions: []\nnode_pools:\n  runners:\n    role: worker\n    nodes:\n      ci-1: { host: a, ip_last_octet: 10, vcpu: 1, cpu_pool: shared, cpu_shares: 1024, memory_mib: 1024, storage_pool: vms, system_disk_gib: 10 }\n")
	for want, args := range map[string][]string{
		"all/sysctls.yaml":        {"sysctls"},
		"worker/kubelet.yaml":     {"kubelet", "--role", "worker"},
		"pools/runners/disk.yaml": {"disk", "--pool", "runners"},
		"nodes/ci-1.yaml":         {"--node", "ci-1"},
	} {
		out, err := run(t, append([]string{"--project", root, "cluster", "patch", "add", "ci"}, args...)...)
		path := "talos/ci/patches/" + want
		if err != nil || out != "created "+path+"\n" {
			t.Errorf("%v: %v, printed %q", args, err, out)
		}
		if _, err := os.Stat(filepath.Join(root, path)); err != nil {
			t.Error(err)
		}
	}
}
