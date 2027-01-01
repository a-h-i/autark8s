// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"cmp"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

const (
	inventoryHostSettings    = "region: west\nreserve_mib: 1024\ncpus: {exclusive: [], shared: [0]}\n"
	inventoryHostA           = inventoryHostSettings + "libvirt_uri: qemu+ssh://root@a/system\nname: a\naddress: 192.0.2.1\nhardware: {memory_mib: 8192}\n"
	inventoryHostAB          = inventoryHostSettings + "libvirt_uri: qemu+ssh://root@ab/system\nname: ab\naddress: 192.0.2.2\nhardware: {memory_mib: 8192}\n"
	inventoryUplinkAB        = inventoryHostSettings + "libvirt_uri: qemu+ssh://root@ab/system\nname: ab\naddress: 192.0.2.2\nhardware: {memory_mib: 8192, uplink: {mac: '02:00:00:00:00:02'}}\n"
	inventoryClusterSettings = "requirements: {data: internal}\ntalos_version: v1.10.0\nkubernetes_version: v1.33.0\nextensions: []\n"
	inventoryNode            = "vcpu: 1, cpu_pool: shared, cpu_shares: 1024, memory_mib: 2048, storage_pool: images, system_disk_gib: 20"
	inventoryBlue            = inventoryClusterSettings + "name: blue\nid: 3\napi_hostname: api.blue.example.org\nhosts: [ab]\n" +
		"node_pools:\n  cp:\n    role: controlplane\n    nodes:\n      primary: {" + inventoryNode + ", host: ab, ip_last_octet: 10}\n"
)

type inventoryFixture struct{ root, record, temp, bin string }

func newInventoryFixture(t *testing.T) inventoryFixture {
	t.Helper()
	f := inventoryFixture{t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", f.bin)
	t.Setenv("TMPDIR", f.temp)
	t.Setenv("RECORD", f.record)
	t.Setenv("PROJECT", f.root)
	for _, key := range []string{"INVENTORY_EXIT", "ANSIBLE_INVENTORY", "ANSIBLE_INVENTORY_ENABLED", "ANSIBLE_INVENTORY_ANY_UNPARSED_IS_FAILED", "ANSIBLE_VARS_ENABLED"} {
		t.Setenv(key, "")
	}
	t.Setenv("ANSIBLE_REMOTE_USER", "operator")
	t.Setenv("ANSIBLE_CONFIG", filepath.Join(f.root, "custom.cfg"))
	t.Setenv("ANSIBLE_COLLECTIONS_PATH", filepath.Join(f.root, "collections"))
	writeFile(t, filepath.Join(f.root, "autark8s.yaml"), "{}\n")
	writeFile(t, filepath.Join(f.root, "topology/hosts/a.yaml"), inventoryHostA)
	writeFile(t, filepath.Join(f.root, "topology/hosts/ab.yaml"), inventoryHostAB)
	for tool, script := range map[string]string{
		"sops": `#!/bin/sh
: > "$RECORD/sops-called"
exit 1
`,
		"ansible-playbook": `#!/bin/sh
set -eu
echo "$*" >> "$RECORD/runs"
printf '%s\n' "$ANSIBLE_INVENTORY" "$ANSIBLE_INVENTORY_ENABLED" "$ANSIBLE_REMOTE_USER" "$ANSIBLE_CONFIG" "$ANSIBLE_COLLECTIONS_PATH" "$ANSIBLE_VARS_ENABLED" "$ANSIBLE_INVENTORY_ANY_UNPARSED_IS_FAILED" > "$RECORD/env"
if [ "$ANSIBLE_INVENTORY" != "$PROJECT/custom" ]; then
	cd "$ANSIBLE_INVENTORY"
	[ ! -L hosts.yaml ] && [ -f hosts.yaml ] || exit 31
	[ "$( /usr/bin/stat -c %a . 2>/dev/null || /usr/bin/stat -f %Lp . )" = 700 ] || exit 32
	for dir in group_vars host_vars; do
		if [ -d "$PROJECT/ansible/inventory/$dir" ]; then
			[ -L "$dir" ] && [ "$dir" -ef "$PROJECT/ansible/inventory/$dir" ] || exit 33
		elif [ -e "$dir" ] || [ -L "$dir" ]; then
			exit 34
		fi
	done
	/bin/cat hosts.yaml > "$RECORD/observed"
fi
exit "${INVENTORY_EXIT:-0}"
`} {
		path := filepath.Join(f.bin, tool)
		tooltest.WriteProgram(t, path, script)
	}
	t.Cleanup(func() {
		entries, err := os.ReadDir(f.temp)
		if err != nil || len(entries) != 0 {
			t.Errorf("temporary inventory cleanup: %v %v", entries, err)
		}
		if _, err := os.Stat(filepath.Join(f.record, "sops-called")); !os.IsNotExist(err) {
			t.Error("unexpected SOPS invocation")
		}
		if env := playbookRuns(t, filepath.Join(f.record, "env")); len(env) > 0 && env[0] != filepath.Join(f.root, "custom") {
			if _, err := os.Lstat(env[0]); !os.IsNotExist(err) {
				t.Error("inventory still exists")
			}
		}
	})
	return f
}

func (f inventoryFixture) run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	return runIn(t, noTerminal(), append([]string{"--project", f.root, "host"}, args...)...)
}

