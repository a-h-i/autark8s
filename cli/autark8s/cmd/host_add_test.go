// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

func TestAddHostNamesWhatIsMissingOrDoesNotFit(t *testing.T) {
	sshRan := filepath.Join(t.TempDir(), "ran")
	stubTool(t, "ssh", "#!/bin/sh\ntouch "+sshRan+"\n")
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	const address, region = "198.51.100.10", "fsn1.hetzner"
	for name, c := range map[string]struct {
		args []string
		want string
		// says are the parts of an error whose wording is the flag library's.
		says []string
	}{
		"only an address":                 {[]string{"--address", address}, "missing --region, --cpus, --memory-mib", nil},
		"no address":                      {[]string{"--region", region, "--cpus", "4", "--memory-mib", "65536"}, "missing --address", nil},
		"no region":                       {[]string{"--address", address, "--cpus", "4", "--memory-mib", "65536"}, "missing --region", nil},
		"no CPUs and no memory":           {[]string{"--address", address, "--region", region}, "missing --cpus, --memory-mib", nil},
		"CPUs without memory":             {[]string{"--address", address, "--region", region, "--cpus", "4"}, "missing --memory-mib", nil},
		"memory without CPUs":             {[]string{"--address", address, "--region", region, "--memory-mib", "65536"}, "missing --cpus", nil},
		"a negative number of CPUs":       {[]string{"--address", address, "--region", region, "--cpus", "-1", "--memory-mib", "65536"}, "cpus must be 1 or more", nil},
		"--read-hardware with --cpus":     {[]string{"--address", address, "--region", region, "--read-hardware", "--cpus", "4"}, "", []string{"none of the others can be", "read-hardware", "cpus"}},
		"--read-hardware with memory":     {[]string{"--address", address, "--region", region, "--read-hardware", "--memory-mib", "65536"}, "", []string{"none of the others can be", "read-hardware", "memory-mib"}},
		"--read-hardware with no address": {[]string{"--region", region, "--read-hardware"}, "missing --address", nil},
		"--read-hardware with a name":     {[]string{"--address", "host.example.com", "--region", region, "--read-hardware"}, `address "host.example.com" is not an IPv4 address`, nil},
		"--from, which no longer exists":  {[]string{"--from", address, "--region", region}, "", []string{"unknown flag", "--from"}},
	} {
		_, err := run(t, append([]string{"--project", root, "host", "add", "host-1"}, c.args...)...)
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		if c.want != "" && err.Error() != c.want {
			t.Errorf("%s: got %v, want %s", name, err, c.want)
		}
		for _, part := range c.says {
			if !strings.Contains(err.Error(), part) {
				t.Errorf("%s: got %v, want %q in it", name, err, part)
			}
		}
	}
	if entries, _ := os.ReadDir(filepath.Join(root, "topology", "hosts")); len(entries) != 0 {
		t.Errorf("wrote %d host files", len(entries))
	}
	if _, err := os.Stat(sshRan); err == nil {
		t.Error("ran ssh")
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
	tooltest.WriteProgram(t, filepath.Join(bin, "ssh"), script)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}

	if _, err := run(t, "--project", root, "host", "add", "host-1", "--address", "198.51.100.10", "--region", "fsn1.hetzner", "--cpus", "4", "--memory-mib", "65536", "--apply"); err != nil {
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

	if _, err := run(t, "--project", root, "host", "add", "host-2", "--address", "198.51.100.10", "--region", "fsn1.hetzner", "--read-hardware", "--apply"); err != nil {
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

func TestAddHostWritesTheHostFileAloneOnceItIsToldTo(t *testing.T) {
	root, _ := hostProject(t)
	stubTool(t, "sops", "#!/bin/sh\nexit 1\n")
	writeFile(t, filepath.Join(root, "autark8s.yaml"), "dns: { infra: { zone: infra.example.com } }\nobservability: { ingest: { cluster: mon } }\n")
	if err := os.MkdirAll(filepath.Join(root, "topology", "hosts"), 0o755); err != nil {
		t.Fatal(err)
	}
	before := projectTree(t, root)
	args := []string{"--project", root, "host", "add", "host-1", "--address", "198.51.100.10", "--region", "west", "--cpus", "4", "--memory-mib", "65536"}
	const plan = "\nhost-1: 1 change\n\n 1. New host: topology/hosts/host-1.yaml\n      198.51.100.10 in west, 4 CPUs, 65536 MiB of memory\n\n"
	out, err := run(t, args...)
	if want := plan + "dry run: nothing changed; pass --apply to make the change\n"; err != nil || out != want {
		t.Errorf("without --apply: %v, printed\n%s\nwant\n%s", err, out, want)
	}
	if !maps.Equal(projectTree(t, root), before) {
		t.Error("changed the project without --apply")
	}
	out, err = run(t, append(args, "--apply")...)
	want := plan + "created topology/hosts/host-1.yaml\nnext, once the file says how the drives are used: `autark8s host install host-1`, which shows what it would erase, then asks\n"
	if err != nil || out != want {
		t.Errorf("with --apply: %v, printed\n%s\nwant\n%s", err, out, want)
	}
	after := projectTree(t, root)
	delete(after, filepath.Join(root, "topology", "hosts", "host-1.yaml"))
	if !maps.Equal(after, before) {
		t.Error("wrote more than the host file")
	}
}
