// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/topology/topologytest"
)

// vswitchFile is the text of the vSwitch public with the subnet 192.0.2.0/28 and the clusters given.
func vswitchFile(clusters string) string {
	return "name: public\nvlan: 4000\nsubnets:\n  - { ip: 192.0.2.0, mask: 28, gateway: 192.0.2.1 }\nclusters:\n" + clusters
}

// checkFaults runs the topology check and gives each fault line of a topology file, sorted.
func checkFaults(t *testing.T, root string) ([]string, error) {
	t.Helper()
	out, err := run(t, "--project", root, "check", "--only", "topology-schema")
	var lines []string
	for line := range strings.SplitSeq(out, "\n") {
		if line = strings.TrimSpace(line); strings.HasPrefix(line, "topology/") {
			lines = append(lines, line)
		}
	}
	slices.Sort(lines)
	return lines, err
}

func wantFaults(t *testing.T, root string, want ...string) {
	t.Helper()
	got, err := checkFaults(t, root)
	slices.Sort(want)
	if (err == nil) != (len(want) == 0) || !slices.Equal(got, want) {
		t.Errorf("err %v, faults:\n%s\nwant:\n%s", err, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Scenario 1: check lists every address fault, each with its file and values.
func TestCheckListsEveryAddressFault(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "autark8s.yaml"), "{}\n")
	writeFile(t, filepath.Join(root, "topology", "vswitches", "public.yaml"),
		"name: public\nvlan: 4000\nsubnets:\n  - { ip: 192.0.2.0, mask: 28, gateway: 192.0.9.1 }\nclusters:\n"+
			"  blue: { addresses: [{ ip: 192.0.2.5, prefix: 32 }] }\n  small: { addresses: [{ ip: 192.0.2.5, prefix: 32 }] }\n")

	wantFaults(t, root,
		"topology/vswitches/public.yaml: gateway 192.0.9.1 is outside its subnet 192.0.2.0/28",
		"topology/vswitches/public.yaml: 192.0.2.5/32 overlaps 192.0.2.5/32, which cluster blue holds",
	)
}

// Scenario 2: the network, gateway and broadcast addresses are refused where they are typed.
func TestAReservedAddressIsRefusedWhereItIsTyped(t *testing.T) {
	for address, what := range map[string]string{"192.0.2.0": "network address", "192.0.2.1": "gateway", "192.0.2.15": "broadcast address"} {
		root, file := addressProject(t, publicFile)

		_, err := run(t, "--project", root, "vswitch", "address", "add", "public", "small", address)

		want := address + " is the " + what + " of 192.0.2.0/28: choose another address"
		if err == nil || err.Error() != want {
			t.Errorf("%s: %v, want %q", address, err, want)
		}
		wantFile(t, file, publicFile)
	}
}

// Scenario 3: an address is given out once, and the refusal names the cluster and block that hold it.
func TestAnAddressIsGivenOutOnce(t *testing.T) {
	text := vswitchFile("  blue: { addresses: [{ ip: 192.0.2.8, prefix: 30 }] }\n  small: { addresses: [] }\n")
	root, file := addressProject(t, text)

	_, err := run(t, "--project", root, "vswitch", "address", "add", "public", "small", "192.0.2.9")

	const want = "192.0.2.9/32 overlaps 192.0.2.8/30, which cluster blue holds"
	if err == nil || err.Error() != want {
		t.Errorf("%v, want %q", err, want)
	}
	wantFile(t, file, text)
}

// Scenario 4: a new vSwitch's subnet is usable.
func TestANewVSwitchWithAnUnusableSubnetIsRefused(t *testing.T) {
	for subnet, want := range map[string]string{
		"192.0.2.0/28=192.0.9.1":  "gateway 192.0.9.1 is outside its subnet 192.0.2.0/28",
		"192.0.2.0/28=192.0.2.0":  "gateway 192.0.2.0 is the network address of 192.0.2.0/28: use another address in it",
		"192.0.2.0/28=192.0.2.15": "gateway 192.0.2.15 is the broadcast address of 192.0.2.0/28: use another address in it",
		"192.0.2.0/23=192.0.2.1":  "subnet 192.0.2.0/23: the mask must be 24 to 30",
		"192.0.2.0/31=192.0.2.1":  "subnet 192.0.2.0/31: the mask must be 24 to 30",
	} {
		root, file := addressProject(t, "")

		_, err := run(t, "--project", root, "vswitch", "add", "public", "--cluster", "small", "--subnet", subnet)

		if err == nil || err.Error() != want {
			t.Errorf("%s: %v, want %q", subnet, err, want)
		}
		if _, statErr := os.Stat(file); !os.IsNotExist(statErr) {
			t.Errorf("%s: a file was written: %v", subnet, statErr)
		}
	}
}

// Scenario 5: cluster sync refuses an address fault of its vSwitch, its own or another cluster's, and changes no file.
func TestClusterSyncStopsBeforeItWritesOnAnAddressFault(t *testing.T) {
	const gateway = "192.0.2.1 is the gateway of 192.0.2.0/28: choose another address"
	const network = "192.0.2.0 is the network address of 192.0.2.0/28: choose another address"
	for name, c := range map[string]struct{ clusters, want string }{
		"this cluster's": {"  ci: { addresses: [{ ip: 192.0.2.1, prefix: 32 }] }\n", gateway},
		"another's":      {"  blue: { addresses: [{ ip: 192.0.2.0, prefix: 32 }] }\n  ci: { addresses: [{ ip: 192.0.2.3, prefix: 32 }] }\n", network},
	} {
		p := newSyncProject(t, noDisk)
		p.write(t, "topology/vswitches/public.yaml", vswitchFile(c.clusters))
		before := projectTree(t, p.root)

		_, err := p.sync(t, noTerminal(), "--files-only")

		want := "topology/vswitches/public.yaml: " + c.want
		if err == nil || err.Error() != want {
			t.Errorf("%s: %v, want %q", name, err, want)
		}
		if !maps.Equal(before, projectTree(t, p.root)) {
			t.Errorf("%s: sync changed the project", name)
		}
	}
}

// Scenario 6: a bad subnet from Robot is not imported, and neither the file nor Robot changes.
func TestHetznerVSwitchSyncDoesNotImportABadSubnet(t *testing.T) {
	for subnet, want := range map[string]string{
		`{"ip":"192.0.2.0","mask":29,"gateway":"192.0.9.1"}`: `gateway 192\.0\.9\.1 is outside its subnet 192\.0\.2\.0/29`,
		`{"ip":"192.0.2.0","mask":16,"gateway":"192.0.2.1"}`: `subnet 192\.0\.2\.0/16: the mask must be 24 to 30`,
	} {
		f := newSwitchRobot(t)
		writeFile(t, switchFile, emptyBlue)
		f.network(42, 4012, f.members(0, 1), subnet)

		keyReport(t, f.invoke(false, false, nil, applyBlue), want)
	}
}

// Scenario 7: two VMs of a cluster with one ip_last_octet, and two hosts with one address, fail check and are both named.
func TestCheckRefusesMachinesThatShareAnAddress(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "autark8s.yaml"), "{}\n")
	for _, host := range []string{"atlas", "borg"} {
		writeFile(t, filepath.Join(root, "topology", "hosts", host+".yaml"),
			topologytest.Host(t, "name: "+host+"\naddress: 192.0.2.11\nhardware: { memory_mib: 1, uplink: { mac: '02:00:00:00:00:01' } }\n"))
	}
	writeFile(t, filepath.Join(root, "topology", "clusters", "blue.yaml"), topologytest.Cluster(t,
		"name: blue\nnode_pools: { cps: { role: controlplane, nodes: { blue-a: { host: atlas, ip_last_octet: 10, storage_pool: images }, blue-b: { host: borg, ip_last_octet: 10, storage_pool: images } } } }\n"))

	writeFile(t, filepath.Join(root, "topology", "vswitches", "public.yaml"), "name: public\nvlan: 4000\nclusters:\n  blue: { addresses: [] }\n")

	wantFaults(t, root,
		"topology/hosts/borg.yaml: address 192.0.2.11 is also that of the host atlas",
		"topology/clusters/blue.yaml: VMs blue-a and blue-b both have ip_last_octet 10",
	)
}

