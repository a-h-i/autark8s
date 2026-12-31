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

func TestAddHostNamesThePasswordOnlyForAnIngestWithoutOne(t *testing.T) {
	const install = "  autark8s host install host-1: shows what the install would erase, then installs\n"
	for name, c := range map[string]struct {
		ingest, password bool
		names            bool
	}{
		"no ingest":                          {},
		"no ingest, and a password":          {password: true},
		"an ingest, and a password":          {ingest: true, password: true},
		"an ingest, and no password for it ": {ingest: true, names: true},
	} {
		t.Run(name, func(t *testing.T) {
			root, _ := hostProject(t)
			if c.ingest {
				if out, err := run(t, "--project", root, "observability", "set", "--url", ingestOutside, "--apply"); err != nil {
					t.Fatalf("%v\n%s", err, out)
				}
			}
			if c.password {
				writeFile(t, filepath.Join(root, hostsPasswordFile), hostsPassword)
			}
			out, err := run(t, "--project", root, "host", "add", "host-1", "--address", "198.51.100.10", "--region", "west", "--cpus", "4", "--memory-mib", "65536")
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			_, next, _ := strings.Cut(out, "next, once the file describes the host:\n")
			if !strings.HasSuffix(next, install) {
				t.Errorf("does not end with the install:\n%s", out)
			}
			if c.names {
				names(t, next, "autark8s secret new "+hostsPasswordFile+" alloy_ingest_password", "sops edit "+hostsPasswordFile)
			} else if strings.Contains(out, "alloy_ingest_password") || next != install {
				t.Errorf("names more than the install:\n%s", out)
			}
		})
	}
}

func TestAddHostWithoutAPassphraseWritesNoHostFile(t *testing.T) {
	root, _ := hostProject(t)
	stubTool(t, "sops", "#!/bin/sh\ncat >/dev/null\necho 'no key' >&2\nexit 1\n")
	before := projectTree(t, root)
	out, err := run(t, "--project", root, "host", "add", "host-1", "--address", "198.51.100.10", "--region", "west", "--cpus", "4", "--memory-mib", "65536")
	if err == nil || !strings.Contains(err.Error(), "no key") || !strings.Contains(err.Error(), "admin add") {
		t.Fatalf("got %v\n%s", err, out)
	}
	if after := projectTree(t, root); !maps.Equal(after, before) {
		t.Errorf("changed the project:\n%s", out)
	}
}
