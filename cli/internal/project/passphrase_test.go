// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/internal/secrets"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

// stubSOPS puts first on PATH a sops that writes a stand-in for an encrypted file and records its arguments; it
// returns the file the arguments go to, one per line.
func stubSOPS(t *testing.T) string {
	t.Helper()
	bin := t.TempDir()
	args := filepath.Join(bin, "args")
	stub := "#!/bin/sh\nprintf '%s\\n' \"$@\" >>" + args + "\ncat >/dev/null\n" +
		"[ \"$3\" = encrypt ] && printf 'luks_passphrase: ENC[stub]\\nsops:\\n    mac: stub\\n'\nexit 0\n"
	if err := os.WriteFile(filepath.Join(bin, "sops"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return args
}

// sopsProject is a project whose .sops.yaml encrypts host variables to a new age key, which sops decrypts with.
func sopsProject(t *testing.T) (root, recipient string) {
	t.Helper()
	if _, err := exec.LookPath("sops"); err != nil {
		t.Skip("sops is not installed")
	}
	identity, recipient, err := secrets.AgeKey()
	if err != nil {
		t.Fatal(err)
	}
	root = t.TempDir()
	config := "creation_rules:\n  - path_regex: ansible/.*\\.sops\\.yaml$\n    age: " + recipient + "\n"
	if err := os.WriteFile(filepath.Join(root, ".sops.yaml"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	keys := filepath.Join(t.TempDir(), "keys.txt")
	if err := os.WriteFile(keys, []byte(identity+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SOPS_AGE_KEY_FILE", keys)
	return root, recipient
}

// encryptedVars reads the host's secrets file, failing unless every value of it is encrypted to recipient.
func encryptedVars(t *testing.T, root, host, recipient string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, HostVarsSecrets(host)))
	if err != nil {
		t.Fatal(err)
	}
	var vars map[string]any
	if err := yaml.Unmarshal(raw, &vars); err != nil {
		t.Fatal(err)
	}
	for key, value := range vars {
		if s, ok := value.(string); key != "sops" && (!ok || !strings.HasPrefix(s, "ENC[")) {
			t.Errorf("%s is not encrypted", key)
		}
	}
	if !strings.Contains(string(raw), recipient) {
		t.Errorf("the file is not encrypted to %s", recipient)
	}
	return vars
}

// makePassphrase plans the host's passphrase and puts it in place, unless it is kept.
func makePassphrase(t *testing.T, root, host string, replace bool) (Passphrase, error) {
	t.Helper()
	p, err := PlanPassphrase(root, host, replace)
	if err != nil || p.Status == PassphraseKept {
		return p, err
	}
	staged, err := p.Stage(t.Context(), tooltest.Env(t, root))
	if err != nil {
		return p, err
	}
	defer staged.Discard()
	_, err = secrets.Commit(staged)
	return p, err
}

func TestAPassphraseIsWrittenEncryptedAndKept(t *testing.T) {
	root, recipient := sopsProject(t)
	got, err := makePassphrase(t, root, "host-1", false)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != PassphraseCreated {
		t.Errorf("status %s", got.Status)
	}
	if _, ok := encryptedVars(t, root, "host-1", recipient)[passphraseKey]; !ok {
		t.Fatal("no luks_passphrase")
	}
	before, _ := os.ReadFile(got.Path)
	again, err := makePassphrase(t, root, "host-1", false)
	if err != nil || again.Status != PassphraseKept {
		t.Fatalf("second run: %v, %s", err, again.Status)
	}
	if after, _ := os.ReadFile(got.Path); string(after) != string(before) {
		t.Error("a kept passphrase was rewritten")
	}
}

func TestAPassphraseIsAddedBesideTheHostsOtherSecrets(t *testing.T) {
	root, recipient := sopsProject(t)
	rel := HostVarsSecrets("host-1")
	encrypted, err := secrets.Encrypt(context.Background(), tooltest.Env(t, root), rel, []byte("other: x\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err := writeNew(filepath.Join(root, rel), encrypted); err != nil {
		t.Fatal(err)
	}
	got, err := makePassphrase(t, root, "host-1", false)
	if err != nil || got.Status != PassphraseAdded {
		t.Fatalf("%v, %s", err, got.Status)
	}
	vars := encryptedVars(t, root, "host-1", recipient)
	for _, key := range []string{passphraseKey, "other"} {
		if _, ok := vars[key]; !ok {
			t.Errorf("no %s", key)
		}
	}
}

func TestAPassphraseIsNeverOnACommandLine(t *testing.T) {
	args := stubSOPS(t)
	root := t.TempDir()
	if _, err := makePassphrase(t, root, "host-1", false); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, HostVarsSecrets("host-2")), []byte("other: ENC[x]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := makePassphrase(t, root, "host-2", false); err != nil || got.Status != PassphraseAdded {
		t.Fatalf("%v, %s", err, got.Status)
	}
	recorded, err := os.ReadFile(args)
	if err != nil {
		t.Fatal(err)
	}
	if regexp.MustCompile(`[0-9a-f]{32}`).Match(recorded) {
		t.Errorf("a passphrase is in sops' arguments:\n%s", recorded)
	}
}

func TestPlanPassphraseSaysWhatItWouldDoAndWritesNothing(t *testing.T) {
	args := stubSOPS(t)
	root := t.TempDir()
	if got, err := PlanPassphrase(root, "host-1", true); err != nil || got.Status != PassphraseCreated {
		t.Fatalf("%v, %s", err, got.Status)
	}
	if _, err := os.Stat(filepath.Join(root, HostVarsSecrets("host-1"))); err == nil {
		t.Error("the plan wrote the file")
	}
	path := filepath.Join(root, HostVarsSecrets("host-1"))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("luks_passphrase: ENC[x]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := PlanPassphrase(root, "host-1", true); err != nil || got.Status != PassphraseReplaced {
		t.Fatalf("%v, %s", err, got.Status)
	}
	if raw, _ := os.ReadFile(path); string(raw) != "luks_passphrase: ENC[x]\n" {
		t.Error("the plan changed the file")
	}
	if _, err := os.Stat(args); err == nil {
		t.Error("the plan ran sops")
	}
}

func TestANewPassphraseReplacesTheHostsAndKeepsItsOtherSecrets(t *testing.T) {
	root, recipient := sopsProject(t)
	rel := HostVarsSecrets("host-1")
	encrypted, err := secrets.Encrypt(context.Background(), tooltest.Env(t, root), rel, []byte("luks_passphrase: old\nother: x\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err := writeNew(filepath.Join(root, rel), encrypted); err != nil {
		t.Fatal(err)
	}
	got, err := makePassphrase(t, root, "host-1", true)
	if err != nil || got.Status != PassphraseReplaced {
		t.Fatalf("%v, %s", err, got.Status)
	}
	encryptedVars(t, root, "host-1", recipient)
	if other, err := secrets.Value(context.Background(), tooltest.Env(t, root), rel, "other"); err != nil || string(other) != "x" {
		t.Errorf("the other secret is %q, want x: %v", other, err)
	}
	first, err := ReadPassphrase(context.Background(), tooltest.Env(t, root), "host-1")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{128}$`).Match(first) {
		t.Fatalf("the passphrase was not replaced by a new one")
	}
	if _, err := makePassphrase(t, root, "host-1", true); err != nil {
		t.Fatal(err)
	}
	if second, err := ReadPassphrase(context.Background(), tooltest.Env(t, root), "host-1"); err != nil || string(second) == string(first) {
		t.Errorf("a second run kept the passphrase: %v", err)
	}
}

func TestANewPassphraseIsMadeForAHostWithNone(t *testing.T) {
	root, recipient := sopsProject(t)
	got, err := makePassphrase(t, root, "host-1", true)
	if err != nil || got.Status != PassphraseCreated {
		t.Fatalf("%v, %s", err, got.Status)
	}
	if _, ok := encryptedVars(t, root, "host-1", recipient)[passphraseKey]; !ok {
		t.Error("no luks_passphrase")
	}
}

func TestReadPassphraseNamesTheFileAHostWithoutOneLacks(t *testing.T) {
	_, err := ReadPassphrase(context.Background(), tooltest.Env(t, t.TempDir()), "host-1")
	if want := "no passphrase for host-1: ansible/inventory/host_vars/host-1.sops.yaml"; err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
}
