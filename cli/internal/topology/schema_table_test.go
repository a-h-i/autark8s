// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"fmt"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/topology/topologytest"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

type baseDoc struct {
	path string
	text string
}

func fault(at, msg string) string {
	return fmt.Sprintf("  - at '%s': %s", at, msg)
}

func unknown(at, name string) string {
	return fault(at, "additional properties '"+name+"' not allowed")
}

func missing(at, name string) string {
	return fault(at, "missing property '"+name+"'")
}

func atLeast(at string, got, want int) string {
	return fault(at, fmt.Sprintf("minimum: got %d, want %d", got, want))
}

func atMost(at string, got, want int) string {
	return fault(at, fmt.Sprintf("maximum: got %d, want %d", got, want))
}

func oneOf(at string, vals ...string) string {
	return fault(at, fmt.Sprintf("value must be one of %v", vals))
}

func notAllowed(at string) string {
	return fault(at, "not allowed")
}

func expected(at, want string) string {
	return fault(at, "expected "+want)
}

func invalidFormat(at, want string) string {
	return fault(at, "invalid "+want+" format")
}

func failed(at, keyword string) string {
	return fault(at, "failed "+keyword+" validation")
}

func badKey(key, section string) string {
	return "  - invalid propertyName '" + key + "' in " + section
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

func both(first, second docEdit) docEdit {
	return func(t *testing.T, root *yamledit.Node) {
		t.Helper()
		first(t, root)
		second(t, root)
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

func acmeIssuer(server, email, challenge string) map[string]any {
	acme := map[string]any{"server": server, "challenge": challenge}
	if email != "" {
		acme["email"] = email
	}
	return map[string]any{"issuers": map[string]any{"a": map[string]any{"acme": acme}}}
}

func vswitchAddress(entry map[string]any) map[string]any {
	return map[string]any{"ci": map[string]any{"addresses": []any{entry}}}
}

func TestTopologySchemas(t *testing.T) {
	t.Parallel()

	hostDoc := baseDoc{
		path: "topology/hosts/h.yaml",
		text: topologytest.Host(t, "name: h\n"),
	}
	hostStorageDoc := baseDoc{
		path: hostDoc.path,
		text: topologytest.Host(t, "name: h\nstorage: { volume_groups: { vms: { on: nvme-a } } }\n"),
	}
	clusterDoc := baseDoc{
		path: "topology/clusters/ci.yaml",
		text: topologytest.Cluster(t, "name: ci\nnode_pools: { cp: { role: controlplane, nodes: { cp-1: { host: h } } } }\n"),
	}
	workerClusterDoc := baseDoc{
		path: clusterDoc.path,
		text: topologytest.Cluster(t, "name: ci\nnode_pools: { workers: { role: worker, nodes: { w-1: { host: h } } } }\n"),
	}
	vswitchDoc := baseDoc{
		path: "topology/vswitches/ingress.yaml",
		text: "name: ingress\nclusters: {}\n",
	}
	projectDoc := baseDoc{
		path: "autark8s.yaml",
		text: "{}\n",
	}

	const vmAt = "/node_pools/cp/nodes/cp-1"
	const acmeAt = "/certificates/issuers/a/acme"
	s3Backend := map[string]any{"bucket": "example-state", "region": "region-1", "endpoint": "https://s3.example.com"}

	rows := []struct {
		name string
		doc  baseDoc
		edit docEdit
		want []string
	}{
		// Host schema
		{
			name: "host base document",
			doc:  hostDoc,
		},
		{
			name: "host storage base document",
			doc:  hostStorageDoc,
		},
		{
			name: "host removed storage_pools key",
			doc:  hostDoc,
			edit: set([]map[string]any{{"name": "images", "type": "dir"}}, "storage_pools"),
			want: []string{unknown("", "storage_pools")},
		},
		{
			name: "host hardware.memory_mib not an integer",
			doc:  hostDoc,
			edit: set("lots", "hardware", "memory_mib"),
			want: []string{expected("/hardware/memory_mib", "integer")},
		},
		{
			name: "host with IPv4 and IPv6 dns",
			doc:  hostDoc,
			edit: set(map[string]any{"primary": "1.1.1.1", "secondary": "2606:4700:4700::1111"}, "dns"),
		},
		{
			name: "host dns missing secondary",
			doc:  hostDoc,
			edit: set(map[string]any{"primary": "1.1.1.1"}, "dns"),
			want: []string{missing("/dns", "secondary")},
		},
		{
			name: "host storage.system unknown key drive",
			doc:  hostStorageDoc,
			edit: set("nvme-a", "storage", "system", "drive"),
			want: []string{unknown("/storage/system", "drive")},
		},
		{
			name: "host storage.system missing on",
			doc:  hostStorageDoc,
			edit: del("storage", "system", "on"),
			want: []string{missing("/storage/system", "on")},
		},
		{
			name: "host storage.system missing root_gib",
			doc:  hostStorageDoc,
			edit: del("storage", "system", "root_gib"),
			want: []string{missing("/storage/system", "root_gib")},
		},
		{
			name: "host storage array non-mirror raid",
			doc:  hostStorageDoc,
			edit: set(map[string]any{"hdd": map[string]any{"raid": 5, "drives": []string{"ata-a", "ata-b"}}}, "storage", "arrays"),
			want: []string{failed("/storage/arrays/hdd/raid", "const")},
		},
		{
			name: "host storage volume_group missing encrypted",
			doc:  hostStorageDoc,
			edit: del("storage", "volume_groups", "vms", "encrypted"),
			want: []string{missing("/storage/volume_groups/vms", "encrypted")},
		},
		{
			name: "host storage volume_group named images",
			doc:  hostStorageDoc,
			edit: set(map[string]any{"on": "nvme-a", "encrypted": true}, "storage", "volume_groups", "images"),
			want: []string{badKey("images", "volume_groups")},
		},

		// Cluster schema
		{
			name: "cluster base document",
			doc:  clusterDoc,
		},
		{
			name: "cluster id at minimum",
			doc:  clusterDoc,
			edit: set(1, "id"),
		},
		{
			name: "cluster id below minimum",
			doc:  clusterDoc,
			edit: set(0, "id"),
			want: []string{atLeast("/id", 0, 1)},
		},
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
			name: "cluster typo host for hosts",
			doc:  clusterDoc,
			edit: both(set([]string{"h"}, "host"), del("hosts")),
			want: []string{
				unknown("", "host"),
				missing("", "hosts"),
			},
		},
		{
			name: "cluster with dns.resolvers",
			doc:  clusterDoc,
			edit: set(map[string]any{"primary": "1.1.1.1", "secondary": "1.0.0.1"}, "dns", "resolvers"),
		},
		{
			name: "cluster dns.resolvers missing secondary",
			doc:  clusterDoc,
			edit: set(map[string]any{"primary": "1.1.1.1"}, "dns", "resolvers"),
			want: []string{missing("/dns/resolvers", "secondary")},
		},
		{
			name: "VM cpu_pool outside enum",
			doc:  clusterDoc,
			edit: set("exclusiv", "node_pools", "cp", "nodes", "cp-1", "cpu_pool"),
			want: []string{oneOf(vmAt+"/cpu_pool", "exclusive", "shared")},
		},
		{
			name: "VM missing cpu_shares",
			doc:  clusterDoc,
			edit: del("node_pools", "cp", "nodes", "cp-1", "cpu_shares"),
			want: []string{missing(vmAt, "cpu_shares")},
		},
		{
			name: "VM removed ip key",
			doc:  clusterDoc,
			edit: set("10.32.2.9", "node_pools", "cp", "nodes", "cp-1", "ip"),
			want: []string{unknown(vmAt, "ip")},
		},
		{
			name: "worker VM unknown field data_disk",
			doc:  workerClusterDoc,
			edit: set(map[string]any{"ssd": map[string]any{"gib": 10}}, "node_pools", "workers", "nodes", "w-1", "data_disk"),
			want: []string{unknown("/node_pools/workers/nodes/w-1", "data_disk")},
		},
		{
			name: "VM ip_last_octet at minimum",
			doc:  clusterDoc,
			edit: set(10, "node_pools", "cp", "nodes", "cp-1", "ip_last_octet"),
		},
		{
			name: "VM ip_last_octet below minimum",
			doc:  clusterDoc,
			edit: set(9, "node_pools", "cp", "nodes", "cp-1", "ip_last_octet"),
			want: []string{atLeast(vmAt+"/ip_last_octet", 9, 10)},
		},
		{
			name: "VM ip_last_octet at maximum",
			doc:  clusterDoc,
			edit: set(254, "node_pools", "cp", "nodes", "cp-1", "ip_last_octet"),
		},
		{
			name: "VM ip_last_octet above maximum",
			doc:  clusterDoc,
			edit: set(255, "node_pools", "cp", "nodes", "cp-1", "ip_last_octet"),
			want: []string{atMost(vmAt+"/ip_last_octet", 255, 254)},
		},
		{
			name: "cluster certificates.issuers empty list",
			doc:  clusterDoc,
			edit: set(map[string]any{"issuers": []any{}}, "certificates"),
		},
		{
			name: "cluster certificates.issuers named",
			doc:  clusterDoc,
			edit: set(map[string]any{"issuers": []string{"letsencrypt-dns01", "selfsigned"}}, "certificates"),
		},
		{
			name: "cluster certificates missing issuers",
			doc:  clusterDoc,
			edit: set(map[string]any{}, "certificates"),
			want: []string{missing("/certificates", "issuers")},
		},
		{
			name: "cluster certificates unknown field",
			doc:  clusterDoc,
			edit: set(map[string]any{"issuers": []any{}, "extra": true}, "certificates"),
			want: []string{unknown("/certificates", "extra")},
		},
		{
			name: "cluster certificates.issuers not an array",
			doc:  clusterDoc,
			edit: set(map[string]any{"issuers": "selfsigned"}, "certificates"),
			want: []string{expected("/certificates/issuers", "array")},
		},
		{
			name: "cluster certificates.issuers invalid name",
			doc:  clusterDoc,
			edit: set(map[string]any{"issuers": []string{"Bad"}}, "certificates"),
			want: []string{failed("/certificates/issuers/0", "pattern")},
		},
		{
			name: "cluster certificates.issuers duplicate",
			doc:  clusterDoc,
			edit: set(map[string]any{"issuers": []string{"selfsigned", "selfsigned"}}, "certificates"),
			want: []string{failed("/certificates/issuers", "uniqueItems")},
		},

		// vSwitch schema
		{
			name: "vSwitch base document",
			doc:  vswitchDoc,
		},
		{
			name: "vSwitch typo cluster for clusters",
			doc:  vswitchDoc,
			edit: both(set(map[string]any{}, "cluster"), del("clusters")),
			want: []string{
				unknown("", "cluster"),
				missing("", "clusters"),
			},
		},
		{
			name: "vSwitch invalid cluster key",
			doc:  vswitchDoc,
			edit: set(map[string]any{"bad_name": map[string]any{"addresses": []any{}}}, "clusters"),
			want: []string{badKey("bad_name", "clusters")},
		},
		{
			name: "vSwitch vlan at minimum",
			doc:  vswitchDoc,
			edit: set(4000, "vlan"),
		},
		{
			name: "vSwitch vlan below minimum",
			doc:  vswitchDoc,
			edit: set(3999, "vlan"),
			want: []string{atLeast("/vlan", 3999, 4000)},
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
			name: "vSwitch address missing prefix",
			doc:  vswitchDoc,
			edit: set(vswitchAddress(map[string]any{"ip": "192.0.2.3"}), "clusters"),
			want: []string{missing("/clusters/ci/addresses/0", "prefix")},
		},
		{
			name: "vSwitch address IPv6 ip",
			doc:  vswitchDoc,
			edit: set(vswitchAddress(map[string]any{"ip": "2001:db8::2", "prefix": 24}), "clusters"),
			want: []string{fault("/clusters/ci/addresses/0/ip", "must be an IPv4 address, for example ip: 192.0.2.2")},
		},
		{
			name: "vSwitch address prefix at minimum",
			doc:  vswitchDoc,
			edit: set(vswitchAddress(map[string]any{"ip": "192.0.2.3", "prefix": 0}), "clusters"),
		},
		{
			name: "vSwitch address prefix below minimum",
			doc:  vswitchDoc,
			edit: set(vswitchAddress(map[string]any{"ip": "192.0.2.3", "prefix": -1}), "clusters"),
			want: []string{atLeast("/clusters/ci/addresses/0/prefix", -1, 0)},
		},
		{
			name: "vSwitch address prefix at maximum",
			doc:  vswitchDoc,
			edit: set(vswitchAddress(map[string]any{"ip": "192.0.2.3", "prefix": 32}), "clusters"),
		},
		{
			name: "vSwitch address prefix above maximum",
			doc:  vswitchDoc,
			edit: set(vswitchAddress(map[string]any{"ip": "192.0.2.3", "prefix": 33}), "clusters"),
			want: []string{atMost("/clusters/ci/addresses/0/prefix", 33, 32)},
		},

		// Project schema: dns
		{
			name: "project base document",
			doc:  projectDoc,
		},
		{
			name: "project with default dns",
			doc:  projectDoc,
			edit: set(map[string]any{
				"host":    map[string]any{"primary": "9.9.9.9", "secondary": "149.112.112.112"},
				"cluster": map[string]any{"primary": "9.9.9.9", "secondary": "149.112.112.112"},
			}, "dns", "default"),
		},
		{
			name: "project removed dns.acme_email key",
			doc:  projectDoc,
			edit: set("admin@example.com", "dns", "acme_email"),
			want: []string{unknown("/dns", "acme_email")},
		},
		{
			name: "project removed dns.acme_email empty",
			doc:  projectDoc,
			edit: set("", "dns", "acme_email"),
			want: []string{unknown("/dns", "acme_email")},
		},
		{
			name: "project removed dns.acme_email null",
			doc:  projectDoc,
			edit: set(nil, "dns", "acme_email"),
			want: []string{unknown("/dns", "acme_email")},
		},
		{
			name: "project dns.default.host missing secondary",
			doc:  projectDoc,
			edit: set(map[string]any{"primary": "9.9.9.9"}, "dns", "default", "host"),
			want: []string{missing("/dns/default/host", "secondary")},
		},
		{
			name: "project dns.default.cluster bad primary ip",
			doc:  projectDoc,
			edit: set(map[string]any{"primary": "9.9.9", "secondary": "149.112.112.112"}, "dns", "default", "cluster"),
			want: []string{
				invalidFormat("/dns/default/cluster/primary", "ipv4"),
				invalidFormat("/dns/default/cluster/primary", "ipv6"),
			},
		},

		// Project schema: state
		{
			name: "project state.default.s3 valid",
			doc:  projectDoc,
			edit: set(map[string]any{"default": map[string]any{"s3": s3Backend}}, "state"),
		},
		{
			name: "project state.default.s3 missing endpoint",
			doc:  projectDoc,
			edit: set(map[string]any{"default": map[string]any{"s3": map[string]any{"bucket": "example-state", "region": "region-1"}}}, "state"),
			want: []string{missing("/state/default/s3", "endpoint")},
		},
		{
			name: "project flat state block",
			doc:  projectDoc,
			edit: set(s3Backend, "state"),
			want: []string{
				unknown("/state", "bucket"),
				unknown("/state", "endpoint"),
				unknown("/state", "region"),
			},
		},
		{
			name: "project state.default two backends",
			doc:  projectDoc,
			edit: set(map[string]any{"default": map[string]any{"s3": s3Backend, "pg": map[string]any{}}}, "state"),
			want: []string{
				unknown("/state/default", "pg"),
				failed("/state/default", "maxProperties"),
			},
		},

		// Project schema: trust.roots ($defs/rootFiles)
		{
			name: "project trust.roots valid",
			doc:  projectDoc,
			edit: set([]string{"trust/company-root.pem", "trust/second.pem"}, "trust", "roots"),
		},
		{
			name: "project trust unknown field root",
			doc:  projectDoc,
			edit: set(map[string]any{"roots": []string{"trust/a.pem"}, "root": []string{"trust/a.pem"}}, "trust"),
			want: []string{unknown("/trust", "root")},
		},
		{
			name: "project trust missing roots",
			doc:  projectDoc,
			edit: set(map[string]any{}, "trust"),
			want: []string{missing("/trust", "roots")},
		},
		{
			name: "project trust.roots not an array",
			doc:  projectDoc,
			edit: set("trust/a.pem", "trust", "roots"),
			want: []string{expected("/trust/roots", "array")},
		},
		{
			name: "project trust.roots empty",
			doc:  projectDoc,
			edit: set([]any{}, "trust", "roots"),
			want: []string{failed("/trust/roots", "minItems")},
		},
		{
			name: "project trust.roots empty string item",
			doc:  projectDoc,
			edit: set([]string{""}, "trust", "roots"),
			want: []string{failed("/trust/roots/0", "pattern")},
		},
		{
			name: "project trust.roots absolute path",
			doc:  projectDoc,
			edit: set([]string{"/etc/pki/company-root.pem"}, "trust", "roots"),
			want: []string{notAllowed("/trust/roots/0")},
		},
		{
			name: "project trust.roots parent traversal",
			doc:  projectDoc,
			edit: set([]string{"trust/../../company-root.pem"}, "trust", "roots"),
			want: []string{notAllowed("/trust/roots/0")},
		},
		{
			name: "project trust.roots duplicate",
			doc:  projectDoc,
			edit: set([]string{"trust/a.pem", "trust/a.pem"}, "trust", "roots"),
			want: []string{failed("/trust/roots", "uniqueItems")},
		},

		// Project schema: certificates.issuers
		{
			name: "project certificates.issuers valid",
			doc:  projectDoc,
			edit: set(map[string]any{
				"issuers": map[string]any{
					"letsencrypt-dns01": map[string]any{"acme": map[string]any{"server": "https://acme-v02.api.letsencrypt.org/directory", "email": "admin@example.com", "challenge": "dns01"}},
					"company-ca":        map[string]any{"acme": map[string]any{"server": "https://acme.corp.internal:8443/acme/acme/directory", "challenge": "dns01"}},
				},
			}, "certificates"),
		},
		{
			name: "project certificates.issuers acme.ca_roots valid",
			doc:  projectDoc,
			edit: set(map[string]any{
				"issuers": map[string]any{
					"company-ca": map[string]any{"acme": map[string]any{
						"server":    "https://acme.corp.internal:8443/acme/acme/directory",
						"challenge": "dns01",
						"ca_roots":  []string{"trust/company-root.pem", "trust/second.pem"},
					}},
				},
			}, "certificates"),
		},
		{
			name: "project certificates missing issuers",
			doc:  projectDoc,
			edit: set(map[string]any{}, "certificates"),
			want: []string{missing("/certificates", "issuers")},
		},
		{
			name: "project certificates.issuers empty",
			doc:  projectDoc,
			edit: set(map[string]any{"issuers": map[string]any{}}, "certificates"),
			want: []string{failed("/certificates/issuers", "minProperties")},
		},
		{
			name: "project certificates.issuers invalid name",
			doc:  projectDoc,
			edit: set(map[string]any{"issuers": map[string]any{"Bad": map[string]any{"acme": map[string]any{"server": "https://acme.example.com/dir", "challenge": "dns01"}}}}, "certificates"),
			want: []string{unknown("/certificates/issuers", "Bad")},
		},
		{
			name: "project certificates.issuers reserved selfsigned",
			doc:  projectDoc,
			edit: set(map[string]any{"issuers": map[string]any{"selfsigned": map[string]any{"acme": map[string]any{"server": "https://acme.example.com/dir", "challenge": "dns01"}}}}, "certificates"),
			want: []string{notAllowed("/certificates/issuers/selfsigned")},
		},
		{
			name: "project certificates.issuers empty body",
			doc:  projectDoc,
			edit: set(map[string]any{"issuers": map[string]any{"a": map[string]any{}}}, "certificates"),
			want: []string{failed("/certificates/issuers/a", "minProperties")},
		},
		{
			name: "project certificates.issuers two mechanisms",
			doc:  projectDoc,
			edit: set(map[string]any{"issuers": map[string]any{"a": map[string]any{
				"acme":  map[string]any{"server": "https://acme.example.com/dir", "challenge": "dns01"},
				"other": map[string]any{},
			}}}, "certificates"),
			want: []string{
				unknown("/certificates/issuers/a", "other"),
				failed("/certificates/issuers/a", "maxProperties"),
			},
		},
		{
			name: "project acme.server http scheme",
			doc:  projectDoc,
			edit: set(acmeIssuer("http://acme.example.com/dir", "", "dns01"), "certificates"),
			want: []string{failed(acmeAt+"/server", "pattern")},
		},
		{
			name: "project acme.server userinfo",
			doc:  projectDoc,
			edit: set(acmeIssuer("https://u:p@acme.example.com/dir", "", "dns01"), "certificates"),
			want: []string{failed(acmeAt+"/server", "pattern")},
		},
		{
			name: "project acme.server query string",
			doc:  projectDoc,
			edit: set(acmeIssuer("https://acme.example.com/dir?a=1", "", "dns01"), "certificates"),
			want: []string{failed(acmeAt+"/server", "pattern")},
		},
		{
			name: "project acme.server fragment",
			doc:  projectDoc,
			edit: set(acmeIssuer("https://acme.example.com/dir#x", "", "dns01"), "certificates"),
			want: []string{failed(acmeAt+"/server", "pattern")},
		},
		{
			name: "project acme.server whitespace",
			doc:  projectDoc,
			edit: set(acmeIssuer("https://acme.example.com/a b", "", "dns01"), "certificates"),
			want: []string{failed(acmeAt+"/server", "pattern")},
		},
		{
			name: "project acme.server double quote",
			doc:  projectDoc,
			edit: set(acmeIssuer(`https://acme.example.com/"dir`, "", "dns01"), "certificates"),
			want: []string{failed(acmeAt+"/server", "pattern")},
		},
		{
			name: "project acme.server dollar sign",
			doc:  projectDoc,
			edit: set(acmeIssuer("https://acme.example.com/${X}", "", "dns01"), "certificates"),
			want: []string{failed(acmeAt+"/server", "pattern")},
		},
		{
			name: "project acme.email invalid",
			doc:  projectDoc,
			edit: set(acmeIssuer("https://acme.example.com/dir", "nope", "dns01"), "certificates"),
			want: []string{failed(acmeAt+"/email", "pattern")},
		},
		{
			name: "project acme.email double quote",
			doc:  projectDoc,
			edit: set(acmeIssuer("https://acme.example.com/dir", `a"b@example.com`, "dns01"), "certificates"),
			want: []string{failed(acmeAt+"/email", "pattern")},
		},
		{
			name: "project acme.email whitespace",
			doc:  projectDoc,
			edit: set(acmeIssuer("https://acme.example.com/dir", "a b@example.com", "dns01"), "certificates"),
			want: []string{failed(acmeAt+"/email", "pattern")},
		},
		{
			name: "project acme.email dollar sign",
			doc:  projectDoc,
			edit: set(acmeIssuer("https://acme.example.com/dir", "${E}@example.com", "dns01"), "certificates"),
			want: []string{failed(acmeAt+"/email", "pattern")},
		},
		{
			name: "project acme.challenge not dns01",
			doc:  projectDoc,
			edit: set(acmeIssuer("https://acme.example.com/dir", "", "http01"), "certificates"),
			want: []string{failed(acmeAt+"/challenge", "const")},
		},
		{
			name: "project acme.ca_roots uses rootFiles",
			doc:  projectDoc,
			edit: set(map[string]any{"issuers": map[string]any{"a": map[string]any{"acme": map[string]any{
				"server":    "https://acme.example.com/dir",
				"challenge": "dns01",
				"ca_roots":  []any{},
			}}}}, "certificates"),
			want: []string{failed(acmeAt+"/ca_roots", "minItems")},
		},
		{
			name: "project acme.ca_roots absolute path",
			doc:  projectDoc,
			edit: set(map[string]any{"issuers": map[string]any{"a": map[string]any{"acme": map[string]any{
				"server":    "https://acme.example.com/dir",
				"challenge": "dns01",
				"ca_roots":  []string{"/etc/pki/root.pem"},
			}}}}, "certificates"),
			want: []string{notAllowed(acmeAt + "/ca_roots/0")},
		},
		{
			name: "project acme.ca_roots duplicate",
			doc:  projectDoc,
			edit: set(map[string]any{"issuers": map[string]any{"a": map[string]any{"acme": map[string]any{
				"server":    "https://acme.example.com/dir",
				"challenge": "dns01",
				"ca_roots":  []string{"trust/root.pem", "trust/root.pem"},
			}}}}, "certificates"),
			want: []string{failed(acmeAt+"/ca_roots", "uniqueItems")},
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
