// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package update moves a project from the release of autark8s it pins to a newer one.
//
// Run is the entry point. It reads the project's pins (readPins), refuses a project it cannot move,
// and picks the target; versionsBetween lists the versions from the pin to the target: the full
// releases GitHub lists, and the target, which may be a release candidate. It makes the branch
// deps/autark8s (freeBranch) and takes each version in turn: Snapshots.For gives the version's
// Snapshot, an ordered list of Step values, and Pseudo is the snapshot of a version with none of its
// own. PinStep, the one step of the pseudo snapshot, moves every pin through the keys of its file
// (mise.toml, ansible/requirements.yml, each cluster's main.tf and OCIRepository). RenameHostSetting
// renames a setting in every host file. The version's
// changes become one commit. Run ends by asking to install the dependencies and printing each
// version's release-notes link.
package update
