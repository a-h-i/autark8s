// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"strings"
	"testing"
)

func TestHostTextRefusesWhatTheSchemaWould(t *testing.T) {
	good := Host{Name: "host-1", Region: "fsn1.hetzner", Address: "198.51.100.10", CPUs: CPUsUpTo(4), Hardware: Hardware{MemoryMiB: 65536}}
	if _, err := HostText(good); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		want   string
		change func(*Host)
	}{
		"no region":             {"region", func(h *Host) { h.Region = "" }},
		"a region with a space": {"region", func(h *Host) { h.Region = "fsn1 hetzner" }},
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
		h := good
		c.change(&h)
		if _, err := HostText(h); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want one naming %q", name, err, c.want)
		}
	}
}
