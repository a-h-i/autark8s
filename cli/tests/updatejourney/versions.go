// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// versions.go chooses the versions the journey passes and finds the scripts of each.

package main

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/release"
)

// route is the versions the journey passes.
type route struct {
	// Oldest is the version the project starts at, Latest the newest published one, and Next the one in progress.
	Oldest, Latest, Next string
	// Published are the full releases, in order.
	Published []string
	// Unreleased are the versions above Latest that update knows, Next among them, in order.
	Unreleased []string
}

// newRoute reads the oldest supported version from the file in folder, and finds the others from the published releases, the
// versions that have notes, and those update has a snapshot for. A version with notes and scripts that is not published is in progress.
func newRoute(folder string, published []string, hasNotes func(tag string) bool, snapshots []string) (route, error) {
	raw, err := os.ReadFile(filepath.Join(folder, "oldest-supported"))
	if err != nil {
		return route{}, err
	}
	r := route{Oldest: strings.TrimSpace(string(raw))}
	for _, tag := range published {
		if _, _, err := release.ParseTag(tag); err != nil {
			return route{}, err
		}
		r.Published = append(r.Published, tag)
		if hasNotes(tag) && (r.Latest == "" || compareTags(tag, r.Latest) > 0) {
			r.Latest = tag
		}
	}
	slices.SortFunc(r.Published, compareTags)
	if !slices.Contains(r.Published, r.Oldest) {
		return route{}, fmt.Errorf("oldest-supported names %q, which is not a published release", r.Oldest)
	}
	if r.Latest == "" || compareTags(r.Oldest, r.Latest) >= 0 {
		return route{}, fmt.Errorf("no release after %s has notes in docs/releases", r.Oldest)
	}
	folders, err := filepath.Glob(filepath.Join(folder, "v*"))
	if err != nil {
		return route{}, err
	}
	inProgress := slices.Clone(snapshots)
	for _, dir := range folders {
		if tag := filepath.Base(dir); hasNotes(tag) {
			inProgress = append(inProgress, tag)
		}
	}
	for _, tag := range inProgress {
		if compareTags(tag, r.Latest) > 0 && !slices.Contains(r.Unreleased, tag) {
			r.Unreleased = append(r.Unreleased, tag)
		}
	}
	if len(r.Unreleased) == 0 {
		nums, _, err := release.ParseTag(r.Latest)
		if err != nil {
			return route{}, err
		}
		r.Unreleased = []string{fmt.Sprintf("v%d.%d.%d", nums[0], nums[1], nums[2]+1)}
	}
	slices.SortFunc(r.Unreleased, compareTags)
	r.Next = r.Unreleased[len(r.Unreleased)-1]
	return r, nil
}

// compareTags orders two full releases.
func compareTags(a, b string) int {
	x, _, _ := release.ParseTag(a)
	y, _, _ := release.ParseTag(b)
	return slices.Compare(x[:], y[:])
}

// makeScript is the script that makes a project of the version: the newest at or below it.
func makeScript(folder, tag string) (string, error) {
	entries, err := os.ReadDir(filepath.Join(folder, "make"))
	if err != nil {
		return "", err
	}
	best := ""
	for _, e := range entries {
		if _, _, err := release.ParseTag(e.Name()); err != nil {
			return "", fmt.Errorf("make/%s is not named for a version", e.Name())
		}
		if compareTags(e.Name(), tag) <= 0 && (best == "" || compareTags(e.Name(), best) > 0) {
			best = e.Name()
		}
	}
	if best == "" {
		return "", fmt.Errorf("no script in make/ makes a project of %s", tag)
	}
	return filepath.Join(folder, "make", best), nil
}

// unreleasedFolder holds the scripts of the version in progress until scripts/prepare-release names it.
const unreleasedFolder = "unreleased"

// manualSteps returns each version's scripts in the order of their names, those of unreleasedFolder last under Next. A folder for a
// version that is neither published nor in progress is an error, and so is a file no one can execute.
func manualSteps(folder string, r route) (map[string][]string, error) {
	folders, err := filepath.Glob(filepath.Join(folder, "v*"))
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(folder, unreleasedFolder)); err == nil {
		folders = append(folders, filepath.Join(folder, unreleasedFolder))
	}
	steps := map[string][]string{}
	for _, dir := range folders {
		tag := filepath.Base(dir)
		if tag == unreleasedFolder {
			tag = r.Next
		}
		if !slices.Contains(r.Published, tag) && !slices.Contains(r.Unreleased, tag) {
			return nil, fmt.Errorf("%s is for a version that is neither released nor in progress (%s)", rel(folder, dir), strings.Join(r.Unreleased, ", "))
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			path := filepath.Join(dir, e.Name())
			info, err := os.Stat(path)
			if err != nil {
				return nil, err
			}
			if info.IsDir() || info.Mode()&0o111 == 0 {
				return nil, fmt.Errorf("%s is not an executable file", rel(folder, path))
			}
			steps[tag] = append(steps[tag], path)
		}
	}
	return steps, nil
}

// between returns the scripts of the versions after from, up to and including to, in order. A later version's script takes the place
// of an earlier one of the same name, since an adopter runs the command of the version they arrive at.
func between(steps map[string][]string, from, to string) []string {
	tags := make([]string, 0, len(steps))
	for tag := range steps {
		if compareTags(tag, from) > 0 && compareTags(tag, to) <= 0 {
			tags = append(tags, tag)
		}
	}
	slices.SortFunc(tags, compareTags)
	var out []string
	for _, tag := range tags {
		for _, script := range steps[tag] {
			sameName := func(s string) bool { return filepath.Base(s) == filepath.Base(script) }
			if i := slices.IndexFunc(out, sameName); i >= 0 {
				out[i] = script
				continue
			}
			out = append(out, script)
		}
	}
	return out
}

// rel is path below the parent of folder's parent, as a person at the repository's root writes it.
func rel(folder, path string) string {
	short, err := filepath.Rel(filepath.Dir(filepath.Dir(folder)), path)
	return cmp.Or(map[bool]string{true: short}[err == nil], path)
}
