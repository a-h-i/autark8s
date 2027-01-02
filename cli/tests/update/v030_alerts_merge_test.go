// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update

import (
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/update"
)

func TestAProjectUpdatedToV030HasANewProjectsAlertsAndKeepsItsOwn(t *testing.T) {
	t.Parallel()
	const last = "v0.2.6"
	root := newProject(t, last, "a")
	addLGTM(t, root, "a")
	autark8s(t, "--project", root, "cluster", "component", "add", "a", "infra:actions-runner-controller", "--apply")
	autark8s(t, "--project", root, "cluster", "component", "add", "a", "app:arc-runners", "--apply")
	own := map[string]string{
		"kubernetes/a/configs/platform-monitoring/lgtm/hosts/alloy.yaml":                     "        - alert: AdoptersOwnAlert\n          expr: vector(1)\n",
		"kubernetes/a/configs/platform-monitoring/arc-runners/alloy-logs-stopped-patch.yaml": "",
		"kubernetes/a/configs/platform-monitoring/lgtm/mimir.yaml":                           "        - alert: AdoptersOwnAlert\n          expr: vector(1)\n",
	}
	want, old, steps := map[string]string{}, map[string]string{}, []update.Step{}
	for _, step := range update.Registered()["v0.3.0"].Steps {
		m, _ := step.(update.Merge)
		file := strings.ReplaceAll(m.Path, "<cluster>", "a")
		if _, ours := own[file]; ours {
			want[file] = read(t, root, file) + own[file]
			base := m.Bases["v0.1.0"]
			if base == "" {
				base = m.Bases["v0.0.1"]
			}
			old[file] = base + own[file]
			steps = append(steps, step)
		}
	}
	if len(steps) != len(own) {
		t.Fatalf("v0.3.0 merges %d of the %d files whose alerts it changes", len(steps), len(own))
	}
	commitFiles(t, root, old)

	res, err := runUpdate(t, root, update.Options{Releases: releases(last, "v0.3.0"), Snapshots: update.Snapshots{"v0.3.0": {Steps: steps}}, Apply: true})
	if err != nil {
		t.Fatalf("%v\n%s", err, res.out)
	}
	for file, content := range want {
		if got := read(t, root, file); got != content {
			t.Errorf("%s:\n%s\nwant:\n%s", file, got, content)
		}
	}
}
