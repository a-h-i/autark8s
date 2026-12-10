// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package update moves a project from the release of autark8s it pins to a newer one.
//
// Run is the entry point. It reads the project's pins (readPins), refuses a project it cannot move,
// and picks the target. When the running CLI (Options.Version) is not the target's, handOff runs the
// target's, once the Verifier has checked its archive's build attestation, and returns its result; a run marked by TargetRunEnv fails instead of
// starting another. versionsBetween lists the versions from the pin to the target: the full
// releases GitHub lists, and the target, which may be a release candidate. Before any file changes, verify
// checks the autark8s-tools archive the update ends on and each version's artifact through the Verifier (Sigstore runs cosign) and the digest of each mirror a
// cluster pins against it; PinStep writes only verified digests. It makes the branch
// deps/autark8s (freeBranch) and takes each version in turn: Snapshots.For gives the version's
// Snapshot, an ordered list of Step values, and Pseudo is the snapshot of a version with none of its
// own; a registered one adds steps after the pin step, such as AddFile for a file the project lacks, SignatureCheck for a block missing from the clusters' OCIRepository and MiseSetting for a key missing from mise.toml's [settings] and ReplaceFile for a file the project still has as an earlier release wrote it. PinStep, the one step of the pseudo snapshot, moves every pin through the keys of its file
// (mise.toml, ansible/requirements.yml, each cluster's main.tf and OCIRepository). RenameHostSetting
// renames a setting in every host file. The version's
// changes become one commit. Run ends by asking to install the dependencies and printing each
// version's release-notes link.
package update
