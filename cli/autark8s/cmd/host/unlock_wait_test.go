// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package host

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

// twoHosts is unlockProject with a passphrase for host-b too, and an ssh that runs cases: prompt or back, then the address.
func twoHosts(t *testing.T, cases string) (root, sshLog string) {
	t.Helper()
	root, sshLog = unlockProject(t)
	write(t, filepath.Join(root, "ansible/inventory/host_vars/host-b.sops.yaml"), "luks_passphrase: ENC[stub]\n", 0o644)
	tooltest.WriteProgram(t, filepath.Join(filepath.Dir(sshLog), "ssh"), `#!/usr/bin/env bash
what=other
[[ "$*" == *ask-password-agent* ]] && what=prompt
[[ "$*" == *'test ! -e /etc/initrd-release' ]] && what=back
[[ "$*" =~ root@([0-9.]+) ]]
echo "$what ${BASH_REMATCH[1]}" >>`+sshLog+`
case "$what ${BASH_REMATCH[1]}" in
`+cases+`
prompt*) printf 'Please enter passphrase: '; read -rs line; echo ;;
back*) exit 0 ;;
*) exit 255 ;;
esac
`)
	unlockWaits.BackWait, unlockWaits.TryWait = time.Second, time.Second
	return root, sshLog
}

func TestUnlockGivesEveryHostItsPassphraseBeforeItWaitsForAny(t *testing.T) {
	root, sshLog := twoHosts(t, "")
	out, err := runHost(t, "--project", root, "host", "unlock", "host-a", "host-b")
	if err != nil {
		t.Fatal(out, err)
	}
	var order []string
	for _, line := range strings.Split(strings.TrimSpace(readFile(t, sshLog)), "\n") {
		if what, _, _ := strings.Cut(line, " "); what != "other" {
			order = append(order, what)
		}
	}
	if got := strings.Join(order, " "); got != "prompt prompt back back" {
		t.Errorf("ssh ran %q", got)
	}
	want := "192.0.2.7: passphrase accepted\n192.0.2.8: passphrase accepted\nwaiting up to 0 minutes for the system of 192.0.2.7, 192.0.2.8 to answer over SSH\n"
	if !strings.Contains(out, want) {
		t.Errorf("no %q in %q", want, out)
	}
	for _, line := range []string{"192.0.2.7: the system answers over SSH\n", "192.0.2.8: the system answers over SSH\n"} {
		if !strings.Contains(out, line) {
			t.Errorf("no %q in %q", line, out)
		}
	}
}

func TestUnlockReportsARefusedPassphraseWithoutWaitingAndNamesTheHostNotWaitedFor(t *testing.T) {
	root, sshLog := twoHosts(t, `"prompt 192.0.2.8") printf 'Please enter passphrase: '; read -rs line; echo; printf 'Please enter passphrase: '; read -rs line ;;`)
	out, err := runHost(t, "--project", root, "host", "unlock", "host-a", "host-b")
	if err == nil || !strings.Contains(err.Error(), "192.0.2.8 asked again: the passphrase was not accepted") {
		t.Errorf("got %v", err)
	}
	if !strings.Contains(out, "192.0.2.7: passphrase accepted\nnot waited for, and still starting: 192.0.2.7\n") {
		t.Errorf("said %q", out)
	}
	if strings.Contains(readFile(t, sshLog), "back") {
		t.Error("a host was waited for")
	}
}

func TestUnlockNamesTheHostThatDoesNotComeBackAndStillReportsTheOther(t *testing.T) {
	root, _ := twoHosts(t, `"back 192.0.2.7") echo "Connection refused" >&2; exit 255 ;;`)
	out, err := runHost(t, "--project", root, "host", "unlock", "host-a", "host-b")
	want := "host-a: 192.0.2.7 accepted its passphrase, but its system did not answer over SSH within 0 minutes: " +
		"see https://autark8s.org/docs/latest/troubleshooting/host-boot-and-unlock/\n  the last try: Connection refused"
	if err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
	if !strings.Contains(out, "192.0.2.8: the system answers over SSH\n") || strings.Contains(out, "192.0.2.7: the system") {
		t.Errorf("said %q", out)
	}
}

func TestUnlockNamesEveryHostThatDoesNotComeBack(t *testing.T) {
	root, _ := twoHosts(t, `back*) exit 255 ;;`)
	_, err := runHost(t, "--project", root, "host", "unlock", "host-a", "host-b")
	if err == nil {
		t.Fatal("two hosts that never answered came back")
	}
	for _, want := range []string{"host-a: 192.0.2.7 accepted its passphrase", "host-b: 192.0.2.8 accepted its passphrase"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error lacks %q: %v", want, err)
		}
	}
}

func TestUnlockOfAHostThatDoesNotAskWaitsForNothing(t *testing.T) {
	root, sshLog := twoHosts(t, `"prompt 192.0.2.7") echo "nothing to answer"; exit 255 ;;`)
	if out, err := runHost(t, "--project", root, "host", "unlock", "host-a"); err == nil || !strings.Contains(err.Error(), "nothing was sent") || strings.Contains(out, "waiting up to") {
		t.Errorf("%q, %v", out, err)
	}
	if strings.Contains(readFile(t, sshLog), "back") {
		t.Error("a host was waited for")
	}
}
