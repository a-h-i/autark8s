// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package host

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

// pinned gives the project a mise.toml and puts on PATH a mise that runs script.
func pinned(t *testing.T, root, script string) {
	t.Helper()
	write(t, filepath.Join(root, "mise.toml"), "", 0o644)
	bin := t.TempDir()
	tooltest.WriteProgram(t, filepath.Join(bin, "mise"), "#!/bin/sh\n"+script+"\n")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestUnlockDecryptsWithTheSopsTheProjectPins(t *testing.T) {
	root, _ := unlockProject(t)
	tools, typed := t.TempDir(), filepath.Join(t.TempDir(), "typed")
	tooltest.WriteProgram(t, filepath.Join(tools, "sops"), "#!/bin/sh\necho 'the pinned one'\n")
	ssh := t.TempDir()
	tooltest.WriteProgram(t, filepath.Join(ssh, "ssh"), "#!/usr/bin/env bash\n[[ \"$*\" == *'test ! -e /etc/initrd-release'* ]] && exit 0\n[[ \"$*\" == *ask-password-agent* ]] || exit 255\nprintf 'Please enter passphrase: '; read -rs line; printf '%s' \"$line\" >"+typed+"; echo\n")
	t.Setenv("PATH", ssh+string(os.PathListSeparator)+os.Getenv("PATH"))
	pinned(t, root, `echo '{"PATH":"`+tools+`:'"$PATH"'"}'`)
	if out, err := runHost(t, "--project", root, "host", "unlock", "host-a"); err != nil {
		t.Fatal(out, err)
	}
	if got, _ := os.ReadFile(typed); string(got) != "the pinned one" {
		t.Errorf("typed %q", got)
	}
}

func TestACommandStopsWithMisesErrorAndRunsNoTool(t *testing.T) {
	for _, args := range [][]string{{"unlock", "host-a"}, {"passphrase", "host-a"}} {
		t.Run(args[0], func(t *testing.T) {
			root, sshLog := unlockProject(t)
			ran := filepath.Join(t.TempDir(), "ran")
			tools := t.TempDir()
			tooltest.WriteProgram(t, filepath.Join(tools, "sops"), "#!/bin/sh\ntouch "+ran+"\necho secret\n")
			t.Setenv("PATH", tools+string(os.PathListSeparator)+os.Getenv("PATH"))
			pinned(t, root, "echo 'mise.toml is not trusted' >&2; exit 1")
			_, err := runHost(t, append([]string{"--project", root, "host"}, args...)...)
			if err == nil || !strings.Contains(err.Error(), "mise.toml is not trusted") {
				t.Errorf("got %v", err)
			}
			for _, log := range []string{ran, sshLog} {
				if _, err := os.Stat(log); err == nil {
					t.Errorf("a tool ran: %s", log)
				}
			}
		})
	}
}

func TestInstallWithABadNameReplacesNoPassphrase(t *testing.T) {
	root, _ := unlockProject(t)
	write(t, filepath.Join(root, "topology/hosts/1u-server.yaml"), "name: 1u-server\naddress: 192.0.2.9\n", 0o644)
	ran := filepath.Join(t.TempDir(), "ran")
	tools := t.TempDir()
	for _, name := range []string{"sops", "ansible-playbook"} {
		tooltest.WriteProgram(t, filepath.Join(tools, name), "#!/bin/sh\ntouch "+ran+"\n")
	}
	t.Setenv("PATH", tools+string(os.PathListSeparator)+os.Getenv("PATH"))
	_, err := runHost(t, "--project", root, "host", "install", "host-a", "1u-server", "--apply")
	if err == nil || !strings.Contains(err.Error(), `"1u-server" is not a host's name`) {
		t.Errorf("got %v", err)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("a tool ran")
	}
}