// Scenario 8: a vSwitch without subnets is added, checked and synced, and takes no public address.
func TestAVSwitchWithoutSubnetsIsValidAndTakesNoAddress(t *testing.T) {
	for _, subnets := range []string{"", "subnets: []\n"} {
		root, file := addressProject(t, "")
		text := "name: public\nvlan: 4000\n" + subnets + "clusters:\n  small: { addresses: [] }\n"
		writeFile(t, file, text)
		writeFile(t, filepath.Join(root, "topology", "clusters", "small.yaml"), topologytest.Cluster(t,
			"name: small\nnode_pools: { cps: { role: controlplane, nodes: { small-a: { host: atlas, storage_pool: images } } } }\n"))
		writeFile(t, filepath.Join(root, "topology", "hosts", "atlas.yaml"),
			topologytest.Host(t, "name: atlas\nhardware: { memory_mib: 1, uplink: { mac: '02:00:00:00:00:01' } }\n"))
		wantFaults(t, root)

		_, err := run(t, "--project", root, "vswitch", "address", "add", "public", "small", "192.0.2.2")

		const want = "vSwitch public has no subnet, so small can't have a public address on it"
		if err == nil || err.Error() != want {
			t.Errorf("%q: %v, want %q", subnets, err, want)
		}
		wantFile(t, file, text)
	}

	root, _ := addressProject(t, "")
	if out, err := run(t, "--project", root, "vswitch", "add", "public", "--cluster", "small"); err != nil {
		t.Errorf("add: %v, printed:\n%s", err, out)
	}

	p := newSyncProject(t, noDisk)
	p.write(t, "topology/vswitches/public.yaml", "name: public\nvlan: 4000\nsubnets: []\nclusters:\n  ci: { addresses: [] }\n")
	if out, err := p.sync(t, noTerminal(), "--files-only"); err != nil {
		t.Errorf("sync: %v, printed:\n%s", err, out)
	}
}

