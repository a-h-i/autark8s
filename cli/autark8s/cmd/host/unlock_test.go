// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package host

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

// unlockProject is a project with host-a, which has a passphrase file, and host-b, which has none, and on PATH an
// ssh whose prompt takes any passphrase and a sops that prints one.
func unlockProject(t *testing.T) (root, sshLog string) {
	t.Helper()
	root = t.TempDir()
	for path, text := range map[string]string{
		"autark8s.yaml":                                "{}\n",
		"topology/hosts/host-a.yaml":                   "name: host-a\naddress: 192.0.2.7\n",
		"topology/hosts/host-b.yaml":                   "name: host-b\naddress: 192.0.2.8\n",
		"ansible/inventory/host_vars/host-a.sops.yaml": "luks_passphrase: ENC[stub]\n",
	} {
		write(t, filepath.Join(root, path), text, 0o644)
	}
	bin := t.TempDir()
	tooltest.WriteProgram(t, filepath.Join(bin, "ssh"), "#!/usr/bin/env bash\n{ printf '<%s>' \"$@\"; echo; } >>"+filepath.Join(bin, "ssh.log")+"\n[[ \"$*\" == *'test ! -e /etc/initrd-release'* ]] && exit 0\n[[ \"$*\" == *ask-password-agent* ]] || exit 255\nprintf 'Please enter passphrase: '; read -rs line; echo\n")
	tooltest.WriteProgram(t, filepath.Join(bin, "sops"), "#!/bin/sh\necho 'fake pass phrase-123'\n")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	waits := unlockWaits
	t.Cleanup(func() { unlockWaits = waits })
	unlockWaits.Settle, unlockWaits.Quiet, unlockWaits.AskWait = 0, 10*time.Millisecond, 0
	unlockWaits.BackWait, unlockWaits.TryWait = time.Second, time.Second
	return root, filepath.Join(bin, "ssh.log")
}

func write(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}

func runHost(t *testing.T, args ...string) (string, error) {
	t.Helper()
	root := &cobra.Command{Use: "autark8s", SilenceUsage: true, SilenceErrors: true}
	flags.AddProject(root)
	root.AddCommand(Command())
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetIn(strings.NewReader(""))
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), err
}

func TestUnlockUnlocksEachHostAtItsAddress(t *testing.T) {
	root, _ := unlockProject(t)
	write(t, filepath.Join(root, "topology/hosts/host-c.yaml"), "name: host-c\naddress: 192.0.2.9\n", 0o644)
	write(t, filepath.Join(root, "ansible/inventory/host_vars/host-c.sops.yaml"), "luks_passphrase: ENC[stub]\n", 0o644)
	out, err := runHost(t, "--project", root, "host", "unlock", "host-a", "host-c")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"192.0.2.7: passphrase accepted\n", "192.0.2.9: passphrase accepted\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in %q", want, out)
		}
	}
	if strings.Contains(out, "phrase-123") {
		t.Error("the passphrase is in the output")
	}
}

func TestUnlockGivesSSHTheOptionsAfterTheDashes(t *testing.T) {
	root, sshLog := unlockProject(t)
	if out, err := runHost(t, "--project", root, "host", "unlock", "host-a", "--", "-J", "jump.example.com"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	raw, err := os.ReadFile(sshLog)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if !strings.Contains(line, "<-J><jump.example.com><root@192.0.2.7>") {
			t.Errorf("ssh ran without the options: %s", line)
		}
	}
}

func TestUnlockRefusesAHostWithoutAFileOrAPassphraseBeforeConnecting(t *testing.T) {
	root, sshLog := unlockProject(t)
	for host, want := range map[string]string{"host-z": "no host file for host-z", "host-b": "no passphrase for host-b"} {
		if _, err := runHost(t, "--project", root, "host", "unlock", "host-a", host); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v", host, err)
		}
	}
	if _, err := os.Stat(sshLog); err == nil {
		t.Error("ssh ran")
	}
}