func (f inventoryFixture) check(t *testing.T, run, plugins string) {
	t.Helper()
	if got := playbookRuns(t, filepath.Join(f.record, "runs")); !slices.Equal(got, []string{run}) {
		t.Errorf("playbook runs %q", got)
	}
	env := playbookRuns(t, filepath.Join(f.record, "env"))
	if len(env) != 7 || !slices.Equal(env[1:], []string{plugins, "operator", filepath.Join(f.root, "custom.cfg"), filepath.Join(f.root, "collections"), "host_group_vars,community.sops.sops", "True"}) {
		t.Fatalf("unexpected Ansible settings %q", env)
	}
	if custom := os.Getenv("ANSIBLE_INVENTORY"); custom != "" && env[0] != custom {
		t.Error("custom inventory lost")
	}
	if strings.HasPrefix(env[0], f.root+"/") && env[0] != filepath.Join(f.root, "custom") {
		t.Error("inventory generated in project")
	}
}

func TestInventoryAcceptanceCustom(t *testing.T) {
	for _, plugins := range []string{"", "ini"} {
		t.Run("plugins="+plugins, func(t *testing.T) {
			f := newInventoryFixture(t)
			custom := filepath.Join(f.root, "custom")
			writeFile(t, custom, "[hosts]\na\n")
			t.Setenv("ANSIBLE_INVENTORY", custom)
			t.Setenv("ANSIBLE_INVENTORY_ENABLED", plugins)
			writeFile(t, filepath.Join(f.root, "autark8s.yaml"), "trust: {roots: [missing.pem]}\n")
			if _, err := f.run(t, "update", "a", "--apply", "--", "--diff"); err != nil {
				t.Fatal(err)
			}
			f.check(t, "autark8s.host.update --limit a --diff", cmp.Or(plugins, "script"))
			if raw, err := os.ReadFile(custom); err != nil || string(raw) != "[hosts]\na\n" {
				t.Error("custom source changed")
			}
		})
	}
}

func TestInventoryAcceptanceGenerated(t *testing.T) {
	for i, plugins := range []string{"", "script,yaml", "ansible.builtin.yaml", "ansible.legacy.yaml", "yaml"} {
		t.Run("plugins="+plugins, func(t *testing.T) {
			f := newInventoryFixture(t)
			t.Setenv("ANSIBLE_INVENTORY_ENABLED", plugins)
			for bit, dir := range []string{"group_vars/hosts", "host_vars/a"} {
				if i&(1<<bit) != 0 {
					path := filepath.Join(f.root, "ansible/inventory", dir+".sops.yaml")
					writeFile(t, path, "marker: ENC[fixture]\n")
					t.Cleanup(func() {
						if raw, err := os.ReadFile(path); err != nil || string(raw) != "marker: ENC[fixture]\n" {
							t.Error("project vars changed")
						}
					})
				}
			}
			if _, err := f.run(t, "configure", "ab", "--", "-e", "x=1"); err != nil {
				t.Fatal(err)
			}
			f.check(t, "autark8s.host.host --limit ab --check -e x=1", cmp.Or(plugins, "yaml"))
			f.compare(t, "hosts:\n"+
				"  a: {ansible_host: 192.0.2.1, provider_id: null, storage: {}, hardware_drives: [], uplink_mac: null, resolvers_servers: [9.9.9.9, 149.112.112.112], alloy_ingest_url: '', clusters: []}\n"+
				"  ab: {ansible_host: 192.0.2.2, provider_id: null, storage: {}, hardware_drives: [], uplink_mac: null, resolvers_servers: [9.9.9.9, 149.112.112.112], alloy_ingest_url: '', clusters: []}\n"+
				"vars: {admin_ssh_keys: [], trust_roots_pem: \"\"}\n")
		})
	}
}

func (f inventoryFixture) compare(t *testing.T, want string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(f.record, "observed"))
	if err != nil {
		t.Fatal(err)
	}
	var got, expected map[string]any
	if yaml.Unmarshal(raw, &got) != nil || yaml.Unmarshal([]byte(want), &expected) != nil {
		t.Fatal("invalid inventory YAML")
	}
	group := got["hosts"]
	if all, ok := got["all"].(map[string]any); ok {
		children, _ := all["children"].(map[string]any)
		group = children["hosts"]
	}
	if !reflect.DeepEqual(group, expected) {
		t.Error("hosts group differs from legacy fixture in variables, types or membership")
	}
}

