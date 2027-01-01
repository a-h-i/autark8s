// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"os/exec"
	"strings"
	"testing"
)

// readingInTurn has the sync's reads of the DNS and of the Kubernetes CA overlap, and the one named first end before the other.
func readingInTurn(t *testing.T, first string, dnsFails, caFails bool) (shown string, err error) {
	t.Helper()
	p, fake := everythingProject(t)
	if dnsFails {
		state := fake.Read(t)
		state.Refuse = []string{"records-list infra.example.com"}
		fake.Write(t, state)
	}
	// turn runs a command when it is its turn, and says that it ended. A read that never overlaps the other fails after 10 seconds.
	// The pause is longer than tool.AwaitCancel, which a read that failed takes before it ends.
	turn := func(read, other, command string) string {
		wait := ""
		if first == other {
			wait = "n=0; until [ -e " + p.answers + "/" + other + "-ended ]; do n=$((n+1)); [ $n -lt 1000 ] || { echo 'the other read never ran' >&2; exit 1; }; sleep 0.01; done; sleep 0.3\n"
		}
		return wait + command + "\ncode=$?\n: >" + p.answers + "/" + read + "-ended\nexit $code\n"
	}
	sops, unfound := exec.LookPath("sops")
	if unfound != nil {
		t.Fatal(unfound)
	}
	driver, unfound := exec.LookPath("autark8s-dns-fake")
	if unfound != nil {
		t.Fatal(unfound)
	}
	ca := "'" + sops + "' \"$@\""
	if caFails {
		ca = "(echo 'no key opens it' >&2; exit 1)"
	}
	stubTool(t, "sops", "#!/bin/sh\ncase \"$*\" in *'[\"k8s\"][\"crt\"]'*) ;; *) exec '"+sops+"' \"$@\" ;; esac\n"+turn("ca", "dns", ca))
	stubTool(t, "autark8s-dns-fake", "#!/bin/sh\n[ \"$1\" = records-list ] || exec '"+driver+"' \"$@\"\n"+turn("dns", "ca", "'"+driver+"' \"$@\""))
	var out transcript
	cmd := NewWith("test", nil)
	cmd.SetOut(&stream{to: &out, name: "out"})
	cmd.SetErr(&stream{to: &out, name: "err"})
	cmd.SetIn(noTerminal())
	cmd.SetArgs([]string{"--project", p.root, "cluster", "sync", "ci", "--verbose"})
	err = cmd.ExecuteContext(t.Context())
	return out.text.String(), err
}

func TestWhatASyncSaysDoesNotDependOnWhichReadEndsFirst(t *testing.T) {
	const dnsRefused, caRefused = "the fake refuses to list infra.example.com", "no key opens it"
	for name, c := range map[string]struct {
		dnsFails, caFails bool
		fails             string
		// says is whether the sync gets to say what the DNS needs.
		says bool
	}{
		"both are read":       {false, false, "", true},
		"the DNS is not read": {true, false, dnsRefused, false},
		"the CA is not read":  {false, true, caRefused, true},
		"neither of them is":  {true, true, dnsRefused, false},
	} {
		t.Run(name, func(t *testing.T) {
			var shown, failed [2]string
			for i, first := range []string{"dns", "ca"} {
				out, err := readingInTurn(t, first, c.dnsFails, c.caFails)
				shown[i] = out
				if err != nil {
					failed[i] = err.Error()
				}
				if (err != nil) != (c.fails != "") || !strings.Contains(failed[i], c.fails) {
					t.Errorf("with %s first: got %v, want %q", first, err, c.fails)
				}
				if said := strings.Contains(out, "dns: would "); said != c.says {
					t.Errorf("with %s first, it says what the DNS needs: %t:\n%s", first, said, out)
				}
			}
			if shown[0] != shown[1] || failed[0] != failed[1] {
				t.Errorf("with the DNS first:\n%s%s\nwith the CA first:\n%s%s", shown[0], failed[0], shown[1], failed[1])
			}
		})
	}
}
