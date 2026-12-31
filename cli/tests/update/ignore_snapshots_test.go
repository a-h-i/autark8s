// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update

import (
	"slices"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/update"
)

func TestAnUpdatedGitignoreIsANewProjects(t *testing.T) {
	t.Parallel()
	root := newProject(t, "v0.3.0", "a")
	want := read(t, root, ".gitignore")
	for name, was := range map[string]string{"LF": read(t, "../../internal/update/testdata", "gitignore-v0.2.5"), "CRLF": toCRLF(read(t, "../../internal/update/testdata", "gitignore-v0.2.5"))} {
		write(t, root, ".gitignore", was)
		changed, err := update.IgnoreSnapshots{}.Apply(update.Env{Root: root})
		if err != nil || !slices.Equal(changed, []string{".gitignore"}) {
			t.Errorf("%s: changed %v, %v", name, changed, err)
		}
		if got := read(t, root, ".gitignore"); got != want {
			t.Errorf("%s:\n%s\nwant:\n%s", name, got, want)
		}
	}
}