func TestInventoryAcceptanceLegacy(t *testing.T) {
	f := newInventoryFixture(t)
	writeFile(t, filepath.Join(f.root, "autark8s.yaml"), "dns:\n"+
		"  default: {host: {primary: 8.8.8.8, secondary: 8.8.4.4}}\n"+
		"  infra: {zone: example.org}\n"+
		"trust: {roots: [two.pem, one.pem]}\n")
	writeFile(t, filepath.Join(f.root, "two.pem"), "comment\r\n-----BEGIN CERTIFICATE-----\r\n BBBB\r\n-----END CERTIFICATE-----\r\n")
	writeFile(t, filepath.Join(f.root, "one.pem"), "-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n")
	writeFile(t, filepath.Join(f.root, "topology/hosts/a.yaml"), inventoryHostSettings+`libvirt_uri: qemu+ssh://root@a/system
name: a
address: 192.0.2.1
hardware: {memory_mib: 8192, uplink: {mac: "02:00:00:00:00:01"}}
storage: {system: {on: disk1, boot_gib: 1, root_gib: 20, encrypted: false, fs: ext4}, volume_groups: {vms: {on: "001", size_gib: 10, encrypted: true}}}
provider_id: 123
dns: {primary: 1.1.1.1, secondary: "2606:4700:4700::1111"}
`)
	writeFile(t, filepath.Join(f.root, "topology/hosts/ab.yaml"), inventoryUplinkAB)
	writeFile(t, filepath.Join(f.root, "topology/clusters/c1.yaml"), inventoryClusterSettings+"name: c1\n"+
		"id: 1\n"+
		"api_hostname: api.example.org\n"+
		"hosts: [ab, a]\n"+
		"node_pools:\n"+
		"  cp:\n"+
		"    role: controlplane\n"+
		"    nodes:\n"+
		"      n2: {"+inventoryNode+", host: ab, ip_last_octet: 11}\n"+
		"      n1: {"+inventoryNode+", host: a, ip_last_octet: 10}\n")
	writeFile(t, filepath.Join(f.root, "topology/vswitches/sw.yaml"), "name: sw\nvlan: 4000\nclusters: {c1: {addresses: []}}\n")
	writeFile(t, filepath.Join(f.root, "topology/clusters/c2.yaml"), inventoryClusterSettings+"name: c2\n"+
		"id: 2\n"+
		"api_hostname: local.example.org\n"+
		"hosts: [ab]\n"+
		"node_pools:\n"+
		"  cp:\n"+
		"    role: controlplane\n"+
		"    nodes:\n"+
		"      n4: {"+inventoryNode+", host: ab, ip_last_octet: 12}\n"+
		"      n3: {"+inventoryNode+", host: ab, ip_last_octet: 10}\n")
	if _, err := f.run(t, "configure", "a", "ab"); err != nil {
		t.Fatal(err)
	}
	f.check(t, "autark8s.host.host --limit a,ab --check", "yaml")
	f.compare(t, "vars:\n"+
		"  admin_ssh_keys: []\n"+
		"  trust_roots_pem: |\n"+
		"    -----BEGIN CERTIFICATE-----\n"+
		"    BBBB\n"+
		"    -----END CERTIFICATE-----\n"+
		"    -----BEGIN CERTIFICATE-----\n"+
		"    AAAA\n"+
		"    -----END CERTIFICATE-----\n"+
		"hosts:\n"+
		"  a:\n"+
		"    ansible_host: 192.0.2.1\n"+
		"    provider_id: 123\n"+
		"    storage: {system: {on: disk1, boot_gib: 1, root_gib: 20, encrypted: false, fs: ext4}, volume_groups: {vms: {on: \"001\", size_gib: 10, encrypted: true}}}\n"+
		"    hardware_drives: []\n"+
		"    uplink_mac: \"02:00:00:00:00:01\"\n"+
		"    resolvers_servers: [1.1.1.1, \"2606:4700:4700::1111\"]\n"+
		"    alloy_ingest_url: ''\n"+
		"    clusters:\n"+
		"      - {name: c1, bridge: br-vlan4000, vlan: 4000, mtu: 1400, api_hostname: api.example.org, controlplanes: [{name: n1, out_ip: 10.33.1.10}], api_peers: [{name: ab, address: 192.0.2.2}]}\n"+
		"  ab:\n"+
		"    ansible_host: 192.0.2.2\n"+
		"    provider_id: null\n"+
		"    storage: {}\n"+
		"    hardware_drives: []\n"+
		"    uplink_mac: \"02:00:00:00:00:02\"\n"+
		"    resolvers_servers: [8.8.8.8, 8.8.4.4]\n"+
		"    alloy_ingest_url: ''\n"+
		"    clusters:\n"+
		"      - {name: c1, bridge: br-vlan4000, vlan: 4000, mtu: 1400, api_hostname: api.example.org, controlplanes: [{name: n2, out_ip: 10.33.1.11}], api_peers: [{name: a, address: 192.0.2.1}]}\n"+
		"      - {name: c2, bridge: br-local-2, vlan: null, mtu: 1400, api_hostname: local.example.org, controlplanes: [{name: n3, out_ip: 10.33.2.10}, {name: n4, out_ip: 10.33.2.12}], api_peers: []}\n")
}

