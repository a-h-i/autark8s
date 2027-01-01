// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package entail

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/secrets"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

const (
	controllersTSIG = "kubernetes/ci/controllers/adi-bridge-tsig.sops.yaml"
	configsTSIG     = "kubernetes/ci/configs/adi-bridge-tsig.sops.yaml"
)

// tsigProject is a project whose .sops.yaml encrypts kubernetes/ to a throwaway age key, which sops decrypts with.
func tsigProject(t *testing.T) (string, tool.Env) {
	t.Helper()
	return sopsProject(t, "  - path_regex: kubernetes/.*\\.sops\\.yaml$\n    encrypted_regex: ^stringData$\n")
}

// sopsProject is a project whose creation rules, each without its recipient, encrypt to a throwaway age key.
func sopsProject(t *testing.T, rules ...string) (string, tool.Env) {
	t.Helper()
	if _, err := exec.LookPath("sops"); err != nil {
		t.Skip("sops is not installed")
	}
	identity, recipient, err := secrets.AgeKey()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if out, err := exec.Command("git", "init", "--quiet", root).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	writeFile(t, filepath.Join(root, ".sops.yaml"), sopsConfigFor(recipient, rules...))
	keys := filepath.Join(t.TempDir(), "keys.txt")
	writeFile(t, keys, identity+"\n")
	t.Setenv("SOPS_AGE_KEY_FILE", keys)
	env, err := tool.For(root)
	if err != nil {
		t.Fatal(err)
	}
	return root, env
}

func sopsConfigFor(recipient string, rules ...string) string {
	config := "creation_rules:\n"
	for _, rule := range rules {
		config += rule + "    age: " + recipient + "\n"
	}
	return config
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func writeTSIG(t *testing.T, root string, env tool.Env, providers ...string) []string {
	t.Helper()
	var named []DNSProvider
	for _, p := range providers {
		named = append(named, DNSProvider{Name: p})
	}
	keys, err := readTSIG(root, "kubernetes/ci/controllers", "kubernetes/ci/configs", named)
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, c := range keys.changes() {
		paths = append(paths, c.Path)
	}
	if _, err := (Plan{tsig: []tsig{keys}}).WriteSecrets(context.Background(), env); err != nil {
		t.Fatal(err)
	}
	return paths
}

func tsigKey(t *testing.T, env tool.Env, rel, provider string) string {
	t.Helper()
	value, err := secrets.Value(context.Background(), env, rel, "stringData", provider)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(value))
}

func TestTSIGKeysAreMadeEncryptedTheSameInBothNamespaces(t *testing.T) {
	root, env := tsigProject(t)
	if paths := writeTSIG(t, root, env, "main"); !slices.Equal(paths, []string{controllersTSIG, configsTSIG}) {
		t.Errorf("wrote %v", paths)
	}
	for _, rel := range []string{controllersTSIG, configsTSIG} {
		raw, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), "ENC[") || !strings.Contains(string(raw), "name: adi-bridge-tsig") {
			t.Errorf("%s is not an encrypted Secret adi-bridge-tsig:\n%s", rel, raw)
		}
	}
	if !strings.Contains(readFile(t, root, configsTSIG), "namespace: cert-manager") || !strings.Contains(readFile(t, root, controllersTSIG), "namespace: external-dns") {
		t.Error("the Secrets are not in external-dns and cert-manager")
	}
	main := tsigKey(t, env, controllersTSIG, "main")
	if len(main) < 80 || tsigKey(t, env, configsTSIG, "main") != main {
		t.Errorf("the keys differ or are short")
	}

	if paths := writeTSIG(t, root, env, "main"); len(paths) != 0 {
		t.Errorf("a second run writes %v", paths)
	}
	if tsigKey(t, env, controllersTSIG, "main") != main {
		t.Error("a second run changed the key")
	}
}

func TestANewProviderGetsAKeyAndAFileMissingOneIsMadeFromTheOther(t *testing.T) {
	root, env := tsigProject(t)
	writeTSIG(t, root, env, "main")
	main := tsigKey(t, env, controllersTSIG, "main")
	if err := os.Remove(filepath.Join(root, configsTSIG)); err != nil {
		t.Fatal(err)
	}
	writeTSIG(t, root, env, "main", "aws")
	for _, rel := range []string{controllersTSIG, configsTSIG} {
		if tsigKey(t, env, rel, "main") != main {
			t.Errorf("%s: main's key is not the one the other file holds", rel)
		}
	}
	if aws := tsigKey(t, env, controllersTSIG, "aws"); aws == main || aws != tsigKey(t, env, configsTSIG, "aws") {
		t.Error("aws's key is main's, or differs between the files")
	}
}

func TestANewProvidersKeyJoinsTheKeysTheFilesHold(t *testing.T) {
	root, env := tsigProject(t)
	writeTSIG(t, root, env, "main")
	main := tsigKey(t, env, controllersTSIG, "main")
	if paths := writeTSIG(t, root, env, "main", "aws"); !slices.Equal(paths, []string{controllersTSIG, configsTSIG}) {
		t.Errorf("wrote %v", paths)
	}
	aws := tsigKey(t, env, controllersTSIG, "aws")
	for _, rel := range []string{controllersTSIG, configsTSIG} {
		if tsigKey(t, env, rel, "main") != main || tsigKey(t, env, rel, "aws") != aws {
			t.Errorf("%s: main's key changed, or aws's differs between the files", rel)
		}
	}
}

func readFile(t *testing.T, root, rel string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestCopyingAKeyWithoutTheAgeKeySaysWhatToDo(t *testing.T) {
	root, env := tsigProject(t)
	writeTSIG(t, root, env, "main")
	if err := os.Remove(filepath.Join(root, configsTSIG)); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SOPS_AGE_KEY_FILE", filepath.Join(t.TempDir(), "none.txt"))
	env, err := tool.For(root)
	if err != nil {
		t.Fatal(err)
	}
	keys, err := readTSIG(root, "kubernetes/ci/controllers", "kubernetes/ci/configs", []DNSProvider{{Name: "main"}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = Plan{tsig: []tsig{keys}}.WriteSecrets(context.Background(), env)
	if err == nil || !strings.Contains(err.Error(), "copy main's TSIG key from "+controllersTSIG+" into "+configsTSIG+": ") || !strings.Contains(err.Error(), "if your age key is missing, run again with it, or delete both files for new keys") {
		t.Fatalf("got %v", err)
	}
}

func TestOverwriteWritesTheTSIGFilesAsPlannedOverAnEdit(t *testing.T) {
	root, env := tsigProject(t)
	writeTSIG(t, root, env, "main")
	main := tsigKey(t, env, controllersTSIG, "main")
	keys, err := readTSIG(root, "kubernetes/ci/controllers", "kubernetes/ci/configs", []DNSProvider{{Name: "main"}, {Name: "aws"}})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, controllersTSIG), "typed by hand\n")
	p := Plan{root: root, tsig: []tsig{keys}, Changes: keys.changes()}
	if _, err := p.Overwrite(t.Context(), env); err != nil {
		t.Fatal(err)
	}
	aws := tsigKey(t, env, configsTSIG, "aws")
	if aws == "" || tsigKey(t, env, controllersTSIG, "aws") != aws || tsigKey(t, env, controllersTSIG, "main") != main {
		t.Error("the files do not hold main's key and one new key of aws")
	}
}