// Scenario 9: a /30 leaves one address for a cluster beside its gateway.
func TestASlash30SubnetWorks(t *testing.T) {
	root, _ := addressProject(t, "")
	writeFile(t, filepath.Join(root, "topology", "clusters", "small.yaml"), topologytest.Cluster(t,
		"name: small\nnode_pools: { cps: { role: controlplane, nodes: { small-a: { host: atlas, storage_pool: images } } } }\n"))
	writeFile(t, filepath.Join(root, "topology", "hosts", "atlas.yaml"),
		topologytest.Host(t, "name: atlas\nhardware: { memory_mib: 1, uplink: { mac: '02:00:00:00:00:01' } }\n"))
	for _, args := range [][]string{
		{"vswitch", "add", "public", "--cluster", "small", "--subnet", "192.0.2.0/30=192.0.2.1"},
		{"vswitch", "address", "add", "public", "small", "192.0.2.2"},
	} {
		if out, err := run(t, append([]string{"--project", root}, args...)...); err != nil {
			t.Fatalf("%v: %v, printed:\n%s", args, err, out)
		}
	}

	wantFaults(t, root)
}

// Scenario 10: taking out an address that breaks a rule works.
func TestARepairIsNotJudgedByTheAddressRules(t *testing.T) {
	const holds = "  small: { addresses: [{ ip: 192.0.2.1, prefix: 32 }] }\n"
	for _, args := range [][]string{
		{"vswitch", "address", "remove", "public", "small", "192.0.2.1"},
		{"vswitch", "cluster", "remove", "public", "small"},
	} {
		root, _ := addressProject(t, vswitchFile(holds))

		if out, err := run(t, append([]string{"--project", root}, args...)...); err != nil {
			t.Errorf("%v: %v, printed:\n%s", args, err, out)
		}
	}
}

