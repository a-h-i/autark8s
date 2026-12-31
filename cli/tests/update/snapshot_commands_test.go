// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/update"
)

func TestEveryCommandTheV020SnapshotWritesIntoAProjectExists(t *testing.T) {
	root := t.TempDir()
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("mise.toml", "[tasks.a]\nrun = \"autark8s admin check:ssh\"\n[tasks.b]\nrun = \"autark8s admin check:age\"\n")
	write("autark8s.yaml", "# `autark8s admin add:ssh` sets it; `autark8s admin add:age` sets it.\n# state: the S3-compatible bucket that holds every cluster's OpenTofu state; `autark8s state set` sets it.\n# `autark8s cluster add:age` sets it.\n")
	write("AGENTS.md", "$(autark8s-kubeconfig <cluster>) $(autark8s-talosconfig <cluster>) `autark8s-tofu <cluster> plan -out=<file>`\n")
	for _, step := range update.Registered()["v0.2.0"].Steps {
		if _, err := step.Apply(update.Env{Root: root}); err != nil {
			t.Fatal(err)
		}
	}
	var commands []string
	for _, name := range []string{"mise.toml", "autark8s.yaml", "AGENTS.md"} {
		raw, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile("autark8s ((?:admin|cluster|state) [a-z]+(?: --[a-z]+)?)").FindAllStringSubmatch(string(raw), -1) {
			commands = append(commands, m[1])
		}
	}
	if len(commands) != 9 {
		t.Fatalf("found %v, want nine commands", commands)
	}
	for _, c := range commands {
		args := strings.Fields(c)
		found, rest, err := cmd.NewWith("test", func(string) release.Verifier { return fakeVerifier{} }).Find(args)
		if err != nil || !found.Runnable() || len(rest) > 1 || (len(rest) == 1 && found.Flags().Lookup(strings.TrimPrefix(rest[0], "--")) == nil) {
			t.Errorf("%q is not a command: %v", c, err)
		}
	}
}
