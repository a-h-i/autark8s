// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update_test

import (
	"slices"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/update"
)

func TestAProjectUpdatedToV021HasANewProjectsAgentsFile(t *testing.T) {
	t.Parallel()
	root := newProject(t, "v0.2.0", "a")
	want := read(t, root, "AGENTS.md")
	old := replaceOnce(t, want, "under `autark8s/` in the runtime folder", "under `$XDG_RUNTIME_DIR/autark8s/<cluster>/`")
	commitFiles(t, root, map[string]string{"AGENTS.md": old})

	res, err := runUpdate(t, root, update.Options{Releases: releases("v0.2.0", "v0.2.1"), Snapshots: update.Registered(), Apply: true})
	if err != nil {
		t.Fatalf("%v\n%s", err, res.out)
	}

	if got := read(t, root, "AGENTS.md"); got != want {
		t.Errorf("AGENTS.md:\n%s\nwant:\n%s", got, want)
	}
}

func TestBuildDirDescriptionRewritesOnlyTheStartersOldLine(t *testing.T) {
	t.Parallel()
	root := newProject(t, "v0.2.0", "old", "edited", "commented", "indented", "current")
	mainTF := func(cluster string) string { return "tofu/clusters/" + cluster + "/main.tf" }
	starters := func(cluster string) string {
		return replaceOnce(t, read(t, root, mainTF(cluster)),
			"Folder in memory for config ISOs: build/ in the cluster's runtime folder.",
			"Folder on tmpfs for config ISOs ($XDG_RUNTIME_DIR/autark8s/"+cluster+"/build).")
	}
	want := map[string]string{
		"old":       read(t, root, mainTF("old")),
		"edited":    replaceOnce(t, starters("edited"), "/build).", "/build). Ours."),
		"commented": replaceOnce(t, starters("commented"), "  description = \"Folder", "#   description = \"Folder"),
		"indented":  replaceOnce(t, starters("indented"), "  description = \"Folder", "    description = \"Folder"),
		"current":   read(t, root, mainTF("current")),
	}
	write(t, root, mainTF("old"), starters("old"))
	for _, cluster := range []string{"edited", "commented", "indented"} {
		write(t, root, mainTF(cluster), want[cluster])
	}

	changed, err := update.BuildDirDescription{}.Apply(update.Env{Root: root})
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(changed, []string{mainTF("old")}) {
		t.Errorf("changed %v, want only %s", changed, mainTF("old"))
	}
	for cluster, content := range want {
		if got := read(t, root, mainTF(cluster)); got != content {
			t.Errorf("%s:\n%s\nwant:\n%s", mainTF(cluster), got, content)
		}
	}
}