func TestUnlockRefusesAnAddressThatIsNotIPv4BeforeConnecting(t *testing.T) {
	root, sshLog := unlockProject(t)
	write(t, filepath.Join(root, "topology/hosts/host-a.yaml"), "name: host-a\naddress: host-a.example.com\n", 0o644)
	if _, err := runHost(t, "--project", root, "host", "unlock", "host-a"); err == nil || err.Error() != "topology/hosts/host-a.yaml:\n  - at '/address': invalid ipv4 format" {
		t.Errorf("got %v", err)
	}
	if _, err := os.Stat(sshLog); err == nil {
		t.Error("ssh ran")
	}
}

func TestUnlockOfARefusedPassphrasePointsAtTheOneAnInstallReplaced(t *testing.T) {
	root, _ := unlockProject(t)
	bin := t.TempDir()
	tooltest.WriteProgram(t, filepath.Join(bin, "ssh"), "#!/usr/bin/env bash\nprintf 'Please enter passphrase: '; read -rs line; echo\nprintf 'Please enter passphrase: '; read -rs line\n")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	_, err := runHost(t, "--project", root, "host", "unlock", "host-a")
	if err == nil {
		t.Fatal("a refused passphrase unlocked the host")
	}
	for _, want := range []string{"not accepted", "an install may have replaced the passphrase", "from the project's root", "git show <commit>:./ansible/inventory/host_vars/host-a.sops.yaml | sops decrypt"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error lacks %q: %v", want, err)
		}
	}
}

func TestPassphrasePrintsTheHostsPassphrase(t *testing.T) {
	root, _ := unlockProject(t)
	out, err := runHost(t, "--project", root, "host", "passphrase", "host-a")
	if err != nil || !strings.Contains(out, "fake pass phrase-123") {
		t.Errorf("got %q, %v", out, err)
	}
	for host, want := range map[string]string{"host-z": "no host file for host-z", "host-b": "ansible/inventory/host_vars/host-b.sops.yaml"} {
		if out, err := runHost(t, "--project", root, "host", "passphrase", host); err == nil || !strings.Contains(err.Error(), want) || out != "" {
			t.Errorf("%s: got %q, %v", host, out, err)
		}
	}
}

func TestUnlockNeedsNoPasswordForTheIngest(t *testing.T) {
	root, _ := unlockProject(t)
	write(t, filepath.Join(root, "autark8s.yaml"), "observability: {ingest: {url: https://telemetry.example.net}}\n", 0o644)
	out, err := runHost(t, "--project", root, "host", "unlock", "host-a")
	if err != nil || !strings.Contains(out, "192.0.2.7: passphrase accepted\n") {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestUnlockWarnsOfAFaultItDoesNotUse(t *testing.T) {
	root, _ := unlockProject(t)
	out, err := runHost(t, "--project", root, "host", "unlock", "host-a")
	if err != nil || strings.Count(out, "warning:") != 1 || !strings.Contains(out, fmt.Sprintf(hostFileWarning, "host-a.yaml, topology/hosts/host-b")) {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestUnlockRefusesAnAddressOfACopiedHostFileBeforeSSHAndSops(t *testing.T) {
	root, sshLog := unlockProject(t)
	sopsLog := filepath.Join(filepath.Dir(sshLog), "sops.log")
	tooltest.WriteProgram(t, filepath.Join(filepath.Dir(sshLog), "sops"), "#!/bin/sh\ntouch "+sopsLog+"\n")
	write(t, filepath.Join(root, "topology/hosts/host-b.yaml"), readFile(t, filepath.Join(root, "topology/hosts/host-a.yaml")), 0o644)
	_, err := runHost(t, "--project", root, "host", "unlock", "host-a")
	if err == nil || !strings.Contains(err.Error(), "topology/hosts/host-b.yaml: address 192.0.2.7 is also that of the host host-a") {
		t.Errorf("got %v", err)
	}
	for _, log := range []string{sshLog, sopsLog} {
		if _, err := os.Stat(log); !os.IsNotExist(err) {
			t.Errorf("%s: %v", filepath.Base(log), err)
		}
	}
}
