// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Command update runs this source's `autark8s update` on a project of v0.2.3, to the newest version it has steps for, as if that
// version were released. It asks nothing of the network. Usage: update <project> [--continue]
package main

import (
	"cmp"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/a-h-i/autark8s/cli/internal/buildinfo"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/update"
)

// from is the project's release; pinsOnly is a version after it, for a source with no steps for a later one.
const from, pinsOnly = "v0.2.3", "v0.2.4"

// releases answers for the project's release and the versions after it, each with digests of its own.
type releases []string

func (r releases) List() ([]release.Release, error) {
	var out []release.Release
	for _, tag := range r {
		out = append(out, release.Release{Tag: tag})
	}
	return out, nil
}

func (releases) Digest(artifact, tag string, _ bool) (string, error) {
	return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(artifact+"@"+tag))), nil
}

func (r releases) Artifact(artifact, version string) (string, error) {
	return r.Digest(artifact, version, false)
}

func (releases) CLI(version string, _ func(string) error) error {
	return fmt.Errorf("update asks for the CLI of %s, and it is that CLI", version)
}

func (releases) Tools(string) error { return nil }

func compare(a, b string) int {
	x, _, errX := release.ParseTag(a)
	y, _, errY := release.ParseTag(b)
	if err := errors.Join(errX, errY); err != nil {
		panic(err)
	}
	return cmp.Or(cmp.Compare(x[0], y[0]), cmp.Compare(x[1], y[1]), cmp.Compare(x[2], y[2]))
}

func main() {
	known := releases{from}
	for tag := range update.Registered() {
		if compare(tag, from) > 0 {
			known = append(known, tag)
		}
	}
	if len(known) == 1 {
		known = append(known, pinsOnly)
	}
	slices.SortFunc(known, compare)
	to := known[len(known)-1]
	run := update.Run
	if slices.Contains(os.Args[2:], "--continue") {
		run = update.Continue
	}
	err := run(update.Options{
		Root: os.Args[1], To: to, Build: buildinfo.Parse(to), Out: os.Stdout,
		Releases: known, Digests: known, Verify: known, Snapshots: update.Registered(),
		Confirm: func(string) (bool, error) { return false, nil },
		Handoff: func(string, []string, string, ...string) error {
			return errors.New("update hands off to another CLI, and it is the version in progress")
		},
		// The commands update runs in the project lock and install its tools, which takes the network: a lock stands in.
		Run: func(dir, _ string, args ...string) error {
			if len(args) == 0 || args[0] != "lock" {
				return nil
			}
			return os.WriteFile(filepath.Join(dir, "mise.lock"), []byte("# A stand-in for the lock.\n"), 0o644)
		},
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "update:", err)
		os.Exit(1)
	}
}
