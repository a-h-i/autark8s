// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
)

// The acceptance tests of scenario 4, and of what `observability set` and `unset` say in scenarios 2 and 5, of a
// host's Alloy, whose behaviour design/observability/observability.md describes under "What runs on a host".
// Whoever builds the iteration does not change this file.

const hostsPasswordFile = "ansible/inventory/group_vars/hosts.sops.yaml"

// hostsPassword is a hosts' file with the password, which no key here decrypts.
const hostsPassword = "alloy_ingest_password: ENC[AES256_GCM,data:fake,type:str]\nsops: {}\n"

// sendingProject is a project with the host a, which has a passphrase, and an ingest outside the project.
func sendingProject(t *testing.T) (root, runs string) {
	t.Helper()
	root, runs = hostProject(t, "a")
	writeFile(t, filepath.Join(root, "ansible/inventory/host_vars/a.sops.yaml"), "luks_passphrase: ENC[old]\n")
	if out, err := runIn(t, noTerminal(), "--project", root, "observability", "set", "--url", ingestOutside, "--apply"); err != nil {
		t.Fatalf("observability set: %v\n%s", err, out)
	}
	return root, runs
}

// Scenario 4: an ingest without the password stops what would set a host up, before anything happens.
func TestHostIngestAcceptanceAnIngestWithoutThePassword(t *testing.T) {
	for state, file := range map[string]string{
		"no file":                  "",
		"a file without the key":   "other: ENC[AES256_GCM,data:fake,type:str]\nsops: {}\n",
		"a file with the password": hostsPassword,
	} {
		for verb, needsPassword := range map[string]bool{"install": true, "configure": true, "update": false, "reboot": false, "wipe": false} {
			for how, c := range map[string]struct {
				in   io.Reader
				args []string
			}{
				"in a terminal": {interact.AsTerminal(strings.NewReader("y\n")), nil},
				"with --apply":  {noTerminal(), []string{"--apply"}},
			} {
				t.Run(state+", host "+verb+" "+how, func(t *testing.T) {
					root, runs := sendingProject(t)
					if file != "" {
						writeFile(t, filepath.Join(root, hostsPasswordFile), file)
					}
					sops := filepath.Join(t.TempDir(), "sops")
					stubTool(t, "sops", "#!/bin/sh\necho \"$*\" >>"+sops+"\ncat >/dev/null\n")
					before := projectTree(t, root)
					out, err := runIn(t, c.in, append([]string{"--project", root, "host", verb, "a"}, c.args...)...)
					ran := playbookRuns(t, runs)
					if !needsPassword || file == hostsPassword {
						if err != nil || len(ran) == 0 {
							t.Fatalf("did not run: %v\n%s", err, out)
						}
						return
					}
					if err == nil {
						t.Fatalf("was not refused, and ran %q", ran)
					}
					names(t, out+err.Error(), regexp.QuoteMeta(hostsPasswordFile), "alloy_ingest_password", "autark8s secret new|sops (edit|set)")
					if len(ran) != 0 {
						t.Errorf("ran %q before the refusal", ran)
					}
					if raw, _ := os.ReadFile(sops); regexp.MustCompile(`\b(set|encrypt)\b`).Match(raw) {
						t.Errorf("made or replaced a passphrase before the refusal: sops %s", raw)
					}
					after := projectTree(t, root)
					for path, content := range after {
						if before[path] != content {
							t.Errorf("wrote %s", path)
						}
					}
				})
			}
		}
	}
}

// Scenario 2: stating an ingest names the password only while the project has none.
func TestHostIngestAcceptanceSetNamesThePasswordToMake(t *testing.T) {
	root, _ := hostProject(t, "a")
	set := []string{"--project", root, "observability", "set", "--url", ingestOutside, "--apply"}
	out, err := runIn(t, noTerminal(), set...)
	if err != nil {
		t.Fatal(err)
	}
	names(t, out, regexp.QuoteMeta(hostsPasswordFile), "host configure")

	writeFile(t, filepath.Join(root, hostsPasswordFile), hostsPassword)
	set[len(set)-2] = "https://other.example.net"
	if out, err = runIn(t, noTerminal(), set...); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "secret new "+hostsPasswordFile) {
		t.Errorf("asks for a password the project has:\n%s", out)
	}
}

// Scenario 5: dropping the ingest names the command that stops the hosts, and leaves the password.
func TestHostIngestAcceptanceUnsetNamesTheHostsToConfigure(t *testing.T) {
	root, _ := sendingProject(t)
	path := filepath.Join(root, hostsPasswordFile)
	writeFile(t, path, hostsPassword)
	out, err := runIn(t, interact.AsTerminal(strings.NewReader("y\n")), "--project", root, "observability", "unset")
	if err != nil {
		t.Fatal(err)
	}
	names(t, out, "autark8s host configure")
	if raw, err := os.ReadFile(path); err != nil || string(raw) != hostsPassword {
		t.Errorf("the password is not as it was: %v", err)
	}
}
