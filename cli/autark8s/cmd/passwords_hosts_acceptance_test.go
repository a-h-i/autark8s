// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"io"
	"path/filepath"
	"testing"
)

// The acceptance tests of scenario 3 of
// design/plans/observability-from-the-project/iterations/4-passwords-scenarios.md: when the hosts' password is made, and
// that the ingest accepts it. That the play takes the stand-in and then the password is in
// mise-tasks/tests/manage-hosts/alloy-password-acceptance, on a container.
// Whoever builds the iteration does not change this file.

// stubPlaybook puts an ansible-playbook on PATH that notes, for each run, whether it is a dry run and whether the project
// has the hosts' password file by then.
func stubPlaybook(t *testing.T) (runs string) {
	t.Helper()
	runs = filepath.Join(t.TempDir(), "runs")
	stubTool(t, "ansible-playbook", `#!/bin/sh
kind=real
case " $* " in *" --check "*) kind=dry ;; esac
password=without
[ ! -e "$AUTARK8S_PROJECT/`+hostsPasswordFile+`" ] || password=with
echo "$kind $password" >>`+runs+`
`)
	return runs
}

// Scenario 3: the hosts get their password from the command that sets them up, after the yes and before the hosts change.
func TestPasswordsAcceptanceTheHostsGetTheirPassword(t *testing.T) {
	project := newPasswordProject(t, "mon")
	project.hasReceiver(t, map[string]string{strangersUser: strangersPassword})
	for _, verb := range []string{"configure", "install"} {
		for how, c := range map[string]struct {
			in   func() io.Reader
			args []string
			runs []string
		}{
			"a yes":   {saysYes, nil, []string{"dry without", "real with"}},
			"--apply": {noTerminal, []string{"--apply"}, []string{"real with"}},
		} {
			t.Run(verb+", "+how, func(t *testing.T) {
				p := project.copied(t)
				runs := stubPlaybook(t)
				out, err := p.says(t, c.in(), append([]string{"host", verb, "host-1"}, c.args...)...)
				if err != nil {
					t.Fatal(out)
				}
				got := playbookRuns(t, runs)
				if len(got) != len(c.runs) {
					t.Fatalf("the playbook ran %q, want %q", got, c.runs)
				}
				for i := range got {
					if got[i] != c.runs[i] {
						t.Errorf("the playbook ran %q, want %q", got, c.runs)
					}
				}
				if len(c.runs) > 1 {
					wouldWrite(t, out, hostsPasswordFile, ingestList)
				}
				password := p.hostsPassword(t)
				isMade(t, "the hosts", password, out)
				p.accepts(t, map[string]string{strangersUser: strangersPassword, "hosts": password})

				p.keepsSecrets(t, func() { p.must(t, "host", "configure", "host-1", "--apply") })
			})
		}
	}

	t.Run("host add", func(t *testing.T) {
		p := project.copied(t)
		add := func(name, address string) string {
			return p.must(t, "host", "add", name, "--address", address, "--region", "fsn1.hetzner", "--cpus", "4", "--memory-mib", "65536")
		}
		out := add("host-2", "198.51.100.12")
		password := p.hostsPassword(t)
		isMade(t, "the hosts", password, out)
		p.accepts(t, map[string]string{strangersUser: strangersPassword, "hosts": password})
		add("host-3", "198.51.100.13")
		if p.hostsPassword(t) != password {
			t.Error("a second host changed the hosts' password")
		}
	})
}