func TestInventoryAcceptanceRefusals(t *testing.T) {
	for _, c := range []struct{ name, path, body, reason string }{
		{"unknown custom host", "", "", "topology/hosts/unknown.yaml"},
		{"script only", "", "", "yaml"},
		{"bad host", "topology/hosts/ab.yaml", "name: [\n", "ab.yaml"},
		{"partial DNS", "topology/hosts/ab.yaml", inventoryHostAB + "dns: {primary: 1.1.1.1}\n", "ab.yaml"},
		{"missing root", "autark8s.yaml", "trust: {roots: [missing.pem]}\n", "missing.pem"},
		{"escaping root", "autark8s.yaml", "trust: {roots: [../outside.pem]}\n", "leaves the project"},
		{"missing MAC", "topology/clusters/blue.yaml", inventoryBlue, "hardware.uplink.mac"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newInventoryFixture(t)
			host := "a"
			switch c.name {
			case "unknown custom host":
				host = "unknown"
				t.Setenv("ANSIBLE_INVENTORY", filepath.Join(f.root, "custom"))
			case "script only":
				t.Setenv("ANSIBLE_INVENTORY_ENABLED", "script")
			default:
				writeFile(t, filepath.Join(f.root, c.path), c.body)
			}
			out, err := f.run(t, "configure", host)
			if err == nil || !strings.Contains(strings.ToLower(out+err.Error()), c.reason) {
				t.Errorf("want %q, got %v", c.reason, err)
			}
			if got := playbookRuns(t, filepath.Join(f.record, "runs")); len(got) != 0 {
				t.Error("launched playbook")
			}
		})
	}
}

func TestInventoryAcceptancePlaybookFailure(t *testing.T) {
	f := newInventoryFixture(t)
	t.Setenv("INVENTORY_EXIT", "17")
	if _, err := f.run(t, "update", "a"); err == nil {
		t.Fatal("failed preview succeeded")
	}
	f.check(t, "autark8s.host.update --limit a --check", "yaml")
	if _, err := os.Stat(filepath.Join(f.record, "observed")); err != nil {
		t.Fatal("playbook did not receive static inventory")
	}
}

func TestInventoryAcceptanceLaunchFailure(t *testing.T) {
	f := newInventoryFixture(t)
	if err := os.Remove(filepath.Join(f.bin, "ansible-playbook")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.run(t, "configure", "a"); err == nil || !strings.Contains(err.Error(), "ansible-playbook") {
		t.Errorf("expected launch error, got %v", err)
	}
}

func TestInventoryAcceptanceSetupFailure(t *testing.T) {
	f := newInventoryFixture(t)
	blocked := filepath.Join(f.root, "not-a-directory")
	writeFile(t, blocked, "")
	t.Setenv("TMPDIR", blocked)
	out, err := f.run(t, "configure", "a")
	if err == nil || !strings.Contains(out+err.Error(), blocked) {
		t.Errorf("want temporary directory error, got %v", err)
	}
	if got := playbookRuns(t, filepath.Join(f.record, "runs")); len(got) != 0 {
		t.Error("launched playbook")
	}
}

func TestInventoryAcceptanceWholeTopology(t *testing.T) {
	const cluster = inventoryBlue
	const spare = inventoryHostSettings + "libvirt_uri: qemu+ssh://root@spare/system\nname: spare\naddress: 192.0.2.3\nhardware: {memory_mib: 8192, uplink: {mac: '02:00:00:00:00:03'}}\n"
	const sw = "name: sw\nvlan: 4000\nclusters: {blue: {addresses: []}}\n"
	for _, c := range []struct {
		name, path, body string
		diagnostics      []string
	}{
		{"malformed IPv4", "hosts/spare.yaml", strings.Replace(spare, "192.0.2.3", "192.0.2.999", 1), []string{"spare.yaml", "address", "ipv4|format|invalid"}},
		{"quoted bracket range", "hosts/spare.yaml", strings.Replace(spare, "192.0.2.3", `"192.0.2.[1:9]"`, 1), []string{"spare.yaml", "address", "ipv4|format|invalid"}},
		{"invalid memory reservation", "hosts/spare.yaml", strings.Replace(spare, "reserve_mib: 1024", "reserve_mib: -1", 1), []string{"spare.yaml", "reserve_mib"}},
		{"invalid Talos version", "clusters/blue.yaml", strings.Replace(cluster, "v1.10.0", "invalid-fixture-value", 1), []string{"blue.yaml", "talos_version"}},
		{"invalid subnet", "vswitches/sw.yaml", sw + "subnets: [{ip: 192.0.2.0, mask: 24}]\n", []string{"sw.yaml", "subnets", "gateway"}},
		{"cluster name mismatch", "clusters/blue.yaml", strings.Replace(cluster, "name: blue", "name: other", 1), []string{"blue.yaml", "other"}},
		{"switch name mismatch", "vswitches/sw.yaml", strings.Replace(sw, "name: sw", "name: other", 1), []string{"sw.yaml", "other"}},
		{"missing host file", "clusters/blue.yaml", strings.Replace(cluster, "[ab]", "[ab, absent]", 1), []string{"blue", "absent", `missing|no such|not found|does not exist|unknown|no (matching )?(host )?file|cannot find`}},
		{"nonmember node host", "clusters/blue.yaml", strings.Replace(cluster, "host: ab", "host: spare", 1), []string{"blue", "primary", "spare", `not (in|listed|a member|part|among|one of)|outside|must (be|belong)|does not (include|list|belong)`}},
		{"missing cluster ID", "clusters/blue.yaml", strings.Replace(cluster, "id: 3\n", "", 1), []string{"blue", `\bid\b`, `missing|required|must|no id|has no cluster id|needs|not set|absent`}},
		{"missing control plane octet", "clusters/blue.yaml", strings.Replace(cluster, ", ip_last_octet: 10", "", 1), []string{"primary", "ip_last_octet", `missing|required|must|no ip_last_octet|needs|not set|absent`}},
		{"host name mismatch", "hosts/spare.yaml", strings.Replace(spare, "name: spare", "name: other", 1), []string{`spare\.yaml`, "other", `match|differ|expected|must|filename|file name|but the file is|instead|should`}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newInventoryFixture(t)
			writeFile(t, filepath.Join(f.root, "topology/hosts/ab.yaml"), inventoryUplinkAB)
			writeFile(t, filepath.Join(f.root, "topology/hosts/spare.yaml"), spare)
			writeFile(t, filepath.Join(f.root, "topology/clusters/blue.yaml"), cluster)
			writeFile(t, filepath.Join(f.root, "topology/vswitches/sw.yaml"), sw)
			writeFile(t, filepath.Join(f.root, "topology", c.path), c.body+"# private-fixture-comment\n")
			refuse := func(t *testing.T, target string, patterns ...string) {
				t.Helper()
				out, err := f.run(t, "configure", target)
				if got := playbookRuns(t, filepath.Join(f.record, "runs")); len(got) != 0 {
					t.Error("launched playbook")
				}
				if err == nil {
					t.Fatal("expected inventory refusal")
				}
				diagnostic := strings.ToLower(out + err.Error())
				if strings.Contains(diagnostic, "private-fixture-comment") || strings.Contains(diagnostic, "invalid-fixture-value") {
					t.Fatal("diagnostic exposed input")
				}
				for _, pattern := range patterns {
					if !regexp.MustCompile(pattern).MatchString(diagnostic) {
						t.Errorf("missing diagnostic for %q", pattern)
					}
				}
			}
			t.Run("generated", func(t *testing.T) { refuse(t, "a", c.diagnostics...) })
			custom := filepath.Join(f.root, "custom")
			writeFile(t, custom, "[hosts]\na\nremoteonly\n")
			t.Setenv("ANSIBLE_INVENTORY", custom)
			t.Setenv("ANSIBLE_INVENTORY_ENABLED", "ini")
			t.Run("selection", func(t *testing.T) { refuse(t, "remoteonly", `topology/hosts/remoteonly\.yaml`) })
			t.Run("bypass", func(t *testing.T) {
				if _, err := f.run(t, "configure", "a"); err != nil {
					t.Fatal(err)
				}
				f.check(t, "autark8s.host.host --limit a --check", "ini")
			})
		})
	}
}

