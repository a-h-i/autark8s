// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update_test

import (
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
