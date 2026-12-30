// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update_test

import (
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/update"
)

func TestASettingJoinsTheSettingsInTheirForm(t *testing.T) {
	t.Parallel()
	step := update.MiseSetting{Key: "added", Value: `["a"]`, Comment: "# why"}
	for name, tc := range map[string]struct{ before, after string }{
		"dotted keys": {
			"min_version = \"1\"\nsettings.jobs = 4 # ours\n\n[env]\nA = \"b\"\n",
			"min_version = \"1\"\nsettings.jobs = 4 # ours\n# why\nsettings.added = [\"a\"]\n\n[env]\nA = \"b\"\n",
		},
		"a header, before a table of its own": {
			"[settings]\njobs = 4\n\n[settings.python]\nuv = true\n",
			"[settings]\njobs = 4\n# why\nadded = [\"a\"]\n\n[settings.python]\nuv = true\n",
		},
		"an inline table": {
			"settings = { jobs = 4 } # ours\n",
			"# why\nsettings = { added = [\"a\"], jobs = 4 } # ours\n",
		},
		"an empty inline table": {"settings = {}\n", "# why\nsettings = { added = [\"a\"] }\n"},
		"an inline table over several lines": {
			"settings = {\n  jobs = 4,\n}\n",
			"# why\nsettings = { added = [\"a\"],\n  jobs = 4,\n}\n",
		},
		"an inline table with the setting": {"settings = { added = [] }\n", "settings = { added = [] }\n"},
	} {
		root := t.TempDir()
		write(t, root, "mise.toml", tc.before)
		if _, err := step.Apply(update.Env{Root: root}); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if got := read(t, root, "mise.toml"); got != tc.after {
			t.Errorf("%s: wrote\n%s\nwant\n%s", name, got, tc.after)
		}
	}
}
