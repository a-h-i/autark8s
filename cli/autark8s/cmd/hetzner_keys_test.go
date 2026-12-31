// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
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
			checkLocalKeyRefusal(t, f)
		})
	}
}

func checkLocalKeyRefusal(t *testing.T, f *robotKeyStore) {
	t.Helper()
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
	f.stored = []robotKeyFixture{ada, upper}
	f.keys(true, false, "GET")
	mismatch := other
	mismatch.data = strings.Replace(other.data, "ssh-ed25519", "ssh-rsa", 1)
	f.stored = []robotKeyFixture{mismatch}
	f.keys(true, false, "GET")
	unrelated.name = "fixture-pass"
	f.stored = []robotKeyFixture{unrelated}
	f.keys(false, true, "GET")
	unrelated.name = fmt.Sprintf("label %s", ada.data)
	f.stored = []robotKeyFixture{unrelated}
	f.keys(false, true, "GET")
}

func TestHetznerKeysEquivalentSSHEncodings(t *testing.T) {
	original := makeRobotKey(t, "ada", "ecdsa", 256)
	variant := original
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	last := len(strings.TrimRight(original.data, "=")) - 1
	if last == len(original.data)-1 {
		t.Fatal("expected padded ECDSA data")
	}
	next := strings.IndexByte(alphabet, original.data[last]) + 1
	variant.data = original.data[:last] + string(alphabet[next]) + original.data[last+1:]
	for name, pair := range map[string][2]robotKeyFixture{"original first": {original, variant}, "variant first": {variant, original}} {
		t.Run(name, func(t *testing.T) {
			f := keyProject(t, pair[0])
			input := pair[1].data + " fixture-comment"
			if _, err := f.command(noTerminal(), false, "admin", "add", "ada", "--ssh", input); err != nil {
				t.Errorf("same owner: %v", err)
			}
			if _, err := f.command(noTerminal(), false, "admin", "add", "bea", "--ssh", input); err == nil || !strings.Contains(err.Error(), "ada") {
				t.Errorf("duplicate owner: %v", err)
			}
		})
	}
	t.Run("stored duplicate", func(t *testing.T) {
		ben := makeRobotKey(t, "ben", "ed25519", 256)
		f := keyProject(t, original, ben)
		writeFile(t, "autark8s.yaml", strings.Replace(projectFile(t, f.root), ben.data, variant.data, 1))
		if out, err := run(t, "admin", "check", "--ssh"); err == nil || !strings.Contains(out, "ben") {
			t.Fatalf("duplicate missing: %s %v", out, err)
		}
		checkLocalKeyRefusal(t, f)
	})
}

type keyCreateReply struct {
	*robotKeyStore
	status int
	calls  []string
}

func (f *keyCreateReply) RoundTrip(req *http.Request) (*http.Response, error) {
	f.calls = append(f.calls, req.Method+" "+req.URL.Path)
	if req.Method == "GET" {
		return f.robotKeyStore.RoundTrip(req)
	}
	body := strings.Replace(f.admins[0].row(), f.admins[0].fp, strings.ToUpper(f.admins[0].fp), 1)
	if f.status == 500 {
		body = `{"error":{"code":"KEY_CREATE_FAILED","message":"raw-sentinel","status":500}}`
	}
	header := http.Header{}
	if f.status == 302 {
		header.Set("Location", "/redirect")
	}
	return &http.Response{StatusCode: f.status, Header: header, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
}

func TestHetznerKeysCreationStatus(t *testing.T) {
	ada := makeRobotKey(t, "ada", "ed25519", 256)
	ben := makeRobotKey(t, "ben", "ed25519", 256)
	for _, status := range []int{500, 302, 200, 201} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			f := keyProject(t, ada, ben)
			if status == 201 {
				f.stored = []robotKeyFixture{ben}
			}
			reply := &keyCreateReply{robotKeyStore: f, status: status}
			http.DefaultTransport = reply
			out := f.runKeys(true, status == 201)
			if got := strings.Join(reply.calls, ", "); got != "GET /key, POST /key" {
				t.Fatalf("requests: %s", got)
			}
			if status == 201 {
				keyReport(t, out, "Added: ada")
				return
			}
			keyReport(t, out, "Uncertain: ada", "Unattempted: ben", fmt.Sprint(status))
			if status == 500 {
				keyReport(t, out, "KEY_CREATE_FAILED")
			}
		})
	}
}

func TestHetznerKeysHidesTheAccountInAKeysName(t *testing.T) {
	for _, name := range []string{"key of fixture-user", "fixture-pass", base64.StdEncoding.EncodeToString([]byte("fixture-user:fixture-pass"))} {
		f := keyProject(t, makeRobotKey(t, "ada", "ed25519", 256))
		other := makeRobotKey(t, "other", "ed25519", 256)
		other.name = name
		f.stored = append(f.admins, other)
		if out := f.keys(false, true, "GET"); !strings.Contains(out, `Robot-only: "[redacted]" `+other.fp) {
			t.Errorf("the name %q is not hidden: %s", name, out)
		}
	}
}
