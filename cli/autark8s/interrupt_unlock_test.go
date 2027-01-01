// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"path/filepath"
	"testing"
)

func TestAnInterruptWhileAHostIsWaitedForSaysThatItIsStillStarting(t *testing.T) {
	t.Parallel()
	root, reached := project(t), filepath.Join(t.TempDir(), "reached")
	cmd, _ := command(t, root, map[string]string{
		"sops": "printf secret",
		"ssh":  `case "$*" in *--query) printf 'Passphrase: '; read -r _ ;; *'test ! -e /etc/initrd-release') : >"$REACHED"; exec sleep 60 ;; *) exit 255 ;; esac`,
	}, "host", "unlock", "a")
	cmd.Env = append(cmd.Env, "REACHED="+reached)
	run := start(t, cmd)
	run.await(t, reached)
	run.ctrlC(t)
	run.ends(t, "waiting up to 10 minutes for the system of 192.0.2.8 to answer over SSH\n"+
		"autark8s: interrupted while waiting for 192.0.2.8: the passphrase was accepted, and the system is still starting\n")
	if got := run.stdout.String(); got != "192.0.2.8: passphrase accepted\n" {
		t.Errorf("stdout %q", got)
	}
}