func TestInventoryAcceptanceBeforeRotation(t *testing.T) {
	f := newInventoryFixture(t)
	writeFile(t, filepath.Join(f.root, "topology/hosts/ab.yaml"), strings.Replace(inventoryHostAB, "reserve_mib: 1024", "reserve_mib: -1", 1))
	path := filepath.Join(f.root, "ansible/inventory/host_vars/a.sops.yaml")
	writeFile(t, path, "luks_passphrase: ENC[fixture]\n")
	out, err := f.run(t, "install", "a", "--apply")
	if err == nil || !strings.Contains(out+err.Error(), "ab.yaml") || !strings.Contains(out+err.Error(), "reserve_mib") {
		t.Error("expected invalid reserve_mib on ab before rotation")
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != "luks_passphrase: ENC[fixture]\n" {
		t.Error("existing encrypted vars changed")
	}
	if got := playbookRuns(t, filepath.Join(f.record, "runs")); len(got) != 0 {
		t.Error("launched playbook")
	}
}

func TestInventoryAcceptanceSchemaCheck(t *testing.T) {
	for _, c := range []struct {
		name, path, body string
		messages         []string
	}{
		{"valid", "", "", nil},
		{"project only", "autark8s.yaml", "unexpected_project_key: false\n", []string{"additional properties 'unexpected_project_key' not allowed"}},
		{"address format", "topology/hosts/a.yaml", strings.Replace(inventoryHostA, "192.0.2.1", "192.0.2.999", 1), []string{"address", "ipv4"}},
		{"name", "topology/hosts/a.yaml", strings.Replace(inventoryHostA, "name: a", "name: other", 1), []string{"name is other, but the file is a.yaml"}},
		{"node", "topology/clusters/blue.yaml", strings.Replace(inventoryBlue, "cpu_pool: shared", "cpu_pool: invalid", 1), []string{"cpu_pool"}},
		{"vlan", "topology/vswitches/sw.yaml", "name: sw\nvlan: 4092\nclusters: {}\n", []string{"vlan"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := inventoryCheckFixture(t)
			writeFile(t, filepath.Join(f.root, "topology/hosts/ab.yaml"), inventoryUplinkAB)
			writeFile(t, filepath.Join(f.root, "topology/clusters/blue.yaml"), inventoryBlue)
			writeFile(t, filepath.Join(f.root, "topology/vswitches/sw.yaml"), "name: sw\nvlan: 4000\nclusters: {blue: {addresses: []}}\n")
			if c.path != "" {
				writeFile(t, filepath.Join(f.root, c.path), c.body)
			}
			out, err := run(t, "--project", f.root, "check", "--root", f.root, "--only", "topology-schema")
			if c.path == "" {
				if err != nil || out != "PASS topology-schema\n" {
					t.Errorf("valid topology: %v %s", err, out)
				}
				return
			}
			if err == nil || !strings.Contains(out, c.path) {
				t.Errorf("missing check refusal for %s: %v %s", c.path, err, out)
			}
			for _, message := range c.messages {
				if !strings.Contains(strings.ToLower(out), message) {
					t.Errorf("check missing %q", message)
				}
			}
			out, err = f.run(t, "configure", "ab")
			if err == nil || !strings.Contains(out+err.Error(), c.path) {
				t.Error("inventory missing matching input path")
				return
			}
			for _, message := range c.messages {
				if !strings.Contains(strings.ToLower(out+err.Error()), message) {
					t.Errorf("inventory missing %q", message)
				}
			}
			if len(playbookRuns(t, filepath.Join(f.record, "runs"))) != 0 {
				t.Error("launched playbook")
			}
		})
	}
}

func inventoryCheckFixture(t *testing.T) inventoryFixture {
	t.Helper()
	original := os.Getenv("PATH")
	f := newInventoryFixture(t)
	t.Setenv("PATH", original)
	for _, name := range []string{"bash", "git", "env", "dirname", "basename", "sort", "mktemp", "rm", "cat", "find", "sed", "awk", "cut", "tr", "grep", "head", "xargs", "realpath", "mkdir", "ln", "chmod", "cp", "date", "wc", "uname"} {
		path, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		if err := os.Symlink(path, filepath.Join(f.bin, name)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", f.bin)
	return f
}

func TestInventoryAcceptanceMixedChecks(t *testing.T) {
	f := inventoryCheckFixture(t)
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "topology/hosts/a.yaml"), inventoryHostA)
	folder := checkFolder(t, map[string]string{"zulu": "echo fault; return 1", "alpha": "return 0"})
	check := func(args ...string) (string, error) {
		return run(t, append([]string{"--project", f.root, "check", "--root", root, "--checks", folder}, args...)...)
	}
	out, err := check("--only", "zulu", "--only", "topology-schema", "--only", "alpha")
	if err == nil || err.Error() != "1 of 3 checks failed: zulu" || verdictsInOrder(out) != "FAIL zulu\nPASS alpha\nPASS topology-schema\nzulu:\n  fault\n" {
		t.Errorf("mixed failure %v %q", err, out)
	}
	writeFile(t, filepath.Join(root, "topology/hosts/a.yaml"), strings.Replace(inventoryHostA, "192.0.2.1", "not-an-ip", 1))
	out, err = check("--only", "topology-schema", "--only", "alpha", "--skip", "topology-schema")
	if err != nil || out != "PASS alpha\n" {
		t.Errorf("skip native %v %q", err, out)
	}
	out, err = check("--only", "zulu", "--only", "topology-schema", "--only", "alpha", "--skip", "zulu")
	if err == nil || err.Error() != "1 of 2 checks failed: topology-schema" || !strings.HasPrefix(verdictsInOrder(out), "FAIL topology-schema\nPASS alpha\ntopology-schema:\n") || !strings.Contains(out, "address") {
		t.Errorf("native failure %v %q", err, out)
	}
	collision := filepath.Join(folder, "topology-schema.sh")
	writeFile(t, collision, "check_topology_schema() { return 0; }\n")
	out, err = check("--only", "topology-schema")
	if err == nil || !strings.Contains(out+err.Error(), collision) || strings.Count(out+err.Error(), "topology-schema") < 2 {
		t.Errorf("missing duplicate check diagnostic %v %q", err, out)
	}
}

func TestInventoryAcceptanceCheckFiles(t *testing.T) {
	f := inventoryCheckFixture(t)
	git := func(args ...string) {
		t.Helper()
		command := exec.Command("git", append([]string{"-C", f.root}, args...)...)
		if err := command.Run(); err != nil {
			t.Fatal(err)
		}
	}
	for _, key := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE"} {
		if _, ok := os.LookupEnv(key); ok {
			t.Setenv(key, "")
			if err := os.Unsetenv(key); err != nil {
				t.Fatal(err)
			}
		}
	}
	git("init", "-q")
	git("add", "topology/hosts/a.yaml", "topology/hosts/ab.yaml")
	if err := os.Remove(filepath.Join(f.root, "topology/hosts/ab.yaml")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(f.root, ".gitignore"), "topology/hosts/ignored.yaml\n")
	writeFile(t, filepath.Join(f.root, "topology/hosts/ignored.yaml"), "invalid: [\n")
	check := func() (string, error) {
		return run(t, "--project", f.root, "check", "--root", f.root, "--only", "topology-schema")
	}
	if out, err := check(); err != nil || out != "PASS topology-schema\n" {
		t.Errorf("ignored or deleted inputs: %v %s", err, out)
	}
	for _, name := range []string{"a", "fresh"} {
		body := strings.Replace(inventoryHostA, "name: a", "name: "+name, 1)
		writeFile(t, filepath.Join(f.root, "topology/hosts", name+".yaml"), strings.Replace(body, "192.0.2.1", "not-an-ip", 1))
	}
	out, err := check()
	if err == nil || !strings.Contains(out, "topology/hosts/a.yaml") || !strings.Contains(out, "topology/hosts/fresh.yaml") || strings.Contains(out, "ignored.yaml") || strings.Contains(out, "ab.yaml") {
		t.Errorf("tracked and untracked input selection: %v %s", err, out)
	}
}

