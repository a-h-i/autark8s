// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

const publicFile = "name: public\nvlan: 4000\nsubnets:\n  - { ip: 192.0.2.0, mask: 28, gateway: 192.0.2.1 }\nclusters:\n  small: { addresses: [] }\n"

// addressProject is a project with the cluster small and, when text is given, the vSwitch public.
func addressProject(t *testing.T, text string) (root, file string) {
	t.Helper()
	root = t.TempDir()
	file = filepath.Join(root, "topology", "vswitches", "public.yaml")
	writeFile(t, filepath.Join(root, "autark8s.yaml"), "{}\n")
	writeFile(t, filepath.Join(root, "topology", "clusters", "small.yaml"), "name: small\n")
	if text != "" {
		writeFile(t, file, text)
	}
	return root, file
}

func wantFile(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != want {
		t.Errorf("%v, the file is:\n%s\nwant:\n%s", err, got, want)
	}
}

// Scenario 1: two --subnet values are written with their gateways, in the order typed.
func TestVSwitchAddWritesTheSubnetsInTheOrderTyped(t *testing.T) {
	root, file := addressProject(t, "")

	out, err := run(t, "--project", root, "vswitch", "add", "public", "--cluster", "small",
		"--subnet", "198.51.100.0/29=198.51.100.1", "--subnet", "192.0.2.0/28=192.0.2.1")

	if err != nil {
		t.Fatalf("%v, printed:\n%s", err, out)
	}
	wantFile(t, file, "# A vSwitch: the provider's private network between servers, and the clusters on it.\n"+
		"name: public\n"+
		"vlan: 4000\n"+
		"# Keep the order of subnets: the position of a subnet sets its routing table on the nodes.\n"+
		"subnets:\n"+
		"  - { ip: 198.51.100.0, mask: 29, gateway: 198.51.100.1 }\n"+
		"  - { ip: 192.0.2.0, mask: 28, gateway: 192.0.2.1 }\n"+
		"# Every node of each cluster here is on the vSwitch. addresses: the public addresses the cluster may hand out.\n"+
		"clusters:\n"+
		"  small: { addresses: [] }\n")
}

// Scenario 2: --hetzner with --subnet is refused and no file is written.
func TestVSwitchAddRefusesASubnetWithAnImport(t *testing.T) {
	root, file := addressProject(t, "")

	_, err := run(t, "--project", root, "vswitch", "add", "public", "--hetzner", "--subnet", "192.0.2.0/28=192.0.2.1")

	if err == nil || err.Error() != "--hetzner cannot be combined with --subnet" {
		t.Errorf("%v", err)
	}
	if _, statErr := os.Stat(file); !errors.Is(statErr, fs.ErrNotExist) {
		t.Errorf("a file was written: %v", statErr)
	}
}

// Scenario 3: blocks are appended after those the cluster has, a bare address as /32, and one it has is named and left.
func TestVSwitchAddressAddAppendsTheBlocks(t *testing.T) {
	root, file := addressProject(t, publicFile)
	const next = "changed topology/vswitches/public.yaml\nnext: run `autark8s cluster sync small --files-only`\n"
	head := "name: public\nvlan: 4000\nsubnets:\n  - {ip: 192.0.2.0, mask: 28, gateway: 192.0.2.1}\nclusters:\n  small: {addresses: ["

	out, err := run(t, "--project", root, "vswitch", "address", "add", "public", "small", "192.0.2.2")
	if err != nil || out != next {
		t.Fatalf("%v, printed:\n%s", err, out)
	}
	wantFile(t, file, head+"{ip: 192.0.2.2, prefix: 32}]}\n")

	out, err = run(t, "--project", root, "vswitch", "address", "add", "public", "small", "192.0.2.4/32")
	if err != nil || out != next {
		t.Fatalf("%v, printed:\n%s", err, out)
	}
	wantFile(t, file, head+"{ip: 192.0.2.2, prefix: 32}, {ip: 192.0.2.4, prefix: 32}]}\n")

	out, err = run(t, "--project", root, "vswitch", "address", "add", "public", "small", "192.0.2.2/32", "192.0.2.8/30")
	if err != nil || out != "small has 192.0.2.2/32 already\n"+next {
		t.Fatalf("%v, printed:\n%s", err, out)
	}
	both := head + "{ip: 192.0.2.2, prefix: 32}, {ip: 192.0.2.4, prefix: 32}, {ip: 192.0.2.8, prefix: 30}]}\n"
	wantFile(t, file, both)

	out, err = run(t, "--project", root, "vswitch", "address", "add", "public", "small", "192.0.2.8/30")
	if err != nil || out != "small has 192.0.2.8/30 already\nnothing changed\n" {
		t.Errorf("%v, printed:\n%s", err, out)
	}
	wantFile(t, file, both)
}

// Scenario 4: exactly the named blocks are taken out, and one the cluster does not have refuses the whole command.
func TestVSwitchAddressRemoveTakesOutTheBlocksNamed(t *testing.T) {
	const raw = "name: public\nvlan: 4000\nsubnets:\n  - { ip: 192.0.2.0, mask: 28, gateway: 192.0.2.1 }\nclusters:\n" +
		"  small: { addresses: [{ ip: 192.0.2.2, prefix: 32 }, { ip: 192.0.2.8, prefix: 30 }, { ip: 192.0.2.3, prefix: 32 }] }\n"
	root, file := addressProject(t, raw)

	_, err := run(t, "--project", root, "vswitch", "address", "remove", "public", "small", "192.0.2.8/30", "192.0.2.4/32")
	if err == nil || err.Error() != "small does not have 192.0.2.4/32 on public" {
		t.Errorf("%v", err)
	}
	wantFile(t, file, raw)

	out, err := run(t, "--project", root, "vswitch", "address", "remove", "public", "small", "192.0.2.8/30", "192.0.2.2")
	if err != nil || out != "changed topology/vswitches/public.yaml\nnext: run `autark8s cluster sync small --files-only`\n" {
		t.Fatalf("%v, printed:\n%s", err, out)
	}
	wantFile(t, file, "name: public\nvlan: 4000\nsubnets:\n  - {ip: 192.0.2.0, mask: 28, gateway: 192.0.2.1}\nclusters:\n"+
		"  small: {addresses: [{ip: 192.0.2.3, prefix: 32}]}\n")
}

// Scenario 5: a block outside the subnets, or not aligned, is refused and the file is unchanged.
func TestVSwitchAddressAddRefusesABlockThatIsNotInASubnet(t *testing.T) {
	for block, want := range map[string]string{
		"203.0.113.3/32": "203.0.113.3/32 is outside the vSwitch's subnets",
		"192.0.2.9/30":   "192.0.2.9/30 is not aligned: the /30 there is 192.0.2.8/30",
		"192.0.2.0/27": "192.0.2.0/27 is outside the vSwitch's subnets\n" +
			"192.0.2.0/27 overlaps 192.0.2.2/32, which cluster small holds\n" +
			"33 public addresses for cluster small: at most 31",
	} {
		root, file := addressProject(t, publicFile)

		_, err := run(t, "--project", root, "vswitch", "address", "add", "public", "small", "192.0.2.2", block)

		if err == nil || err.Error() != want {
			t.Errorf("%s: %v", block, err)
		}
		wantFile(t, file, publicFile)
	}
}
