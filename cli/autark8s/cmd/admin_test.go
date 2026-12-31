// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"filippo.io/age"
	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/secrets"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

func TestAdminCheckSSHFailsOnAWrongKeyAndPassesOnceItIsGone(t *testing.T) {
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	key := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl"
	if _, err := run(t, "--project", root, "admin", "add", "ada", "--ssh", key); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "autark8s.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(raw), key, key+" ada@laptop", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := run(t, "--project", root, "admin", "check", "--ssh"); err == nil || !strings.Contains(out, "ada:") {
		t.Errorf("a key with a comment passed: %q, %v", out, err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := run(t, "--project", root, "admin", "check", "--ssh"); err != nil {
		t.Errorf("a valid key failed: %q, %v", out, err)
	}
}

func TestAdminCheckAgeFailsOnAWrongKeyAndPassesOnceItIsGone(t *testing.T) {
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	key := "age1ql3z7hjy54pw3hyww5ayyfg7zqgvc7w3j2elw8zmrj2kg5sfn9aqmcac8p"
	if _, err := run(t, "--project", root, "admin", "add", "ada", "--age", key); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "autark8s.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	typo := strings.Replace(key, "ql3z", "ql3x", 1)
	if err := os.WriteFile(path, []byte(strings.Replace(string(raw), key, typo, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := run(t, "--project", root, "admin", "check", "--age"); err == nil || !strings.Contains(out, "ada:") {
		t.Errorf("a key with a typo passed: %q, %v", out, err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := run(t, "--project", root, "admin", "check", "--age"); err != nil {
		t.Errorf("a valid key failed: %q, %v", out, err)
	}
}

func TestAdminCheckAgeFailsOnClustersSharingAKeyAndChangesNothing(t *testing.T) {
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	key := "age1ql3z7hjy54pw3hyww5ayyfg7zqgvc7w3j2elw8zmrj2kg5sfn9aqmcac8p"
	path := filepath.Join(root, "autark8s.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	shared := string(raw) + "\nclusters:\n  a:\n    age_key: " + key + "\n  b:\n    age_key: " + key + "\n"
	if err := os.WriteFile(path, []byte(shared), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := run(t, "--project", root, "admin", "check", "--age")
	if err == nil || !strings.Contains(out, "the b cluster: the key is the a cluster's too") || strings.Contains(out, "the a cluster:") {
		t.Errorf("clusters sharing a key: %q, %v", out, err)
	}
	if after, _ := os.ReadFile(path); string(after) != shared {
		t.Errorf("the check changed %s:\n%s", path, after)
	}
}

// recipientsOf returns the age recipients the encrypted file at path is encrypted to, sorted.
func recipientsOf(t *testing.T, path string) []string {
	t.Helper()
	var file struct {
		SOPS struct {
			Age []struct {
				Recipient string `yaml:"recipient"`
			} `yaml:"age"`
		} `yaml:"sops"`
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	var all []string
	for _, a := range file.SOPS.Age {
		all = append(all, a.Recipient)
	}
	slices.Sort(all)
	return all
}

func TestAChangeOfTheRecipientsReEncryptsEverySecretAndNamesTheOnesItCannot(t *testing.T) {
	needTools(t)
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "mise.toml")); err != nil {
		t.Fatal(err)
	}
	ada, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	keys := filepath.Join(t.TempDir(), "keys.txt")
	if err := os.WriteFile(keys, []byte(ada.String()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SOPS_AGE_KEY_FILE", keys)
	if _, err := run(t, "--project", root, "admin", "add", "ada", "--age", ada.Recipient().String()); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(root, "talos", "x.sops.yaml")
	encrypted, err := secrets.Encrypt(context.Background(), tooltest.Env(t, root), "talos/x.sops.yaml", []byte("key: value\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(secret), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(secret, encrypted, 0o644); err != nil {
		t.Fatal(err)
	}
	encryptedValue := func() string {
		var file map[string]any
		raw, err := os.ReadFile(secret)
		if err != nil {
			t.Fatal(err)
		}
		if err := yaml.Unmarshal(raw, &file); err != nil {
			t.Fatal(err)
		}
		v, _ := file["key"].(string)
		return v
	}
	first := encryptedValue()
	bob := testAgeRecipient(t)
	out, err := run(t, "--project", root, "admin", "add", "bob", "--age", bob)
	both := []string{ada.Recipient().String(), bob}
	slices.Sort(both)
	if err != nil || !strings.Contains(out, "re-encrypted talos/x.sops.yaml\n") || !slices.Equal(recipientsOf(t, secret), both) {
		t.Errorf("admin add: %v, recipients %v:\n%s", err, recipientsOf(t, secret), out)
	}
	out, err = run(t, "--project", root, "secret", "sync")
	if err != nil || strings.Contains(out, "re-encrypted") || !strings.Contains(out, "is current") {
		t.Errorf("render with nothing changed: %v:\n%s", err, out)
	}
	if encryptedValue() != first {
		t.Error("admin add gave the file a new data key")
	}
	if out, err = run(t, "--project", root, "admin", "remove", "bob"); err != nil || !slices.Equal(recipientsOf(t, secret), []string{ada.Recipient().String()}) {
		t.Errorf("admin remove: %v, recipients %v:\n%s", err, recipientsOf(t, secret), out)
	}
	if encryptedValue() == first {
		t.Error("admin remove kept the file's data key")
	}
	if out, err = run(t, "--project", root, "admin", "remove", "bob"); err == nil || !strings.Contains(err.Error(), "has no admin bob") {
		t.Errorf("removing bob again with nothing left to do: %v:\n%s", err, out)
	}
	if err := os.WriteFile(keys, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	out, err = run(t, "--project", root, "admin", "add", "carol", "--age", testAgeRecipient(t))
	if err == nil || !strings.Contains(out, "could not re-encrypt talos/x.sops.yaml") || !strings.Contains(out, "autark8s secret sync") {
		t.Errorf("without the key: %v:\n%s", err, out)
	}
}

func TestASecretNoRuleMatchesIsNamedWithAFixThatIsNotSOPSRender(t *testing.T) {
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "--project", root, "admin", "add", "ada", "--age", testAgeRecipient(t)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "x.sops.yaml"), []byte("sops:\n  age:\n    - recipient: "+testAgeRecipient(t)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := run(t, "--project", root, "secret", "sync")
	if err == nil || !strings.Contains(out, "x.sops.yaml: no rule of .sops.yaml matches") || strings.Contains(out, "next:") {
		t.Errorf("render: %v:\n%s", err, out)
	}
	if _, err := run(t, "--project", root, "secret", "sync", "--check"); err == nil || !strings.Contains(err.Error(), "x.sops.yaml: no rule") || strings.Contains(err.Error(), "run `autark8s secret sync`") {
		t.Errorf("check: %v", err)
	}
}

func TestAnAdminsNameWithADotOrAnAtSignLeavesSOPSWorking(t *testing.T) {
	needTools(t)
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "mise.toml")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"ada.l", "ada@example.com", "ada_l"} {
		if out, err := run(t, "--project", root, "admin", "add", name, "--age", testAgeRecipient(t)); err != nil {
			t.Fatalf("admin add %s: %v:\n%s", name, err, out)
		}
	}
	if _, err := secrets.Encrypt(context.Background(), tooltest.Env(t, root), "talos/x.sops.yaml", []byte("key: value\n")); err != nil {
		t.Error(err)
	}
}

func TestAdminRemoveRunAgainFinishesWhatAnInterruptedRunLeft(t *testing.T) {
	for name, files := range map[string][]string{
		"before .sops.yaml was written":     {"autark8s.yaml"},
		"before the secrets were encrypted": {"autark8s.yaml", ".sops.yaml"},
	} {
		t.Run(name, func(t *testing.T) {
			needTools(t)
			root := t.TempDir()
			if _, err := run(t, "init", root); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(filepath.Join(root, "mise.toml")); err != nil {
				t.Fatal(err)
			}
			ada, err := age.GenerateX25519Identity()
			if err != nil {
				t.Fatal(err)
			}
			keys := filepath.Join(t.TempDir(), "keys.txt")
			if err := os.WriteFile(keys, []byte(ada.String()+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("SOPS_AGE_KEY_FILE", keys)
			for admin, key := range map[string]string{"ada": ada.Recipient().String(), "bob": testAgeRecipient(t)} {
				if _, err := run(t, "--project", root, "admin", "add", admin, "--age", key); err != nil {
					t.Fatal(err)
				}
			}
			secret := filepath.Join(root, "talos", "x.sops.yaml")
			encrypted, err := secrets.Encrypt(context.Background(), tooltest.Env(t, root), "talos/x.sops.yaml", []byte("key: value\n"))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Dir(secret), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(secret, encrypted, 0o644); err != nil {
				t.Fatal(err)
			}
			before := map[string][]byte{}
			for _, f := range []string{".sops.yaml", "talos/x.sops.yaml"} {
				if before[f], err = os.ReadFile(filepath.Join(root, f)); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := run(t, "--project", root, "admin", "remove", "bob"); err != nil {
				t.Fatal(err)
			}
			for f, content := range before {
				if !slices.Contains(files, f) {
					if err := os.WriteFile(filepath.Join(root, f), content, 0o644); err != nil {
						t.Fatal(err)
					}
				}
			}

			if out, err := run(t, "--project", root, "secret", "sync", "--check"); err == nil {
				t.Errorf("the check passes while bob can decrypt a secret:\n%s", out)
			}
			out, err := run(t, "--project", root, "admin", "remove", "bob")
			if err == nil || err.Error() != "autark8s.yaml has no admin bob: nobody was removed; its admins are ada" {
				t.Errorf("admin remove run again: error %v", err)
			}
			if !strings.Contains(out, "re-encrypted talos/x.sops.yaml\n") || !strings.Contains(out, "if this finished an interrupted removal, change every value that admin could read") {
				t.Errorf("admin remove run again:\n%s", out)
			}
			if got := recipientsOf(t, secret); !slices.Equal(got, []string{ada.Recipient().String()}) {
				t.Errorf("recipients %v, want only ada", got)
			}
			if out, err := run(t, "--project", root, "secret", "sync", "--check"); err != nil {
				t.Errorf("the check after: %v:\n%s", err, out)
			}
		})
	}
}

func TestAdminRemoveOfAMistypedNameSaysNobodyWasRemoved(t *testing.T) {
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"ada", "bob"} {
		if _, err := run(t, "--project", root, "admin", "add", name, "--age", testAgeRecipient(t)); err != nil {
			t.Fatal(err)
		}
	}
	config, project := filepath.Join(root, ".sops.yaml"), filepath.Join(root, "autark8s.yaml")
	want, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	admins, err := os.ReadFile(project)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, []byte("creation_rules: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := run(t, "--project", root, "admin", "remove", "bbo")
	if err == nil || err.Error() != "autark8s.yaml has no admin bbo: nobody was removed; its admins are ada, bob" {
		t.Errorf("error %v", err)
	}
	if out != "wrote .sops.yaml\n" {
		t.Errorf("printed:\n%s", out)
	}
	if got, _ := os.ReadFile(config); !bytes.Equal(got, want) {
		t.Errorf("the SOPS config is not in line:\n%s", got)
	}
	if got, _ := os.ReadFile(project); !bytes.Equal(got, admins) {
		t.Errorf("the project file changed:\n%s", got)
	}
}

func TestAdminRemoveOfAnAdminWithOnlyAnSSHKeyBringsTheSecretsInLine(t *testing.T) {
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	ssh := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl"
	for _, args := range [][]string{{"ada", "--age", testAgeRecipient(t)}, {"ops", "--ssh", ssh}} {
		if _, err := run(t, append([]string{"--project", root, "admin", "add"}, args...)...); err != nil {
			t.Fatal(err)
		}
	}
	config := filepath.Join(root, ".sops.yaml")
	want, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, []byte("creation_rules: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := run(t, "--project", root, "admin", "remove", "ops")
	if err != nil || !strings.Contains(out, "removed admins.ops from autark8s.yaml\n") || strings.Contains(out, "change every value") {
		t.Errorf("%v:\n%s", err, out)
	}
	if got, _ := os.ReadFile(config); !bytes.Equal(got, want) {
		t.Errorf("the SOPS config is not in line:\n%s", got)
	}
}

func TestAdminRemoveWhoseSyncFailsStillSaysWhatWasRemovedAndWhatIsLeft(t *testing.T) {
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	ssh := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl"
	for _, args := range [][]string{{"ada", "--age", testAgeRecipient(t)}, {"ops", "--ssh", ssh}} {
		if _, err := run(t, append([]string{"--project", root, "admin", "add"}, args...)...); err != nil {
			t.Fatal(err)
		}
	}
	config := filepath.Join(root, ".sops.yaml")
	if err := os.Remove(config); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(config, 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := run(t, "--project", root, "admin", "remove", "ops")
	if err == nil || !strings.Contains(err.Error(), "autark8s.yaml changed, but the secrets are not in line with it") {
		t.Errorf("error %v", err)
	}
	if want := "removed admins.ops from autark8s.yaml\nnext: run `autark8s host configure` on each host, which takes the admin's SSH key off it\n"; out != want {
		t.Errorf("printed:\n%s\nwant:\n%s", out, want)
	}
	out, err = run(t, "--project", root, "admin", "remove", "bbo")
	if err == nil || !strings.Contains(err.Error(), "has no admin bbo: nobody was removed") || !strings.Contains(err.Error(), "can't be brought in line") {
		t.Errorf("a mistyped name: error %v", err)
	}
	if out != "" {
		t.Errorf("a mistyped name printed:\n%s", out)
	}
}

func TestAdminRemoveNeedsNoAgeKeyInAProjectWithoutOne(t *testing.T) {
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	ssh := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl"
	if _, err := run(t, "--project", root, "admin", "add", "ops", "--ssh", ssh); err != nil {
		t.Fatal(err)
	}
	if out, err := run(t, "--project", root, "admin", "remove", "ops"); err != nil || !strings.Contains(out, "removed admins.ops from autark8s.yaml\n") {
		t.Errorf("%v:\n%s", err, out)
	}
	if _, err := run(t, "--project", root, "admin", "remove", "ops"); err == nil || err.Error() != "autark8s.yaml has no admins: nobody was removed" {
		t.Errorf("again: error %v", err)
	}
}

func TestAdminRemoveRewritesTheSOPSConfigWithoutTheAdmin(t *testing.T) {
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	keep, gone := "age1ql3z7hjy54pw3hyww5ayyfg7zqgvc7w3j2elw8zmrj2kg5sfn9aqmcac8p", "age1q6p36q69rash3ay9dm5gukxpzfdwwq9y7dwkl0e8eez2qq40kd5scwkn92"
	for name, key := range map[string]string{"ada": keep, "bob": gone} {
		if _, err := run(t, "--project", root, "admin", "add", name, "--age", key); err != nil {
			t.Fatal(err)
		}
	}
	out, err := run(t, "--project", root, "admin", "remove", "bob")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "then: change every value the admin could read where it comes from") {
		t.Errorf("no word about changing the values at their source: %q", out)
	}
	if raw, _ := os.ReadFile(filepath.Join(root, ".sops.yaml")); strings.Contains(string(raw), gone) || !strings.Contains(string(raw), keep) {
		t.Errorf("the SOPS config:\n%s", raw)
	}
}

func TestAdminAddOutsideATerminalNamesEveryMissingValueAndWithThemWritesTheKeys(t *testing.T) {
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	_, err := run(t, "--project", root, "admin", "add")
	if err == nil {
		t.Fatal("no error")
	}
	for _, want := range []string{"<name>", "at least one of --ssh, --age"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %s", err, want)
		}
	}
	age := "age1ql3z7hjy54pw3hyww5ayyfg7zqgvc7w3j2elw8zmrj2kg5sfn9aqmcac8p"
	ssh := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl"
	if _, err := run(t, "--project", root, "admin", "add", "ada", "--age", age, "--ssh", ssh); err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]string{"autark8s.yaml": ssh, ".sops.yaml": age} {
		raw, err := os.ReadFile(filepath.Join(root, file))
		if err != nil || !strings.Contains(string(raw), want) {
			t.Errorf("%s does not hold the key: %v", file, err)
		}
	}
}

func TestAdminAddAsksForWhatIsMissingInATerminal(t *testing.T) {
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	age := "age1ql3z7hjy54pw3hyww5ayyfg7zqgvc7w3j2elw8zmrj2kg5sfn9aqmcac8p"
	var out bytes.Buffer
	cmd := NewWith("test", func(string) release.Verifier { return fakeVerifier{} })
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetIn(interact.AsTerminal(strings.NewReader("ada\n\n" + age + "\n")))
	cmd.SetArgs([]string{"--project", root, "admin", "add"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("%v: %s", err, out.String())
	}
	raw, err := os.ReadFile(filepath.Join(root, "autark8s.yaml"))
	if err != nil || !strings.Contains(string(raw), age) {
		t.Errorf("the age key was not written: %v\n%s", err, raw)
	}
}

func TestAdminCheckWithNeitherFlagChecksBothKinds(t *testing.T) {
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	age := "age1ql3z7hjy54pw3hyww5ayyfg7zqgvc7w3j2elw8zmrj2kg5sfn9aqmcac8p"
	ssh := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl"
	if _, err := run(t, "--project", root, "admin", "add", "ada", "--age", age, "--ssh", ssh); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "autark8s.yaml")
	raw, _ := os.ReadFile(path)
	broken := strings.Replace(strings.Replace(string(raw), ssh, ssh+" ada@laptop", 1), age, age[:len(age)-1]+"x", 1)
	if err := os.WriteFile(path, []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := run(t, "--project", root, "admin", "check")
	if err == nil || !strings.Contains(out, "comment") || !strings.Contains(out, "age recipient") {
		t.Errorf("both kinds should be reported: %q, %v", out, err)
	}
}

func TestAdminAddAsksAgainForAKeyItRefusesAndOutsideATerminalTheFlagFailsTheSame(t *testing.T) {
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	age := "age1ql3z7hjy54pw3hyww5ayyfg7zqgvc7w3j2elw8zmrj2kg5sfn9aqmcac8p"
	var out bytes.Buffer
	cmd := NewWith("test", func(string) release.Verifier { return fakeVerifier{} })
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetIn(interact.AsTerminal(strings.NewReader("ada\n\nnot-a-key\n" + age + "\n")))
	cmd.SetArgs([]string{"--project", root, "admin", "add"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("%v: %s", err, out.String())
	}
	refusal := "not an age recipient"
	if strings.Count(out.String(), refusal) != 1 {
		t.Errorf("the refusal was not shown once at the prompt:\n%s", out.String())
	}
	raw, _ := os.ReadFile(filepath.Join(root, "autark8s.yaml"))
	if !strings.Contains(string(raw), age) {
		t.Errorf("the second answer was not written:\n%s", raw)
	}
	flagOut, err := run(t, "--project", root, "admin", "add", "bob", "--age", "not-a-key")
	if err == nil || !strings.Contains(err.Error()+flagOut, refusal) {
		t.Errorf("--age with a bad key: %v %q", err, flagOut)
	}
}

func TestAMisspelledSectionStopsWhatWouldLockSomeoneOutOfTheSecrets(t *testing.T) {
	const ada, bob = "age1ql3z7hjy54pw3hyww5ayyfg7zqgvc7w3j2elw8zmrj2kg5sfn9aqmcac8p", "age1lggyhqrw2nlhcxprm67z43rta597azn8gknawjehu9d9dl0jq3yqqvfafg"
	for name, c := range map[string]struct {
		text, says string
		args       []string
	}{
		"admns before admin add":     {"admns: {ada: {age_key: " + ada + "}}\n", "admns", []string{"admin", "add", "bob", "--age", bob}},
		"clustrs before secret sync": {"admins: {ada: {age_key: " + ada + "}}\nclustrs: {ci: {age_key: " + bob + "}}\n", "clustrs", []string{"secret", "sync"}},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			if _, err := run(t, "init", root); err != nil {
				t.Fatal(err)
			}
			const config = "# as it was\n"
			files := map[string]string{"autark8s.yaml": c.text, ".sops.yaml": config}
			for name, text := range files {
				if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if out, err := run(t, append([]string{"--project", root}, c.args...)...); err == nil || !strings.Contains(err.Error(), c.says) {
				t.Errorf("%q, %v; want a refusal that names %s", out, err, c.says)
			}
			for name, text := range files {
				if raw, err := os.ReadFile(filepath.Join(root, name)); err != nil || string(raw) != text {
					t.Errorf("%s changed: %v\n%s", name, err, raw)
				}
			}
		})
	}
}