// The shared cases: the OpenTofu module's address fixtures, each judged alike by check.
func TestCheckJudgesTheModulesAddressFixturesAlike(t *testing.T) {
	const file = "topology/vswitches/v.yaml: "
	const reserved = ": choose another address"
	const subnet = "198.51.100.0/29"
	const badIP = "at '/clusters/t/addresses/0/ip': must be an IPv4 address, for example ip: 192.0.2.2"
	cases := map[string]string{ // the fault check lists, or "" for a fixture the module accepts
		"address_beside_ipv6_subnet":  "",
		"addresses_31":                "",
		"subnets_43":                  "",
		"subnet_mask_30":              "",
		"vswitch":                     "",
		"valid":                       "",
		"public_routes_two":           "",
		"public_routes_second_subnet": "",
		"address_not_ipv4":            badIP,
		"address_leading_zero":        badIP,
		"address_unaligned":           "198.51.100.3/31 is not aligned: the /31 there is 198.51.100.2/31",
		"address_outside_subnet":      "203.0.113.2/32 is outside the vSwitch's subnets",
		"address_network":             "198.51.100.0 is the network address of " + subnet + reserved,
		"address_gateway":             "198.51.100.1 is the gateway of " + subnet + reserved,
		"address_broadcast":           "198.51.100.7 is the broadcast address of " + subnet + reserved,
		"address_overlap_clusters":    "198.51.100.2/32 overlaps 198.51.100.2/32, which cluster t holds",
		"address_overlap_inside":      "198.51.100.6/31 overlaps 198.51.100.4/30, which cluster t holds",
		"address_too_many":            "32 public addresses for cluster t: at most 31",
		"subnet_gateway_outside":      "gateway 203.0.113.1 is outside its subnet " + subnet,
		"subnet_gateway_network":      "gateway 198.51.100.0 is the network address of " + subnet + ": use another address in it",
		"subnet_mask_23":              "subnet 198.51.100.0/23: the mask must be 24 to 30",
		"subnet_mask_outside_range":   "subnet 198.51.100.0/31: the mask must be 24 to 30",
		"subnet_unaligned":            "subnet 198.51.100.4/28 is not aligned: the /28 there is 198.51.100.0/28",
		"subnets_too_many":            "44 IPv4 subnets: at most 43",
	}
	fixtures := filepath.Join("..", "..", "..", "tofu", "modules", "topology", "tests", "fixtures")
	found, err := filepath.Glob(filepath.Join(fixtures, "*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range found {
		name := filepath.Base(dir)
		if _, listed := cases[name]; !listed && (strings.HasPrefix(name, "address") || strings.HasPrefix(name, "subnet")) {
			t.Errorf("the module's fixture %s has no verdict here", name)
		}
	}
	for name, want := range cases {
		t.Run(name, func(t *testing.T) {
			// The vSwitch file is what the address rules judge; the module's cluster and host files are not the CLI's.
			raw, err := os.ReadFile(filepath.Join(fixtures, name, "vswitches", "v.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			root := t.TempDir()
			writeFile(t, filepath.Join(root, "autark8s.yaml"), "{}\n")
			writeFile(t, filepath.Join(root, "topology", "vswitches", "v.yaml"), string(raw))

			switch {
			case want == "":
				wantFaults(t, root)
			case want == badIP:
				out, err := run(t, "--project", root, "check", "--only", "topology-schema")
				if err == nil || !strings.Contains(out, want) {
					t.Errorf("%v, printed:\n%s", err, out)
				}
			default:
				wantFaults(t, root, file+want)
			}
		})
	}
}
