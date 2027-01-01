// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update

import (
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/update"
)

func TestAProjectUpdatedToV030HasANewProjectsAlertsForAHostThatIsDueAndKeepsItsThreshold(t *testing.T) {
	t.Parallel()
	const last = "v0.2.6"
	file := at(hostRulesFile, "a")
	var merge update.Merge
	for _, step := range update.Registered()["v0.3.0"].Steps {
		if m, ok := step.(update.Merge); ok && strings.ReplaceAll(m.Path, "<cluster>", "a") == file {
			merge = m
		}
	}
	if merge.Path == "" {
		t.Fatal("v0.3.0 does not merge the hosts' alert rules")
	}
	root := newProject(t, last, "a")
	addLGTM(t, root, "a")
	want := replaceOnce(t, read(t, root, file), "< 0.15", "< 0.25")
	commitFiles(t, root, map[string]string{file: replaceOnce(t, merge.Bases["v0.2.1"], "< 0.15", "< 0.25")})

	res, err := runUpdate(t, root, update.Options{Releases: releases(last, "v0.3.0"), Snapshots: update.Snapshots{"v0.3.0": {Steps: []update.Step{merge}}}, Apply: true})

	if err != nil {
		t.Fatalf("%v\n%s", err, res.out)
	}
	if got := read(t, root, file); got != want {
		t.Errorf("%s:\n%s\nwant:\n%s", file, got, want)
	}
}
