// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package talosupgrade

import "testing"

func TestPhaseAfterAStop(t *testing.T) {
	old := Image{"v1.14.7", "a"}
	patch := Image{"v1.14.9", "a"}
	next := Image{"v1.15.0", "a"}
	extensions := Image{"v1.15.0", "b"}
	for _, test := range []struct {
		stop  string
		facts Facts
		want  Image
		phase Phase
	}{
		{"before marking, including a failed snapshot or blocked drain", Facts{Running: old}, next, Install},
		{"changed extensions alone", Facts{Running: next}, extensions, Install},
		{"finished peer", Facts{Running: next}, next, Current},
		{"silent without a target", Facts{}, next, Unavailable},
		{"another installer, no target", Facts{Running: old, Installing: true}, next, Unavailable},
		{"marked before the installer started", Facts{Running: old, Target: &next}, next, Install},
		{"client killed and installer still running", Facts{Running: old, Target: &next, Installing: true}, next, Wait},
		{"installed but reboot refused or interrupted", Facts{Running: old, Target: &next}, next, Install},
		{"silent during reboot", Facts{Target: &next}, next, Wait},
		{"back but not Ready", Facts{Running: next, Target: &next}, next, Verify},
		{"Ready with workloads still to check", Facts{Running: next, Target: &next}, next, Verify},
		{"workload timeout cleared the target", Facts{Running: next}, next, Current},
		{"file set back a patch after a completed upgrade", Facts{Running: patch}, old, Install},
		{"file set back during install", Facts{Running: old, Target: &patch, Installing: true}, old, Wait},
		{"file set back after install, old version still running", Facts{Running: old, Target: &patch}, old, Reinstall},
		{"file set back after an extension change", Facts{Running: next, Target: &extensions}, next, Reinstall},
		{"manual rollback with a target", Facts{Running: old, Target: &next}, old, Reinstall},
		{"manual rollback after cleanup", Facts{Running: old}, old, Current},
	} {
		t.Run(test.stop, func(t *testing.T) {
			if got := test.facts.Phase(test.want); got != test.phase {
				t.Errorf("got %v, want %v", got, test.phase)
			}
		})
	}
}
