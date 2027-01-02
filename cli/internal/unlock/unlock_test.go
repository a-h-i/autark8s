// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package unlock

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

const passphrase = "fake pass phrase-123"

// sshStub plays the initramfs: SSH_MODE says how the prompt goes, SSH_AFTER whether a volume still asks afterwards.
// It records the prompt connection's arguments in $ARGS, the later check's in $ARGS.after, and what was typed in $SENT.
const sshStub = `#!/usr/bin/env bash
if [[ "$*" == *initrd-release* && "$*" != *ask-password* ]]; then
	[[ ${SSH_MODE:-ok} == late || ${SSH_MODE:-ok} == silent ]] && exit 0
	exit 255
fi
if [[ "$*" == *initrd-release* ]]; then
	printf '%s\n' "$@" > "$ARGS.after"
	[[ ${SSH_AFTER:-gone} == pending ]] || exit 255
	echo "Message=Please enter passphrase for disk luks-old:"; exit 0
fi
printf '%s\n' "$@" > "$ARGS"
if [[ -p "$ARGS.proxy" ]]; then
	trap '' HUP
	exec 3<>"$ARGS.proxy"
	read -rt 5 -u 3 >/dev/null &
	exec 3>&-
	trap - HUP
fi
case ${SSH_MODE:-ok} in
	ok) printf 'Please enter passphrase for disk root (luks-1): '; read -rs line; printf '%s' "$line" > "$SENT"; echo ;;
	again) printf 'Please enter passphrase for disk root: '; read -rs line; printf '%s' "$line" > "$SENT"
		printf '\nPlease enter passphrase for disk root: '; read -rs line ;;
	broken) printf 'Please enter passphrase for disk root: '; read -rs line; exit 3 ;;
	stuck) printf 'Please enter passphrase for disk root: '; read -rs line; exec sleep 20 ;;
	none | silent) echo "nothing to answer" ;;
	late) if [[ -e $SENT.asked ]]; then
		printf 'Please enter passphrase for disk root (luks-1): '; read -rs line; printf '%s' "$line" > "$SENT"; echo
		else
		: > "$SENT.asked"; echo "nothing to answer"
		fi ;;
	refused) echo "ssh: connect to host 192.0.2.7 port 22: Connection refused"; exit 255 ;;
	unknown) echo "No ED25519 host key is known for 192.0.2.7 and you have requested strict checking."; echo "Host key verification failed."; exit 255 ;;
esac
`

type stub struct{ args, sent string }

// stubs puts the stand-in ssh on PATH, in mode and after.
func stubs(t *testing.T, mode, after string) stub {
	t.Helper()
	bin := t.TempDir()
	s := stub{args: filepath.Join(bin, "args"), sent: filepath.Join(bin, "sent")}
	tooltest.WriteProgram(t, filepath.Join(bin, "ssh"), sshStub)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("ARGS", s.args)
	t.Setenv("SENT", s.sent)
	t.Setenv("SSH_MODE", mode)
	t.Setenv("SSH_AFTER", after)
	return s
}

func unlock(t *testing.T, options ...string) (string, error) {
	t.Helper()
	var errOut bytes.Buffer
	u := Unlocker{Env: os.Environ(), SSHOptions: options, Err: &errOut, PromptWait: 5 * time.Second, Quiet: 100 * time.Millisecond, AfterWait: 5 * time.Second, AskWait: time.Second}
	err := u.Host(context.Background(), "192.0.2.7", []byte(passphrase+"\n"))
	if err != nil {
		errOut.WriteString(err.Error())
	}
	if strings.Contains(errOut.String(), "phrase-123") {
		t.Errorf("the passphrase is in the output: %q", errOut.String())
	}
	return errOut.String(), err
}

func read(path string) string {
	raw, _ := os.ReadFile(path)
	return string(raw)
}

func TestHostTypesThePassphraseAtThePromptOfTheAddress(t *testing.T) {
	for _, mode := range []string{"ok", "late"} {
		t.Run(mode, func(t *testing.T) {
			s := stubs(t, mode, "gone")
			out, err := unlock(t)
			if err != nil {
				t.Fatal(err)
			}
			if said := strings.Contains(out, "192.0.2.7 does not ask for its passphrase yet"); said != (mode == "late") {
				t.Errorf("said %q", out)
			}
			if got := read(s.sent); got != passphrase {
				t.Errorf("sent %q", got)
			}
			if args := read(s.args); !strings.Contains(args, "root@192.0.2.7\n") || strings.Contains(args, "phrase-123") {
				t.Errorf("arguments %q", args)
			}
		})
	}
}

func TestHostFailsWhenThePassphraseIsNotAccepted(t *testing.T) {
	stubs(t, "again", "gone")
	if out, err := unlock(t); err == nil || !strings.Contains(out, "not accepted") {
		t.Errorf("got %v", err)
	}
}

