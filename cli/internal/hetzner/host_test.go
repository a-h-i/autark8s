// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hetzner

import (
	"io"
	"os"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/topology"
)

func TestAServerWithoutIPv4IsListedAtItsProviderID(t *testing.T) {
	const address = "198.51.100.11"
	without, other := server{Number: 202}, server{Number: 303, IP: address}
	for _, tc := range []struct {
		name, id, region, want string
		servers                []server
	}{
		{"its host", "202", "fsn1.hetzner", address, []server{without}},
		{"another server's ID", "203", "fsn1.hetzner", "", []server{without}},
		{"another provider's host", "202", "home.lan", "", []server{without}},
		{"address held by another server", "202", "fsn1.hetzner", "", []server{without, other}},
	} {
		hosts := map[string]host{address: {Name: "host-2", Address: address, Region: tc.region, ID: tc.id}}
		if got := listedAt(without, tc.servers, []string{address}, hosts); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestStatusRefusesANameThatIsNotOnePathElement(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(topology.HostsDir(root), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", ".", "..", "/"} {
		// Not YAML: reading the file fails before any call to Robot.
		if err := os.WriteFile(topology.HostFile(root, name), []byte("["), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := Status(t.Context(), root, name, true, io.Discard); err == nil || !strings.Contains(err.Error(), "is not a host's name") {
			t.Errorf("%q: got %v", name, err)
		}
	}
}
