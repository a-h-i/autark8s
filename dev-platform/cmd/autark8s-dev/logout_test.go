// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// fakeLoginctl puts a loginctl on PATH that shows a session and a user, each property asked for by a flag of its own;
// one given as "" cannot be shown.
func fakeLoginctl(t *testing.T, session, user string) {
	t.Helper()
	dir := t.TempDir()
	script := fmt.Sprintf(`#!/bin/sh
case $1 in show-session) shown='%s' ;; show-user) shown='%s' ;; esac
[ -n "$shown" ] || exit 1
echo "$shown" | while read -r line; do
	for flag in "$@"; do
		[ "$flag" = "--property=${line%%%%=*}" ] && echo "$line"
	done
done
exit 0
`, session, user)
	if err := os.WriteFile(filepath.Join(dir, "loginctl"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
}

func TestAStartedServerSaysWhenALogoutStopsIt(t *testing.T) {
	const (
		remote, local = "Name=ada\nRemote=yes", "Name=ada\nRemote=no"
		off, on       = "Name=ada\nLinger=no", "Name=ada\nLinger=yes"
		line          = "Your servers stop at your last logout; `loginctl enable-linger ada` keeps them running.\n"
	)
	for name, c := range map[string]struct{ session, user, says string }{
		"remote, lingering off":        {remote, off, line},
		"remote, lingering on":         {remote, on, ""},
		"remote, lingering unreadable": {remote, "", ""},
		"local, lingering off":         {local, off, ""},
		"local, lingering on":          {local, on, ""},
		"local, lingering unreadable":  {local, "", ""},
		"no session, lingering off":    {"", off, ""},
	} {
		t.Run(name, func(t *testing.T) {
			fakeEngine(t, withInventory(answer(web)))
			fakeLoginctl(t, c.session, c.user)
			if status, stdout, stderr := cli("server", "start", "srv-7f3a"); status != 0 || stdout == "" || stderr != c.says {
				t.Fatalf("exit %d, printed %q and %q, not %q", status, stdout, stderr, c.says)
			}
		})
	}
	t.Run("a create", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		fakeEngine(t, answer(web))
		fakeLoginctl(t, remote, off)
		dir := t.TempDir()
		key, description := filepath.Join(dir, "key.pub"), filepath.Join(dir, "server.json")
		for file, content := range map[string]string{key: "ssh-ed25519 AAAA me@example\n", description: "{}"} {
			if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		status, _, stderr := cli("server", "create", "--no-wait", "--namespace", "dev", "--image", "/i.img",
			"--description", description, "--address", "198.51.100.10", "--ssh-key", key)
		if status != 0 || stderr != line {
			t.Fatalf("exit %d, %q", status, stderr)
		}
	})
	t.Run("no loginctl", func(t *testing.T) {
		fakeEngine(t, withInventory(answer(web)))
		t.Setenv("PATH", t.TempDir())
		if status, _, stderr := cli("server", "start", "srv-7f3a"); status != 0 || stderr != "" {
			t.Fatalf("exit %d, %q", status, stderr)
		}
	})
	t.Run("commands that start none", func(t *testing.T) {
		fakeEngine(t, withInventory(answer(web)))
		fakeLoginctl(t, remote, off)
		for _, command := range []string{"stop", "reset", "show", "rm"} {
			if _, _, stderr := cli("server", command, "srv-7f3a"); stderr != "" {
				t.Errorf("server %s printed %q", command, stderr)
			}
		}
	})
	t.Run("a start that failed", func(t *testing.T) {
		fakeEngine(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusConflict) })
		fakeLoginctl(t, remote, off)
		if status, _, stderr := cli("server", "start", "srv-7f3a"); status != 1 || stderr == "" || stderr == line {
			t.Fatalf("exit %d, %q", status, stderr)
		}
	})
}