func TestHostReturnsWhileAProxyStillHoldsTheTerminal(t *testing.T) {
	for _, c := range []struct{ mode, want, output string }{
		{"again", "192.0.2.7 asked again: the passphrase was not accepted", ""},
		{"refused", "192.0.2.7 asked for no passphrase: nothing was sent", "ssh: connect to host 192.0.2.7 port 22: Connection refused"},
	} {
		t.Run(c.mode, func(t *testing.T) {
			s := stubs(t, c.mode, "gone")
			fifo := s.args + ".proxy"
			if err := syscall.Mkfifo(fifo, 0o600); err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			u := Unlocker{Env: os.Environ(), Err: &out, PromptWait: time.Second, Quiet: 10 * time.Millisecond, AfterWait: time.Second}
			start := time.Now()
			err := u.Host(t.Context(), "192.0.2.7", []byte(passphrase))
			if took := time.Since(start); took > u.PromptWait+2*time.Second {
				t.Errorf("Host took %s with a prompt wait of %s", took, u.PromptWait)
			}
			if err == nil || err.Error() != c.want || strings.TrimSpace(out.String()) != c.output {
				t.Errorf("got %v and %q, want %s and %q", err, out.String(), c.want, c.output)
			}
			// Only the proxy has the FIFO open once ssh exits.
			proxy, err := os.OpenFile(fifo, os.O_WRONLY|syscall.O_NONBLOCK, 0)
			if err != nil {
				t.Fatalf("the proxy was gone when Host returned: %v", err)
			}
			proxy.WriteString("\n")
			proxy.Close()
		})
	}
}

func TestHostFailsWhenTheConnectionDoesNotEndWellAfterThePassphrase(t *testing.T) {
	for mode, says := range map[string]string{
		"broken": "ssh to 192.0.2.7 ended with exit code 3 after the passphrase",
		"stuck":  "192.0.2.7 did not finish within 1s of the passphrase",
	} {
		t.Run(mode, func(t *testing.T) {
			stubs(t, mode, "gone")
			u := Unlocker{Env: os.Environ(), Err: &bytes.Buffer{}, PromptWait: 5 * time.Second, Quiet: 10 * time.Millisecond, AfterWait: time.Second}
			if err := u.Host(context.Background(), "192.0.2.7", []byte(passphrase)); err == nil || err.Error() != says {
				t.Errorf("got %v, want %s", err, says)
			}
		})
	}
}

func TestHostFailsWhenTheInitramfsStillAsksAndNamesTheVolume(t *testing.T) {
	stubs(t, "ok", "pending")
	if out, err := unlock(t); err == nil || !strings.Contains(out, "still asking") || !strings.Contains(out, "disk luks-old") {
		t.Errorf("got %v", err)
	}
}

func TestHostSendsNothingToAHostThatDoesNotAsk(t *testing.T) {
	for _, c := range []struct{ mode, says string }{
		{"none", "nothing to answer"},
		{"silent", "nothing to answer"},
		{"refused", "Connection refused"},
		{"unknown", "Host key verification failed"},
	} {
		t.Run(c.mode, func(t *testing.T) {
			s := stubs(t, c.mode, "gone")
			out, err := unlock(t)
			if err == nil || !strings.Contains(out, "nothing was sent") || !strings.Contains(out, c.says) {
				t.Errorf("got %q", out)
			}
			if _, err := os.Stat(s.sent); err == nil {
				t.Error("something was sent")
			}
		})
	}
}

func TestBothConnectionsCheckTheHostsKeyAheadOfTheOptionsGiven(t *testing.T) {
	s := stubs(t, "ok", "gone")
	if _, err := unlock(t, "-p", "2222", "-o", "StrictHostKeyChecking=no"); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{s.args, s.args + ".after"} {
		args := strings.ReplaceAll(read(f), "\n", " ")
		if i, j := strings.Index(args, "-o StrictHostKeyChecking=yes -o BatchMode=yes"), strings.Index(args, "-p 2222 -o StrictHostKeyChecking=no root@192.0.2.7 "); i < 0 || j < i {
			t.Errorf("arguments %q", args)
		}
	}
}

func TestBothConnectionsTurnSharingOffAheadOfEveryOtherOption(t *testing.T) {
	s := stubs(t, "ok", "gone")
	if _, err := unlock(t, "-o", "ControlMaster=auto", "-o", "ProxyJump=bastion"); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{s.args, s.args + ".after"} {
		args := strings.ReplaceAll(read(f), "\n", " ")
		if !strings.HasPrefix(args, "-o ControlMaster=no -o ControlPath=none ") || !strings.Contains(args, " -o ControlMaster=auto -o ProxyJump=bastion root@192.0.2.7 ") {
			t.Errorf("arguments %q", args)
		}
	}
}

func TestHostSendsNothingForAnEmptyPassphrase(t *testing.T) {
	s := stubs(t, "ok", "gone")
	u := Unlocker{Env: os.Environ(), Err: &bytes.Buffer{}}
	if err := u.Host(context.Background(), "192.0.2.7", []byte(" \n\n")); err == nil || !strings.Contains(err.Error(), "is empty") {
		t.Errorf("got %v", err)
	}
	if _, err := os.Stat(s.args); err == nil {
		t.Error("ssh ran")
	}
}
