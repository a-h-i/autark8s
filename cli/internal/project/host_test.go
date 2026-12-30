// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

func TestAddHostWritesTheStarter(t *testing.T) {
	stubSOPS(t)
	root := t.TempDir()
	path, _, err := AddHost(context.Background(), tooltest.Env(t, root), Host{Name: "host-1", Region: "fsn1.hetzner", Address: "198.51.100.10", CPUs: CPUsUpTo(4), Hardware: Hardware{MemoryMiB: 65536}})
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(root, "topology", "hosts", "host-1.yaml"); path != want {
		t.Errorf("wrote %s, want %s", path, want)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		"name: host-1",
		"region: fsn1.hetzner",
		"address: 198.51.100.10",
		"libvirt_uri: qemu+ssh://root@198.51.100.10/system",
		"  shared: [0, 1, 2, 3]",
		"  memory_mib: 65536",
	} {
		if !strings.Contains(string(got), line+"\n") {
			t.Errorf("no line %q in:\n%s", line, got)
		}
	}
}

func TestAddHostKeepsAnExistingFile(t *testing.T) {
	stubSOPS(t)
	root := t.TempDir()
	h := Host{Name: "host-1", Region: "fsn1.hetzner", Address: "198.51.100.10", CPUs: CPUsUpTo(4), Hardware: Hardware{MemoryMiB: 65536}}
	path, _, err := AddHost(context.Background(), tooltest.Env(t, root), h)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := AddHost(context.Background(), tooltest.Env(t, root), h); !errors.Is(err, ErrExists) {
		t.Fatalf("got %v, want ErrExists", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "edited\n" {
		t.Errorf("the existing file was changed: %s", got)
	}
}

func TestAddHostRefusesWhatTheSchemaWould(t *testing.T) {
	good := Host{Name: "host-1", Region: "fsn1.hetzner", Address: "198.51.100.10", CPUs: CPUsUpTo(4), Hardware: Hardware{MemoryMiB: 65536}}
	for name, c := range map[string]struct {
		want   string
		change func(*Host)
	}{
		"a name with a capital": {"Host-1", func(h *Host) { h.Name = "Host-1" }},
		"a name with a slash":   {"../x", func(h *Host) { h.Name = "../x" }},
		"no region":             {"region", func(h *Host) { h.Region = "" }},
		"a region with a space": {"region", func(h *Host) { h.Region = "fsn1 hetzner" }},
		"an IPv6 address":       {"2001:db8::1", func(h *Host) { h.Address = "2001:db8::1" }},
		"a host name":           {"host.example.com", func(h *Host) { h.Address = "host.example.com" }},
		"no CPUs":               {"cpus", func(h *Host) { h.CPUs = nil }},
		"a CPU twice":           {"at '/cpus/shared': failed uniqueItems validation", func(h *Host) { h.CPUs = []int{0, 0} }},
		"no memory":             {"memory", func(h *Host) { h.Hardware.MemoryMiB = 0 }},
		"an upper-case MAC":     {"uplink MAC", func(h *Host) { h.Hardware.Uplink.MAC = "00:00:5E:00:53:54" }},
		"a prefix over 32":      {"uplink prefix 33", func(h *Host) { h.Hardware.Uplink = Uplink{MAC: "00:00:5e:00:53:54", Prefix: 33} }},
		"a gateway with a second line": {"uplink gateway", func(h *Host) {
			h.Hardware.Uplink = Uplink{MAC: "00:00:5e:00:53:54", Gateway: "198.51.100.1\nextra: {}"}
		}},
		"a drive id with a slash": {"drive id", func(h *Host) { h.Hardware.Drives = []Drive{{ID: "../sda", Type: "ssd"}} }},
	} {
		root := t.TempDir()
		h := good
		c.change(&h)
		if _, _, err := AddHost(context.Background(), tooltest.Env(t, root), h); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want one naming %q", name, err, c.want)
		}
		if entries, _ := os.ReadDir(root); len(entries) != 0 {
			t.Errorf("%s: wrote something", name)
		}
	}
}
