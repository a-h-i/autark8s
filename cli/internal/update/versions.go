// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// versions.go chooses the versions an update takes, from the pin to the target, out of the listed releases.

package update

import (
	"fmt"
	"sort"

	"github.com/a-h-i/autark8s/cli/internal/release"
)

// versionsBetween returns the versions an update from current to target takes, in order: the full
// releases listed between them, then target. A snapshot's version that is in that range and not listed
// is an error naming it and the two listed releases it falls between.
func versionsBetween(current, target version, listed []release.Release, snapshots []string) ([]string, error) {
	var full []version
	byTag := map[string]bool{}
	for _, r := range listed {
		v, err := parseVersion(r.Tag)
		if r.Draft || err != nil {
			continue
		}
		byTag[v.tag] = true
		if !r.Prerelease && v.full() {
			full = append(full, v)
		}
	}
	sort.Slice(full, func(i, j int) bool { return full[i].compare(full[j]) < 0 })
	for _, tag := range snapshots {
		v, err := parseVersion(tag)
		if err != nil || byTag[tag] || v.compare(current) <= 0 || v.compare(target) > 0 {
			continue
		}
		return nil, missingRelease(v, full)
	}
	var out []string
	for _, v := range full {
		if v.compare(current) > 0 && v.compare(target) < 0 {
			out = append(out, v.tag)
		}
	}
	return append(out, target.tag), nil
}

// withoutOlderLinesPatches drops from steps each release of a minor line older than target's whose commit is
// on its line's release branch and not on main: a fix lands on main first, so target's line already holds it.
func withoutOlderLinesPatches(steps []string, target version, releases release.Releases) ([]string, error) {
	var out []string
	for _, tag := range steps {
		v, err := parseVersion(tag)
		if err != nil {
			return nil, err
		}
		if releaseBranch(v) != releaseBranch(target) {
			branch, _, err := releases.Branch(tag)
			if err != nil {
				return nil, err
			}
			if branch != "main" {
				continue
			}
		}
		out = append(out, tag)
	}
	return out, nil
}

// missingRelease is the error for a snapshot's version that GitHub does not list; it names the two full
// releases the version falls between.
func missingRelease(missing version, full []version) error {
	below, above := "no earlier release", "no later release"
	for _, v := range full {
		if v.compare(missing) < 0 {
			below = v.tag
		} else if above == "no later release" {
			above = v.tag
		}
	}
	return fmt.Errorf("%s is not listed on GitHub any more; it falls between %s and %s", missing.tag, below, above)
}

// newestFull returns the newest full release listed.
func newestFull(listed []release.Release) (version, bool) {
	var best version
	found := false
	for _, r := range listed {
		v, err := parseVersion(r.Tag)
		if r.Draft || r.Prerelease || err != nil || !v.full() {
			continue
		}
		if !found || v.compare(best) > 0 {
			best, found = v, true
		}
	}
	return best, found
}

// listed says whether the release is among the listed ones.
func listed(releases []release.Release, tag string) bool {
	for _, r := range releases {
		if r.Tag == tag && !r.Draft {
			return true
		}
	}
	return false
}

// releaseBranch is the branch of the version's minor line.
func releaseBranch(v version) string {
	branch, _ := release.LineBranch(v.tag)
	return branch
}