func TestInventoryAcceptanceNodeNames(t *testing.T) {
	fixture := func(t *testing.T, second string) inventoryFixture {
		t.Helper()
		f := inventoryCheckFixture(t)
		writeFile(t, filepath.Join(f.root, "topology/hosts/ab.yaml"), inventoryUplinkAB)
		writeFile(t, filepath.Join(f.root, "topology/clusters/blue.yaml"), inventoryBlue+
			"  backup:\n    role: controlplane\n    nodes:\n      "+second+": {"+inventoryNode+", host: ab, ip_last_octet: 11}\n")
		return f
	}
	requireDuplicate := func(t *testing.T, out string, err error) {
		t.Helper()
		if err == nil {
			t.Fatal("accepted duplicate node")
		}
		diagnostic := strings.ToLower(out + "\n" + err.Error())
		for _, line := range strings.Split(diagnostic, "\n") {
			if strings.Contains(line, "blue") && strings.Contains(line, "primary") && regexp.MustCompile(`duplicate|more than once|more than one|multiple pools|both|repeated|unique|twice|already`).MatchString(line) {
				return
			}
		}
		t.Error("expected duplicate node primary in cluster blue")
	}
	check := func(t *testing.T, f inventoryFixture) (string, error) {
		t.Helper()
		return run(t, "--project", f.root, "check", "--root", f.root, "--only", "topology-schema")
	}
	t.Run("schema", func(t *testing.T) {
		f := fixture(t, "primary")
		out, err := check(t, f)
		requireDuplicate(t, out, err)
	})
	for _, verb := range []string{"configure", "install"} {
		t.Run(verb, func(t *testing.T) {
			f := fixture(t, "primary")
			args := []string{verb, "a"}
			path := filepath.Join(f.root, "ansible/inventory/host_vars/a.sops.yaml")
			const encrypted = "luks_passphrase: ENC[fixture]\n"
			if verb == "install" {
				args = append(args, "--apply")
				writeFile(t, path, encrypted)
			}
			out, err := f.run(t, args...)
			if len(playbookRuns(t, filepath.Join(f.record, "runs"))) != 0 {
				t.Error("launched playbook with duplicate nodes")
			}
			if verb == "install" {
				if raw, e := os.ReadFile(path); e != nil || string(raw) != encrypted {
					t.Error("passphrase changed before rejection")
				}
			}
			requireDuplicate(t, out, err)
		})
	}
	t.Run("custom", func(t *testing.T) {
		f := fixture(t, "primary")
		custom := filepath.Join(f.root, "custom")
		writeFile(t, custom, "[hosts]\na\n")
		t.Setenv("ANSIBLE_INVENTORY", custom)
		t.Setenv("ANSIBLE_INVENTORY_ENABLED", "ini")
		if _, err := f.run(t, "configure", "a"); err != nil {
			t.Fatal(err)
		}
		f.check(t, "autark8s.host.host --limit a --check", "ini")
	})
	for _, tc := range []struct{ name, extra string }{
		{"distinct", ""},
		{"reuse across clusters", "      - {name: green, bridge: br-local-4, vlan: null, mtu: 1400, api_hostname: api.green.example.org, controlplanes: [{name: primary, out_ip: 10.33.4.10}], api_peers: []}\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fixture(t, "secondary")
			if tc.extra != "" {
				green := strings.NewReplacer("blue", "green", "id: 3", "id: 4").Replace(inventoryBlue)
				writeFile(t, filepath.Join(f.root, "topology/clusters/green.yaml"), green)
			}
			t.Run("schema", func(t *testing.T) {
				if out, err := check(t, f); err != nil || out != "PASS topology-schema\n" {
					t.Errorf("valid node names: %v %s", err, out)
				}
			})
			t.Run("inventory", func(t *testing.T) {
				if _, err := f.run(t, "configure", "a"); err != nil {
					t.Fatal(err)
				}
				f.check(t, "autark8s.host.host --limit a --check", "yaml")
				f.compare(t, "hosts:\n"+
					"  a: {ansible_host: 192.0.2.1, provider_id: null, storage: {}, hardware_drives: [], uplink_mac: null, resolvers_servers: [9.9.9.9, 149.112.112.112], alloy_ingest_url: '', clusters: []}\n"+
					"  ab:\n"+
					"    ansible_host: 192.0.2.2\n"+
					"    provider_id: null\n"+
					"    storage: {}\n"+
					"    hardware_drives: []\n"+
					"    uplink_mac: '02:00:00:00:00:02'\n"+
					"    resolvers_servers: [9.9.9.9, 149.112.112.112]\n"+
					"    alloy_ingest_url: ''\n"+
					"    clusters:\n"+
					"      - {name: blue, bridge: br-local-3, vlan: null, mtu: 1400, api_hostname: api.blue.example.org, controlplanes: [{name: primary, out_ip: 10.33.3.10}, {name: secondary, out_ip: 10.33.3.11}], api_peers: []}\n"+tc.extra+
					"vars: {admin_ssh_keys: [], trust_roots_pem: \"\"}\n")
			})
		})
	}
}

