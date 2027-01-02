// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"fmt"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

type baseDoc struct {
	path string
	text string
}

var (
	hostDoc = baseDoc{
		path: "topology/hosts/h.yaml",
		text: `name: h
region: fsn1.hetzner
address: 198.51.100.10
libvirt_uri: qemu+ssh://root@198.51.100.10/system
reserve_mib: 8192
preallocate_memory: true
cpus:
  exclusive: [0, 1]
  shared: [2, 3]
hardware:
  memory_mib: 65536
storage:
  system:
    on: nvme-a
    boot_gib: 1
    root_gib: 40
    encrypted: true
    fs: xfs
  volume_groups:
    vms:
      on: nvme-a
      size_gib: 40
      encrypted: true
`,
	}

	clusterDoc = baseDoc{
		path: "topology/clusters/ci.yaml",
		text: `name: ci
id: 7
requirements:
  data: internal
talos_version: v1.15.0
kubernetes_version: v1.37.4
extensions: []
api_hostname: k8s.ci.infra.example.com
hosts: [h]
node_pools:
  cp:
    role: controlplane
    nodes:
      cp-1:
        host: h
        vcpu: 2
        cpu_pool: exclusive
        cpu_shares: 1024
        memory_mib: 4096
        storage_pool: vms
        system_disk_gib: 20
        ip_last_octet: 10
`,
	}

	vswitchDoc = baseDoc{
		path: "topology/vswitches/ingress.yaml",
		text: `name: ingress
vlan: 4000
clusters:
  ci:
    addresses:
      - ip: 192.0.2.2
        prefix: 32
`,
	}

	projectDoc = baseDoc{
		path: "autark8s.yaml",
		text: `dns:
  default:
    host:
      primary: 9.9.9.9
      secondary: 149.112.112.112
    cluster:
      primary: 9.9.9.9
      secondary: 149.112.112.112
`,
	}
)

func fault(at, msg string) string {
	return fmt.Sprintf("  - at '%s': %s", at, msg)
}

func unknown(at, name string) string {
	return fault(at, "additional properties '"+name+"' not allowed")
}

func missing(at, name string) string {
	return fault(at, "missing property '"+name+"'")
}

func atMost(at string, got, want int) string {
	return fault(at, fmt.Sprintf("maximum: got %d, want %d", got, want))
}

func oneOf(at string, vals ...string) string {
	return fault(at, fmt.Sprintf("value must be one of %v", vals))
}

type docEdit func(t *testing.T, root *yamledit.Node)

func set(value any, keys ...string) docEdit {
	return func(_ *testing.T, root *yamledit.Node) {
		root.Set(value, keys...)
	}
}

func del(keys ...string) docEdit {
	return func(t *testing.T, root *yamledit.Node) {
		t.Helper()
		node := root.Get(keys...)
		if !node.Exists() {
			t.Fatalf("base document lacks %v", keys)
		}
		node.Remove()
	}
}

func editDoc(t *testing.T, base string, edit docEdit) []byte {
	t.Helper()
	if edit == nil {
		return []byte(base)
	}
	file, err := yamledit.Parse([]byte(base))
	if err != nil {
		t.Fatal(err)
	}
	edit(t, file.Docs()[0])
	raw, err := file.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestTopologySchemas(t *testing.T) {
	t.Parallel()

	for _, base := range []baseDoc{hostDoc, clusterDoc, vswitchDoc, projectDoc} {
		if _, err := Validate(base.path, []byte(base.text)); err != nil {
			t.Fatalf("base document %s is invalid: %v", base.path, err)
		}
	}

	rows := []struct {
		name string
		doc  baseDoc
		edit docEdit
		want []string
	}{
		{
			name: "cluster id at maximum",
			doc:  clusterDoc,
			edit: set(127, "id"),
		},
		{
			name: "cluster id above maximum",
			doc:  clusterDoc,
			edit: set(128, "id"),
			want: []string{atMost("/id", 128, 127)},
		},
		{
			name: "cluster unknown field",
			doc:  clusterDoc,
			edit: set([]string{"h"}, "host"),
			want: []string{unknown("", "host")},
		},
		{
			name: "cluster missing hosts",
			doc:  clusterDoc,
			edit: del("hosts"),
			want: []string{missing("", "hosts")},
		},
		{
			name: "VM cpu_pool outside enum",
			doc:  clusterDoc,
			edit: set("exclusiv", "node_pools", "cp", "nodes", "cp-1", "cpu_pool"),
			want: []string{oneOf("/node_pools/cp/nodes/cp-1/cpu_pool", "exclusive", "shared")},
		},
		{
			name: "host removed storage_pools key",
			doc:  hostDoc,
			edit: set([]map[string]any{{"name": "images", "type": "dir"}}, "storage_pools"),
			want: []string{unknown("", "storage_pools")},
		},
		{
			name: "host storage.system missing root_gib",
			doc:  hostDoc,
			edit: del("storage", "system", "root_gib"),
			want: []string{missing("/storage/system", "root_gib")},
		},
		{
			name: "vSwitch vlan at maximum",
			doc:  vswitchDoc,
			edit: set(4091, "vlan"),
		},
		{
			name: "vSwitch vlan above maximum",
			doc:  vswitchDoc,
			edit: set(4092, "vlan"),
			want: []string{atMost("/vlan", 4092, 4091)},
		},
		{
			name: "project removed dns.acme_email key",
			doc:  projectDoc,
			edit: set("admin@example.com", "dns", "acme_email"),
			want: []string{unknown("/dns", "acme_email")},
		},
	}

	for _, tc := range rows {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			raw := editDoc(t, tc.doc.text, tc.edit)
			_, err := Validate(tc.doc.path, raw)
			if len(tc.want) == 0 {
				if err != nil {
					t.Errorf("got %v, want valid", err)
				}
				return
			}
			want := tc.doc.path + ":\n" + strings.Join(tc.want, "\n")
			if err == nil || err.Error() != want {
				t.Errorf("got:\n%v\nwant:\n%s", err, want)
			}
		})
	}
}
