// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAddHostNeedsItsFourFacts(t *testing.T) {
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "--project", root, "host", "add", "host-1", "--address", "198.51.100.10"); err == nil {
		t.Error("accepted a host with no region, CPUs or memory")
	}
}

func TestAddHostRefusesFlagsThatDoNotFitTogether(t *testing.T) {
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	const address, region = "198.51.100.10", "fsn1.hetzner"
	for name, args := range map[string][]string{
		"no address":                     {"--region", region, "--cpus", "4", "--memory-mib", "65536"},
		"no region":                      {"--address", address, "--cpus", "4", "--memory-mib", "65536"},
		"no CPUs and no memory":          {"--address", address, "--region", region},
		"CPUs without memory":            {"--address", address, "--region", region, "--cpus", "4"},
		"memory without CPUs":            {"--address", address, "--region", region, "--memory-mib", "65536"},
		"--read-hardware with --cpus":    {"--address", address, "--region", region, "--read-hardware", "--cpus", "4"},
		"--read-hardware with memory":    {"--address", address, "--region", region, "--read-hardware", "--memory-mib", "65536"},
		"--read-hardware with no addr":   {"--region", region, "--read-hardware"},
		"--read-hardware with a name":    {"--address", "host.example.com", "--region", region, "--read-hardware"},
		"--from, which no longer exists": {"--from", address, "--region", region},
	} {
		if _, err := run(t, append([]string{"--project", root, "host", "add", "host-1"}, args...)...); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if entries, _ := os.ReadDir(filepath.Join(root, "topology", "hosts")); len(entries) != 0 {
		t.Errorf("wrote %d host files", len(entries))
	}
}

func TestAddHostReadsTheHardwareOverSSHOnlyWithReadHardware(t *testing.T) {
	stubTool(t, "sops", sopsStub)
	server, err := os.ReadFile(filepath.Join("..", "..", "internal", "project", "testdata", "hardware-dedicated.txt"))
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "server.txt"), server, 0o644); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\ntouch " + filepath.Join(bin, "called") + "\ncat >/dev/null\ncat " + filepath.Join(bin, "server.txt") + "\n"
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}

	if _, err := run(t, "--project", root, "host", "add", "host-1", "--address", "198.51.100.10", "--region", "fsn1.hetzner", "--cpus", "4", "--memory-mib", "65536"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(bin, "called")); err == nil {
		t.Error("ran ssh without --read-hardware")
	}
	given, err := os.ReadFile(filepath.Join(root, "topology", "hosts", "host-1.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(given), "address: 198.51.100.10") || !strings.Contains(string(given), "memory_mib: 65536") {
		t.Errorf("the flags are not in the file:\n%s", given)
	}

	if _, err := run(t, "--project", root, "host", "add", "host-2", "--address", "198.51.100.10", "--region", "fsn1.hetzner", "--read-hardware"); err != nil {
		t.Fatal(err)
	}
	read, err := os.ReadFile(filepath.Join(root, "topology", "hosts", "host-2.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"address: 198.51.100.10", "memory_mib: 64081", "nvme-EXAMPLE_NVME_512GB_S0000001"} {
		if !strings.Contains(string(read), want) {
			t.Errorf("the file lacks %q:\n%s", want, read)
		}
	}
}
