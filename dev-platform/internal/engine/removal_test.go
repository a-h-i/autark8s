// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

func TestARemovalWhosePowerCutFailsKeepsTheServer(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	s := w.mustServer(w.spec("dev", "a", "198.51.100.10"))
	w.machines.killFailure = map[string]error{unit(s.ID): fail(protocol.CodeInternal, "systemctl --user stop: exit status 1")}
	for what, remove := range map[string]func() error{
		"server rm":    func() error { return w.client.RemoveServer(t.Context(), s.ID) },
		"namespace rm": func() error { return w.client.RemoveNamespace(t.Context(), "dev") },
	} {
		if err := remove(); err == nil || !strings.Contains(err.Error(), "systemctl --user stop: exit status 1") {
			t.Fatalf("%s with the VM still running: %v", what, err)
		}
		left, err := w.client.Servers(t.Context(), "dev")
		if err != nil || len(left) != 1 || left[0].ID != s.ID || left[0].State != protocol.ServerRemoving {
			t.Fatalf("after %s: %v %v", what, left, err)
		}
		if !slices.Contains(w.files(s.ID), "drive0.raw") || w.insides.uplinkCount() != 1 {
			t.Fatalf("%s took from a running VM: files %v, %d uplinks", what, w.files(s.ID), w.insides.uplinkCount())
		}
	}
	w.machines.killFailure = nil
	if err := w.client.RemoveServer(t.Context(), s.ID); err != nil {
		t.Fatal(err)
	}
	if left := w.files(s.ID); len(left) != 0 {
		t.Fatalf("left %v", left)
	}
}
