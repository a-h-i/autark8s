// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// snapshot.go holds the snapshot registry and the step interface a snapshot is made of; PinStep is
// the step every snapshot starts with.

package update

import (
	_ "embed"
	"io"
)

// Runner runs a command in dir, showing its output.
type Runner func(dir, name string, args ...string) error

// Env is what a step works with.
type Env struct {
	// Root is the project's folder.
	Root string
	// Version is the release the snapshot reaches.
	Version string
	Digests Digests
	Run     Runner
	// Out is where a step reports what it left for the person; it may be nil.
	Out io.Writer
}

// Step is one change a snapshot makes to the project's files. It returns the files it changed, relative to Root.
type Step interface {
	Apply(env Env) ([]string, error)
}

// Snapshot is what it takes to reach a version: its steps, in order, and whether the version ends an update.
type Snapshot struct {
	Steps []Step
	// DeployAlone marks a version that must be deployed on its own: Run commits it and ends there, even
	// when the target is later, and the rest is a later run.
	DeployAlone bool
}

// Snapshots holds the snapshot of each version that has its own; every other version gets the pseudo snapshot.
type Snapshots map[string]Snapshot

// signatureCheckRelease is the release whose update writes the signature check into the clusters made before it.
const signatureCheckRelease = "v0.0.4"

// registered is the CLI's own registry. A version is added here, in the release that makes it.
var registered = Snapshots{
	signatureCheckRelease: {Steps: []Step{PinStep{}, SignatureCheck{}, releaseAgeExcludes, RenameHostSetting{From: "lock_memory", To: "preallocate_memory"}, alertmanagerSidecar}},
	"v0.0.3":              {Steps: []Step{PinStep{}, AddFile{Path: ".gitleaks.toml", Content: gitleaksV003}}},
}

// releaseAgeExcludes exempts the release's own tools from mise's minimum release age, as v0.0.4's init writes it.
var releaseAgeExcludes = MiseSetting{
	Key:     "minimum_release_age_excludes",
	Value:   `["autark8s", "autark8s-tools"]`,
	Comment: "# A new release of autark8s installs without mise's minimum release age; `autark8s update` verifies its attestation itself.",
}

// alertmanagerSidecar moves the lgtm component's alertmanager-patch.yaml, as v0.0.3 wrote it, to the one that renders the tenants' configs in a sidecar.
var alertmanagerSidecar = ReplaceFile{
	Glob:   "kubernetes/*/apps/lgtm/alertmanager-patch.yaml",
	Old:    alertmanagerPatchV003,
	New:    alertmanagerPatchV004,
	Edited: "replace it with the same file of the reference project (examples/reference/kubernetes/observability/apps/lgtm/alertmanager-patch.yaml) and apply your changes to it again.",
}

//go:embed snapshots/v0.0.4/alertmanager-patch.before.yaml
var alertmanagerPatchV003 string

//go:embed snapshots/v0.0.4/alertmanager-patch.after.yaml
var alertmanagerPatchV004 string

// gitleaksV003 is .gitleaks.toml as v0.0.3 ships it.
//
//go:embed snapshots/v0.0.3/gitleaks.toml
var gitleaksV003 string

// For returns the version's snapshot.
func (s Snapshots) For(version string) Snapshot {
	if snap, ok := s[version]; ok {
		return snap
	}
	return Pseudo()
}

// versions lists the versions that have a snapshot.
func (s Snapshots) versions() []string {
	out := make([]string, 0, len(s))
	for v := range s {
		out = append(out, v)
	}
	return out
}

// Pseudo is the snapshot that only moves the pins.
func Pseudo() Snapshot { return Snapshot{Steps: []Step{PinStep{}}} }

// PinStep moves every pin of the project to the snapshot's version.
type PinStep struct{}

// Apply edits each pin through the keys of its file, then locks the tools when mise.toml changed.
func (PinStep) Apply(env Env) ([]string, error) {
	pins, err := readPins(env.Root)
	if err != nil {
		return nil, err
	}
	changed, err := pins.apply(env.Version, env.Digests)
	if err != nil {
		return nil, err
	}
	for _, f := range changed {
		if f == miseFile {
			if err := env.Run(env.Root, "mise", "lock"); err != nil {
				return changed, err
			}
			return append(changed, lockFile), nil
		}
	}
	return changed, nil
}

// lockFile is the file mise lock writes.
const lockFile = "mise.lock"

// Registered returns the CLI's own snapshots.
func Registered() Snapshots { return registered }
