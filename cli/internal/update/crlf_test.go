// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update_test

import (
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/update"
)

func toCRLF(text string) string { return strings.ReplaceAll(text, "\n", "\r\n") }

func TestAStepChangesAFileWithCRLFAsItDoesOneWithLF(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		file, text, want string
		step             update.Step
	}{
		"a comment": {
			"a.yaml", "# one\nx: 1\n", "# one\n# two\nx: 1\n",
			update.AddComment{Path: "a.yaml", After: "# one", Comment: "# two"},
		},
		"a text over two lines": {
			"a.yaml", "# old\nx: 1\n", "# new\n# more\nx: 1\n",
			update.RenameText{Path: "a.yaml", Pairs: [][2]string{{"# old\nx", "# new\n# more\nx"}}},
		},
		"a setting": {
			"mise.toml", "[settings]\njobs = 4\n", "[settings]\njobs = 4\n# c\nk = true\n",
			update.MiseSetting{Key: "k", Value: "true", Comment: "# c"},
		},
		"a merge": {
			"values.yaml", "# The values.\n# Two.\nreplicas: 2\nport: 80\nimage: busybox:1.36\n", "# The values.\n# Two.\nreplicas: 2\nport: 80\nimage: busybox:1.37\n",
			valuesMerge("values.yaml"),
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, text := range []string{c.text, toCRLF(c.text)} {
				root := t.TempDir()
				write(t, root, c.file, text)
				changed, err := c.step.Apply(update.Env{Root: root, From: pinned, Version: "v0.0.3", Out: io.Discard})
				if err != nil || !slices.Equal(changed, []string{c.file}) {
					t.Errorf("from %q: changed %v, %v", text, changed, err)
				}
				if got := read(t, root, c.file); got != c.want {
					t.Errorf("from %q:\n%q\nwant:\n%q", text, got, c.want)
				}
			}
		})
	}
}

func TestAMergeThatChangesNothingLeavesTheFileAndItsLineEnds(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"# mine\n" + valuesTheirs, toCRLF("# mine\n" + valuesTheirs)} {
		root := t.TempDir()
		write(t, root, "values.yaml", text)
		changed, err := valuesMerge("values.yaml").Apply(update.Env{Root: root, From: pinned, Version: "v0.0.3", Out: io.Discard})
		if err != nil || len(changed) != 0 {
			t.Errorf("from %q: changed %v, %v", text, changed, err)
		}
		if got := read(t, root, "values.yaml"); got != text {
			t.Errorf("from %q: %q", text, got)
		}
	}
}
