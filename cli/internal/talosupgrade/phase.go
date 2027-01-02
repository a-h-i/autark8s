// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package talosupgrade plans and runs one node's image change.
package talosupgrade

// Image names a Talos release with its Image Factory schematic.
type Image struct {
	Version, Schematic string
}

// Facts describe a node whose target was read successfully. A nil target means no annotation.
type Facts struct {
	Running    Image
	Target     *Image
	Installing bool
}

// Phase is the next action on a node.
type Phase int

const (
	Unavailable Phase = iota
	Wait
	Verify
	Install
	Reinstall
	Current
)

// Phase decides what remains after a fresh read of the node.
func (f Facts) Phase(want Image) Phase {
	switch {
	case f.Running.Version == "" || f.Installing:
		if f.Target != nil {
			return Wait
		}
		return Unavailable
	case f.Target != nil && *f.Target != want:
		// Even a matching running image can have a different image selected for the next boot.
		return Reinstall
	case f.Running != want:
		return Install
	case f.Target != nil:
		return Verify
	default:
		return Current
	}
}