func TestInventoryAcceptanceGroupNames(t *testing.T) {
	host := func(t *testing.T, name string) inventoryFixture {
		t.Helper()
		f := inventoryCheckFixture(t)
		writeFile(t, filepath.Join(f.root, "topology/hosts", name+".yaml"), strings.Replace(inventoryHostAB, "name: ab", "name: "+name, 1))
		if err := os.Remove(filepath.Join(f.root, "topology/hosts/ab.yaml")); err != nil {
			t.Fatal(err)
		}
		return f
	}
	for name, reason := range map[string]string{"all": "group", "ungrouped": "group", "hosts": "group", "localhost": "workstation"} {
		t.Run(name, func(t *testing.T) {
			for _, verb := range []string{"configure", "install"} {
				t.Run(verb, func(t *testing.T) {
					f := host(t, name)
					args := []string{verb, "a"}
					path := filepath.Join(f.root, "ansible/inventory/host_vars/a.sops.yaml")
					const encrypted = "luks_passphrase: ENC[fixture]\n"
					if verb == "install" {
						args = append(args, "--apply")
						writeFile(t, path, encrypted)
					}
					out, err := f.run(t, args...)
					if len(playbookRuns(t, filepath.Join(f.record, "runs"))) != 0 {
						t.Error("launched playbook with a host name Ansible reserves")
					}
					if verb == "install" {
						if raw, e := os.ReadFile(path); e != nil || string(raw) != encrypted {
							t.Error("passphrase changed before rejection")
						}
					}
					if err == nil {
						t.Fatal("accepted physical host named " + name)
					}
					diagnostic := strings.ToLower(out + "\n" + err.Error())
					hasReason := regexp.MustCompile(`\b` + reason + `s?\b`).MatchString(diagnostic)
					if !regexp.MustCompile(`\b`+name+`\b`).MatchString(diagnostic) || !strings.Contains(diagnostic, "ansible") || !hasReason {
						t.Errorf("expected host %s, Ansible and %s: %s", name, reason, diagnostic)
					}
				})
			}
			t.Run("schema", func(t *testing.T) {
				f := host(t, name)
				out, err := run(t, "--project", f.root, "check", "--root", f.root, "--only", "topology-schema")
				if err != nil || out != "PASS topology-schema\n" {
					t.Errorf("schema rejected %s: %v %s", name, err, out)
				}
			})
			t.Run("custom", func(t *testing.T) {
				f := host(t, name)
				custom := filepath.Join(f.root, "custom")
				writeFile(t, custom, "[custom]\na\nremoteonly\n")
				t.Setenv("ANSIBLE_INVENTORY", custom)
				t.Setenv("ANSIBLE_INVENTORY_ENABLED", "ini")
				if _, err := f.run(t, "configure", "remoteonly"); err == nil || !strings.Contains(err.Error(), "topology/hosts/remoteonly.yaml") {
					t.Errorf("missing project host refusal: %v", err)
				}
				if _, err := f.run(t, "configure", "a"); err != nil {
					t.Fatal(err)
				}
				f.check(t, "autark8s.host.host --limit a --check", "ini")
			})
			t.Run("VM", func(t *testing.T) {
				f := newInventoryFixture(t)
				writeFile(t, filepath.Join(f.root, "topology/hosts/ab.yaml"), inventoryUplinkAB)
				writeFile(t, filepath.Join(f.root, "topology/clusters/blue.yaml"), strings.Replace(inventoryBlue, "primary:", name+":", 1))
				if _, err := f.run(t, "configure", "ab"); err != nil {
					t.Fatal(err)
				}
				f.check(t, "autark8s.host.host --limit ab --check", "yaml")
				f.compare(t, "hosts:\n"+
					"  a: {ansible_host: 192.0.2.1, provider_id: null, storage: {}, hardware_drives: [], uplink_mac: null, resolvers_servers: [9.9.9.9, 149.112.112.112], alloy_ingest_url: '', clusters: []}\n"+
					"  ab: {ansible_host: 192.0.2.2, provider_id: null, storage: {}, hardware_drives: [], uplink_mac: '02:00:00:00:00:02', resolvers_servers: [9.9.9.9, 149.112.112.112], alloy_ingest_url: '', clusters: [{name: blue, bridge: br-local-3, vlan: null, mtu: 1400, api_hostname: api.blue.example.org, controlplanes: [{name: "+name+", out_ip: 10.33.3.10}], api_peers: []}]}\n"+
					"vars: {admin_ssh_keys: [], trust_roots_pem: \"\"}\n")
			})
		})
	}
	for _, name := range []string{"alloy", "ungrouped-east", "hosts-east", "localhost-east"} {
		t.Run(name, func(t *testing.T) {
			f := host(t, name)
			if _, err := f.run(t, "configure", name); err != nil {
				t.Fatal(err)
			}
			f.check(t, "autark8s.host.host --limit "+name+" --check", "yaml")
			f.compare(t, "hosts:\n"+
				"  a: {ansible_host: 192.0.2.1, provider_id: null, storage: {}, hardware_drives: [], uplink_mac: null, resolvers_servers: [9.9.9.9, 149.112.112.112], alloy_ingest_url: '', clusters: []}\n"+
				"  "+name+": {ansible_host: 192.0.2.2, provider_id: null, storage: {}, hardware_drives: [], uplink_mac: null, resolvers_servers: [9.9.9.9, 149.112.112.112], alloy_ingest_url: '', clusters: []}\n"+
				"vars: {admin_ssh_keys: [], trust_roots_pem: \"\"}\n")
		})
	}
}
