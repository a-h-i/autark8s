// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package topologytest provides test helpers for callers that read whole topology files.
package topologytest

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// Cluster is the text of a cluster's topology file with every field it lacks that its schema requires; its hosts are then those of
// its VMs.
func Cluster(t *testing.T, text string) string {
	t.Helper()
	file, err := yamledit.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	root := file.Docs()[0]
	var stated struct {
		Name  string `yaml:"name"`
		Pools map[string]struct {
			Nodes map[string]map[string]any `yaml:"nodes"`
		} `yaml:"node_pools"`
	}
	if err := root.Decode(&stated); err != nil {
		t.Fatal(err)
	}
	var hosts []string
	octet := 10
	for pool, p := range stated.Pools {
		for name, node := range p.Nodes {
			octet++
			for field, value := range map[string]any{
				"vcpu": 2, "cpu_pool": "shared", "cpu_shares": 1024, "memory_mib": 2048, "storage_pool": "vms", "system_disk_gib": 20, "ip_last_octet": octet,
			} {
				if _, has := node[field]; !has {
					root.Set(value, "node_pools", pool, "nodes", name, field)
				}
			}
			disks, _ := node["data_disks"].(map[string]any)
			for disk, d := range disks {
				if fields, _ := d.(map[string]any); fields["gib"] == nil {
					root.Set(10, "node_pools", pool, "nodes", name, "data_disks", disk, "gib")
				}
			}
			if host, _ := node["host"].(string); !slices.Contains(hosts, host) {
				hosts = append(hosts, host)
			}
		}
	}
	slices.Sort(hosts)
	return whole(t, file, [][2]string{
		{"id", "7"}, {"requirements", "{ data: internal }"}, {"talos_version", "v1.15.0"}, {"kubernetes_version", "v1.37.4"}, {"extensions", "[]"},
		{"api_hostname", "k8s." + stated.Name + ".infra.example.com"}, {"hosts", "[" + strings.Join(hosts, ", ") + "]"}, {"node_pools", "{}"},
	})
}

// Host is the text of a host's topology file with every field it lacks that its schema requires.
func Host(t *testing.T, text string) string {
	t.Helper()
	file, err := yamledit.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	root := file.Docs()[0]
	var stated struct {
		Name    string `yaml:"name"`
		Storage *struct {
			System map[string]any            `yaml:"system"`
			Groups map[string]map[string]any `yaml:"volume_groups"`
		} `yaml:"storage"`
	}
	if err := root.Decode(&stated); err != nil {
		t.Fatal(err)
	}
	if stated.Storage != nil {
		var drive any
		for group, fields := range stated.Storage.Groups {
			drive = fields["on"]
			if _, has := fields["encrypted"]; !has {
				root.Set(true, "storage", "volume_groups", group, "encrypted")
			}
		}
		if stated.Storage.System == nil {
			root.Set(map[string]any{"on": drive, "boot_gib": 1, "root_gib": 20, "encrypted": true, "fs": "xfs"}, "storage", "system")
		}
	}
	return whole(t, file, [][2]string{
		// A libvirt server of its own, by the host's name.
		{"region", "test"}, {"address", "203.0.113.1"}, {"libvirt_uri", "qemu+ssh://root@" + stated.Name + "/system"}, {"reserve_mib", "0"},
		{"cpus", "{ exclusive: [], shared: [0, 1] }"}, {"hardware", "{ memory_mib: 65536 }"},
	})
}

// whole is the file's text after those of the fields it lacks.
func whole(t *testing.T, file *yamledit.File, fields [][2]string) string {
	t.Helper()
	text, err := file.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	var lacking strings.Builder
	for _, field := range fields {
		if !file.Docs()[0].Get(field[0]).Exists() {
			fmt.Fprintf(&lacking, "%s: %s\n", field[0], field[1])
		}
	}
	return lacking.String() + string(text)
}
