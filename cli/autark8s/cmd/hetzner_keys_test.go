// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHetznerKeysBeforeCredentials(t *testing.T) {
	ada := makeRobotKey(t, "ada", "ed25519", 256)
	ben := makeRobotKey(t, "ben", "ed25519", 256)
	weak := makeRobotKey(t, "ben", "rsa", 1024)
	path := filepath.Join(t.TempDir(), "fixture.pub")
	writeFile(t, path, ben.data)
	for name, bad := range map[string]string{
		"none": "", "duplicate": ada.data, "comment": ben.data + " fixture-comment", "path": path,
		"type": "invalid-sentinel AAAA", "invalid": "ssh-ed25519 invalid-sentinel", "weak": weak.data,
		"disguised": strings.Replace(weak.data, "ssh-rsa", "ssh-ed25519", 1),
		"reverse":   strings.Replace(ben.data, "ssh-ed25519", "ssh-rsa", 1), "yaml": "[invalid-sentinel",
	} {
		t.Run(name, func(t *testing.T) {
			var f *robotKeyStore
			if bad == "" {
				f = keyProject(t)
			} else {
				f = keyProject(t, ada, ben)
				writeFile(t, "autark8s.yaml", strings.Replace(projectFile(t, f.root), ben.data, bad, 1))
			}
			log := filepath.Join(t.TempDir(), "calls")
			writeFile(t, log, "")
			t.Setenv("SOPS_RECORD", log)
			stubTool(t, "sops", "#!/bin/sh\necho called >> \"$SOPS_RECORD\"\nexit 1\n")
			for _, apply := range []bool{false, true} {
				out := f.keys(apply, false)
				if raw, err := os.ReadFile(log); err != nil || len(raw) > 0 {
					t.Fatalf("SOPS ran or log unreadable: %v", err)
				}
				t.Logf("apply=%t refused before SOPS, SSH or Robot: %s", apply, out)
			}
		})
	}
}

func TestHetznerKeysInventory(t *testing.T) {
	ada := makeRobotKey(t, "ada", "ed25519", 256)
	other := makeRobotKey(t, "other", "ed25519", 256)
	f := keyProject(t, ada)
	upper := ada
	upper.fp = strings.ToUpper(ada.fp)
	unrelated := other
	unrelated.data = "ssh-future " + base64.StdEncoding.EncodeToString([]byte("\x00\x00\x00\x0assh-futureopaque"))
	unrelated.name = "Off site\nteam"
	f.stored = []robotKeyFixture{upper, unrelated}
	out := f.keys(true, true, "GET")
	if !strings.Contains(out, `Off site\nteam`) || !strings.Contains(out, other.fp) {
		t.Fatalf("unsafe or missing label: %s", out)
	}
	for _, bad := range []robotKeyFixture{
		{name: "other", data: other.data, fp: ada.fp},
		{name: "other", data: ada.data, fp: other.fp},
		{name: "other", data: other.data, fp: "invalid"},
	} {
		f.stored = []robotKeyFixture{bad}
		f.keys(true, false, "GET")
	}
	unrelated.name = "fixture-pass"
	f.stored = []robotKeyFixture{unrelated}
	f.keys(false, true, "GET")
	unrelated.name = fmt.Sprintf("label %s", ada.data)
	f.stored = []robotKeyFixture{unrelated}
	f.keys(false, true, "GET")
}
