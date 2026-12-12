// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// module_digest.go holds the step that pins the modules on ghcr.io by digest instead of by tag.

package update

// ModuleDigest pins each module source on ModuleArtifact by tag to the version's verified digest instead. A
// source on a mirror keeps its tag, and one by digest is left as it is.
type ModuleDigest struct{}

// Apply rewrites each such source through the HCL and returns the files it changed.
func (ModuleDigest) Apply(env Env) ([]string, error) {
	pins, err := readPins(env.Root)
	if err != nil {
		return nil, err
	}
	byTag := &pinSet{root: pins.root, files: pins.files}
	for _, p := range pins.pins {
		if p.toDigest != nil {
			p.render = p.toDigest
			byTag.add(p)
		}
	}
	return byTag.apply(env.Version, env.Digests)
}
