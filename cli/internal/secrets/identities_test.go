// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package secrets

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"filippo.io/age"

	"github.com/a-h-i/autark8s/cli/internal/tool"
)

func TestIdentitiesFindsEachKeyWhereSopsDoes(t *testing.T) {
	keys := make([]string, 5)
	for i := range keys {
		id, err := age.GenerateX25519Identity()
		if err != nil {
			t.Fatal(err)
		}
		keys[i] = id.String()
	}
	hybrid, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	folder := t.TempDir()
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(folder, "named"), "# mine\n"+keys[2]+"\r\nAGE-PLUGIN-YUBIKEY-1QQPQZ\n"+hybrid.String()+"\n")
	write(filepath.Join(folder, "printed"), keys[3]+"\n")
	write(filepath.Join(folder, "config", "sops", "age", "keys.txt"), keys[4])
	env := tool.Plain(folder).With("SOPS_AGE_KEY", keys[0]+" "+keys[1]).With("SOPS_AGE_KEY_FILE", filepath.Join(folder, "named")).
		With("SOPS_AGE_KEY_CMD", "cat '"+filepath.Join(folder, "printed")+"'").With("XDG_CONFIG_HOME", filepath.Join(folder, "config"))
	found, err := Identities(t.Context(), env)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, id := range found {
		got = append(got, id.(interface{ String() string }).String())
	}
	want := append(slices.Clone(keys), hybrid.String())
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("found %d keys, want the %d there are", len(got), len(want))
	}
}

func TestIdentitiesSaysWhereItLookedAndWhatFailed(t *testing.T) {
	folder := t.TempDir()
	env := tool.Plain(folder).With("SOPS_AGE_KEY", "").With("SOPS_AGE_KEY_FILE", filepath.Join(folder, "gone")).
		With("SOPS_AGE_KEY_CMD", "echo locked >&2; exit 1").With("XDG_CONFIG_HOME", folder)
	_, err := Identities(t.Context(), env)
	if err == nil {
		t.Fatal("it found a key where there is none")
	}
	for _, want := range []string{filepath.Join(folder, "sops", "age", "keys.txt"), filepath.Join(folder, "gone"), "locked"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("it does not say %q: %v", want, err)
		}
	}
}
