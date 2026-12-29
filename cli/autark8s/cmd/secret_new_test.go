// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
)

func TestSecretNewSaysToFillInOnlyWhenAKeyIsLeftAndNothingAboutGeneratedOnes(t *testing.T) {
	if _, err := exec.LookPath("sops"); err != nil {
		t.Skip("sops is not installed")
	}
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, ".sops.yaml"), "creation_rules:\n  - path_regex: tofu/.*\\.sops\\.yaml$\n    age: "+testAgeRecipient(t)+"\n")
	// A failure message must not repeat a value the command printed.
	masked := regexp.MustCompile(`[0-9a-f]{16,}`)
	for name, c := range map[string]struct {
		keys []string
		want string
	}{
		"every key generated": {[]string{"--generate", "password", "--generate", "token"}, "created tofu/x.sops.yaml\n"},
		"a key left": {[]string{"username", "--generate", "password"},
			"created tofu/y.sops.yaml\nfill in its values with: mise exec -- sops edit tofu/y.sops.yaml\n"},
	} {
		t.Run(name, func(t *testing.T) {
			file := c.want[len("created ") : len("created ")+len("tofu/x.sops.yaml")]
			out, err := run(t, append([]string{"--project", root, "secret", "new", file}, c.keys...)...)
			if err != nil {
				t.Fatal(masked.ReplaceAllString(err.Error(), "<masked>"))
			}
			if out != c.want {
				t.Errorf("printed:\n%s", masked.ReplaceAllString(out, "<masked>"))
			}
		})
	}
	if _, err := run(t, "--project", root, "secret", "new", "tofu/none.sops.yaml"); err == nil {
		t.Error("made a file with no key")
	}
}
