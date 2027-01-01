// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package unlock

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

// backStub plays a host after its unlock: BACK_MODE says how it answers, and each try's arguments go to $TRIES.
const backStub = `#!/usr/bin/env bash
[[ "$*" == *"test ! -e /etc/initrd-release" ]] || exit 99
echo "$@" >>"$TRIES"
first=false
[[ $(wc -l <"$TRIES") == 1 ]] && first=true
case $BACK_MODE in
	up) ;;
	late) $first && { echo "ssh: connect to host 192.0.2.7 port 22: Connection refused" >&2; exit 255; } ;;
	hangs) $first && exec sleep 30 ;;
	proxy) sleep 30 & ;;
	refused) echo "ssh: connect to host 192.0.2.7 port 22: Connection refused" >&2; exit 255 ;;
	verbose) printf '%s\r\n' "debug1: Executing proxy command: exec nc -P FAKE_TOKEN" "debug1: Connecting" "Permission denied (publickey)." "" >&2; exit 255 ;;
	initramfs) exit 1 ;;
	silent) exec sleep 30 ;;
esac
exit 0
`

// back runs Back against a stand-in ssh in mode, and returns the file of its tries.
func back(t *testing.T, ctx context.Context, mode string, wait time.Duration, options ...string) (string, error) {
	t.Helper()
	bin := t.TempDir()
	tries := filepath.Join(bin, "tries")
	tooltest.WriteProgram(t, filepath.Join(bin, "ssh"), backStub)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("TRIES", tries)
	t.Setenv("BACK_MODE", mode)
	u := Unlocker{Env: os.Environ(), SSHOptions: options, BackWait: wait, TryWait: time.Second}
	return tries, u.Back(ctx, "192.0.2.7")
}

func TestBackEndsOnceTheInstalledSystemAnswers(t *testing.T) {
	for mode, want := range map[string]int{"up": 1, "late": 2, "hangs": 2, "proxy": 1} {
		t.Run(mode, func(t *testing.T) {
			started := time.Now()
			tries, err := back(t, context.Background(), mode, 20*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Count(read(tries), "\n"); got != want {
				t.Errorf("%d tries, want %d", got, want)
			}
			if took := time.Since(started); took > 10*time.Second {
				t.Errorf("took %s", took)
			}
		})
	}
}

func TestBackGivesUpAfterItsWaitAndSaysWhatTheLastTryEndedOn(t *testing.T) {
	if Defaults.BackWait != 10*time.Minute {
		t.Errorf("a host gets %s to come back, want 10 minutes", Defaults.BackWait)
	}
	for mode, last := range map[string]string{
		"refused":   "ssh: connect to host 192.0.2.7 port 22: Connection refused",
		"initramfs": "the initramfs still answers",
		"verbose":   "Permission denied (publickey).",
		"silent":    "signal: killed",
	} {
		t.Run(mode, func(t *testing.T) {
			_, err := back(t, context.Background(), mode, 500*time.Millisecond)
			want := "192.0.2.7 accepted its passphrase, but its system did not answer over SSH within 0 minutes: " +
				"see https://autark8s.org/docs/latest/troubleshooting/host-boot-and-unlock/\n  the last try: " + last
			if err == nil || err.Error() != want {
				t.Errorf("got %v, want %s", err, want)
			}
		})
	}
}

func TestBackStopsWhenItIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(300*time.Millisecond, cancel)
	started := time.Now()
	if _, err := back(t, ctx, "silent", time.Minute); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
	if took := time.Since(started); took > 10*time.Second {
		t.Errorf("took %s", took)
	}
}

func TestBackReachesTheHostWithTheOptionsGivenAndChecksItsKey(t *testing.T) {
	tries, err := back(t, context.Background(), "up", time.Minute, "-p", "2222", "-o", "StrictHostKeyChecking=no")
	if err != nil {
		t.Fatal(err)
	}
	want := "-o ControlMaster=no -o ControlPath=none -o StrictHostKeyChecking=yes -o BatchMode=yes -o ConnectTimeout=5 " +
		"-p 2222 -o StrictHostKeyChecking=no root@192.0.2.7 test ! -e /etc/initrd-release\n"
	if got := read(tries); got != want {
		t.Errorf("arguments %q, want %q", got, want)
	}
}
