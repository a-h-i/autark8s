// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"os/exec"
	"strings"
	"testing"
)

// syncWithDNSLast syncs while the listing of the DNS waits until the Kubernetes CA was read.
func syncWithDNSLast(t *testing.T, dnsFails, caFails bool) (shown string, err error) {
	t.Helper()
	p, fake := everythingProject(t)
	if dnsFails {
		state := fake.Read(t)
		state.Refuse = []string{"records-list infra.example.com"}
		fake.Write(t, state)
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
	read := p.answers + "/ca-read"
	stubTool(t, "sops", "#!/bin/sh\ncase \"$*\" in *'[\"k8s\"][\"crt\"]'*) ;; *) exec '"+sops+"' \"$@\" ;; esac\n"+ca+"\ncode=$?\n: >"+read+"\nexit $code\n")
	// The pause is longer than tool.AwaitCancel, which a read that failed takes before it ends.
	stubTool(t, "autark8s-dns-fake", "#!/bin/sh\nif [ \"$1\" = records-list ]; then\n"+
		"n=0; until [ -e "+read+" ]; do n=$((n+1)); [ $n -lt 1000 ] || { echo 'the CA was not read beside the DNS' >&2; exit 1; }; sleep 0.01; done; sleep 0.3\n"+
		"fi\nexec '"+driver+"' \"$@\"\n")
	var out transcript
	cmd := NewWith("test", nil)
	cmd.SetOut(&stream{to: &out, name: "out"})
	cmd.SetErr(&stream{to: &out, name: "err"})
	cmd.SetIn(noTerminal())
	cmd.SetArgs([]string{"--project", p.root, "cluster", "sync", "ci", "--verbose"})
	err = cmd.ExecuteContext(t.Context())
	return out.text.String(), err
}

func TestTheDNSIsShownFirstAlsoWhereItIsReadLast(t *testing.T) {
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
			out, err := syncWithDNSLast(t, c.dnsFails, c.caFails)
			if (err != nil) != (c.fails != "") || err != nil && !strings.Contains(err.Error(), c.fails) {
				t.Errorf("got %v, want %q", err, c.fails)
			}
			if said := strings.Contains(out, "dns: would "); said != c.says {
				t.Errorf("it says what the DNS needs: %t:\n%s", said, out)
			}
		})
	}
}
