// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package secrets

import (
	"context"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"go.yaml.in/yaml/v4"
	"golang.org/x/crypto/ssh"
)

const sentinel = "sentinel-value-that-must-stay-secret"

// project writes a project whose .sops.yaml encrypts secrets/ to recipients, and makes identity the key sops decrypts with.
func project(t *testing.T, identity string, recipients ...string) string {
	t.Helper()
	if _, err := exec.LookPath("sops"); err != nil {
		t.Skip("sops is not installed")
	}
	root := t.TempDir()
	if out, err := exec.Command("git", "init", "--quiet", root).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	config := "creation_rules:\n  - path_regex: secrets/.*\\.sops\\.yaml$\n    age: " + strings.Join(recipients, ",") + "\n"
	write(t, filepath.Join(root, sopsConfig), config)
	keys := filepath.Join(t.TempDir(), "keys.txt")
	write(t, keys, identity+"\n")
	t.Setenv("SOPS_AGE_KEY_FILE", keys)
	return root
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func newKey(t *testing.T) (string, string) {
	t.Helper()
	identity, recipient, err := AgeKey()
	if err != nil {
		t.Fatal(err)
	}
	return identity, recipient
}

// recipients returns the age recipients the encrypted file at path is encrypted to.
func recipients(t *testing.T, path string) []string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		SOPS struct {
			MAC string `yaml:"mac"`
			Age []struct {
				Recipient string `yaml:"recipient"`
			} `yaml:"age"`
		} `yaml:"sops"`
	}
	if err := yaml.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	if file.SOPS.MAC == "" {
		t.Fatalf("%s is not encrypted", path)
	}
	var all []string
	for _, a := range file.SOPS.Age {
		all = append(all, a.Recipient)
	}
	slices.Sort(all)
	return all
}

func TestEncryptEncryptsToTheRecipientsOfTheMatchingRuleAndNoValueIsLeftPlain(t *testing.T) {
	identity, recipient := newKey(t)
	root := project(t, identity, recipient)
	out, err := Encrypt(context.Background(), tooltest.Env(t, root), "secrets/a.sops.yaml", []byte("key: "+sentinel+"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), sentinel) {
		t.Fatal("the value is in the encrypted file")
	}
	path := filepath.Join(root, "secrets", "a.sops.yaml")
	write(t, path, string(out))
	if got := recipients(t, path); !slices.Equal(got, []string{recipient}) {
		t.Fatalf("recipients %v, want %s", got, recipient)
	}
	if _, err := Encrypt(context.Background(), tooltest.Env(t, root), "elsewhere/a.sops.yaml", []byte("key: x\n")); err == nil || strings.Contains(err.Error(), sentinel) {
		t.Fatalf("a path no rule matches was encrypted: %v", err)
	}
}

func TestReEncryptMovesEveryFileItCanDecryptToTheNewRecipientsAndNamesTheRest(t *testing.T) {
	identity, recipient := newKey(t)
	_, other := newKey(t)
	_, nobody := newKey(t)
	root := project(t, identity, recipient)
	for rel, to := range map[string]string{"secrets/mine.sops.yaml": recipient, "secrets/lost.sops.yaml": nobody} {
		write(t, filepath.Join(root, sopsConfig), "creation_rules:\n  - path_regex: secrets/.*\\.sops\\.yaml$\n    age: "+to+"\n")
		out, err := Encrypt(context.Background(), tooltest.Env(t, root), rel, []byte("key: "+sentinel+"\n"))
		if err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(root, rel), string(out))
	}
	write(t, filepath.Join(root, sopsConfig), "creation_rules:\n  - path_regex: secrets/.*\\.sops\\.yaml$\n    age: "+recipient+","+other+"\n")

	write(t, filepath.Join(root, ".gitignore"), "ignored/\n")
	write(t, filepath.Join(root, "ignored", "x.sops.yaml"), "not: a secrets file\n")

	done, failed, err := ReEncrypt(context.Background(), tooltest.Env(t, root))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(done, []string{"secrets/mine.sops.yaml"}) || len(failed) != 1 || failed[0].Path != "secrets/lost.sops.yaml" || !failed[0].Retry {
		t.Fatalf("done %v, failed %v", done, failed)
	}
	want := []string{recipient, other}
	slices.Sort(want)
	if got := recipients(t, filepath.Join(root, "secrets/mine.sops.yaml")); !slices.Equal(got, want) {
		t.Fatalf("recipients %v, want %v", got, want)
	}
	if strings.Contains(failed[0].Err.Error(), sentinel) {
		t.Fatal("the error holds the value")
	}
}

// decrypts says whether identity can decrypt the file at path; the plain text is dropped.
func decrypts(t *testing.T, identity, path string) bool {
	t.Helper()
	keys := filepath.Join(t.TempDir(), "keys.txt")
	write(t, keys, identity+"\n")
	cmd := exec.Command("sops", "decrypt", path)
	cmd.Env = append(os.Environ(), "SOPS_AGE_KEY_FILE="+keys)
	return cmd.Run() == nil
}

// value returns the encrypted form of key in the file at path.
func value(t *testing.T, path, key string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var file map[string]any
	if err := yaml.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	enc, _ := file[key].(string)
	if !strings.HasPrefix(enc, "ENC[") {
		t.Fatalf("%s: %s is not encrypted", path, key)
	}
	return enc
}

func TestReEncryptLeavesARemovedRecipientUnableToDecrypt(t *testing.T) {
	identity, recipient := newKey(t)
	gone, removed := newKey(t)
	root := project(t, identity, recipient, removed)
	rel := "secrets/a.sops.yaml"
	path := filepath.Join(root, rel)
	out, err := Encrypt(context.Background(), tooltest.Env(t, root), rel, []byte("key: "+sentinel+"\n"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, path, string(out))
	before := value(t, path, "key")
	if !decrypts(t, gone, path) {
		t.Fatal("the recipient to remove can't decrypt the file to begin with")
	}
	write(t, filepath.Join(root, sopsConfig), "creation_rules:\n  - path_regex: secrets/.*\\.sops\\.yaml$\n    age: "+recipient+"\n")

	done, failed, err := ReEncrypt(context.Background(), tooltest.Env(t, root))
	if err != nil || len(failed) > 0 || !slices.Equal(done, []string{rel}) {
		t.Fatalf("done %v, failed %v, %v", done, failed, err)
	}
	if got := recipients(t, path); !slices.Equal(got, []string{recipient}) {
		t.Errorf("recipients %v, want %s", got, recipient)
	}
	if value(t, path, "key") == before {
		t.Error("the value is encrypted with the data key it had")
	}
	if decrypts(t, gone, path) {
		t.Error("the removed recipient can decrypt the file")
	}
	if !decrypts(t, identity, path) {
		t.Error("the remaining recipient can't decrypt the file")
	}
}

// encryptAt writes an encrypted file at rel in the project at root, by the rule that matches it.
func encryptAt(t *testing.T, root, rel string) string {
	t.Helper()
	out, err := Encrypt(context.Background(), tooltest.Env(t, root), rel, []byte("key: "+sentinel+"\n"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, rel)
	write(t, path, string(out))
	return path
}

func TestReEncryptSwapsARecipientForAnotherAndThenHasNothingLeftToDo(t *testing.T) {
	identity, recipient := newKey(t)
	gone, removed := newKey(t)
	joined, added := newKey(t)
	root := project(t, identity, recipient, removed)
	path := encryptAt(t, root, "secrets/a.sops.yaml")
	key := value(t, path, "key")
	write(t, filepath.Join(root, sopsConfig), "creation_rules:\n  - path_regex: secrets/.*\\.sops\\.yaml$\n    age:\n      - "+recipient+"\n      - "+added+"\n")
	if done, failed, err := ReEncrypt(context.Background(), tooltest.Env(t, root)); err != nil || len(failed) > 0 || len(done) != 1 {
		t.Fatalf("done %v, failed %v, %v", done, failed, err)
	}
	if value(t, path, "key") == key {
		t.Error("the value is not encrypted again, so it keeps the data key the removed recipient had")
	}
	if decrypts(t, gone, path) || !decrypts(t, joined, path) || !decrypts(t, identity, path) {
		t.Error("want the new recipient and the one who stays to decrypt the file, and the removed one not to")
	}
	before, _ := os.ReadFile(path)
	if done, failed, err := ReEncrypt(context.Background(), tooltest.Env(t, root)); err != nil || len(done)+len(failed) > 0 {
		t.Errorf("a second run: done %v, failed %v, %v", done, failed, err)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Error("a second run changed the file")
	}
}

func TestDriftsNamesWhatIsWrongWithEachFileWithoutAKey(t *testing.T) {
	_, recipient := newKey(t)
	_, removed := newKey(t)
	_, added := newKey(t)
	root := project(t, "", recipient, removed)
	encryptAt(t, root, "secrets/old.sops.yaml")
	write(t, filepath.Join(root, "secrets", "plain.sops.yaml"), "key: x\n")
	write(t, filepath.Join(root, sopsConfig), "creation_rules:\n  - path_regex: secrets/.*\\.sops\\.yaml$\n    age: "+recipient+","+added+"\n")
	encryptAt(t, root, "secrets/new.sops.yaml")
	raw, err := os.ReadFile(filepath.Join(root, "secrets", "new.sops.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, "elsewhere", "x.sops.yaml"), string(raw))

	drifts, err := Drifts(context.Background(), tooltest.Env(t, root))
	if err != nil || len(drifts) != 3 {
		t.Fatalf("drifts %+v, %v", drifts, err)
	}
	if d := drifts[0]; d.Path != "elsewhere/x.sops.yaml" || d.Err == nil || !strings.Contains(d.Err.Error(), "no rule") {
		t.Errorf("a path no rule matches: %+v", d)
	}
	if d := drifts[1]; d.Path != "secrets/old.sops.yaml" || !slices.Equal(d.Extra, []string{removed}) || !slices.Equal(d.Missing, []string{added}) {
		t.Errorf("a file with other recipients: %+v", d)
	}
	if d := drifts[2]; d.Path != "secrets/plain.sops.yaml" || d.Err == nil || !strings.Contains(d.Err.Error(), "not encrypted") {
		t.Errorf("a plain file: %+v", d)
	}
}

func TestDriftsSeesAYMLFileAndPassesOverADeletedOne(t *testing.T) {
	_, recipient := newKey(t)
	root := project(t, "", recipient)
	gone := encryptAt(t, root, "secrets/gone.sops.yaml")
	if out, err := exec.Command("git", "-C", root, "add", ".").CombinedOutput(); err != nil {
		t.Fatalf("git add: %v: %s", err, out)
	}
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, "secrets", "plain.sops.yml"), "key: x\n")
	drifts, err := Drifts(context.Background(), tooltest.Env(t, root))
	if err != nil || len(drifts) != 1 || drifts[0].Path != "secrets/plain.sops.yml" {
		t.Errorf("drifts %+v, %v", drifts, err)
	}
}

func TestDeployKeyIsAnEd25519KeyWhosePublicHalfMatchesItsPrivateHalf(t *testing.T) {
	private, public, err := DeployKey("flux-demo")
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.ParsePrivateKey([]byte(private))
	if err != nil {
		t.Fatal(err)
	}
	pub, comment, _, _, err := ssh.ParseAuthorizedKey([]byte(public))
	if err != nil {
		t.Fatal(err)
	}
	if pub.Type() != ssh.KeyAlgoED25519 || string(pub.Marshal()) != string(signer.PublicKey().Marshal()) || comment != "flux-demo" {
		t.Fatalf("public key %q does not match the private key, or its comment is not flux-demo", public)
	}
}

func TestSetAddsAKeyBesideTheOthersAndLeavesItEncrypted(t *testing.T) {
	identity, recipient := newKey(t)
	root := project(t, identity, recipient)
	out, err := Encrypt(context.Background(), tooltest.Env(t, root), "secrets/a.sops.yaml", []byte("other: x\n"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "secrets", "a.sops.yaml")
	write(t, path, string(out))
	if err := Set(context.Background(), tooltest.Env(t, root), "secrets/a.sops.yaml", sentinel, "added"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), sentinel) {
		t.Fatal("the value is in the encrypted file")
	}
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if _, ok := doc["added"]; !ok {
		t.Fatalf("no key added in %s", raw)
	}
	if _, ok := doc["other"]; !ok {
		t.Fatalf("the other key is gone from %s", raw)
	}
}

func TestSetThroughALinkWritesTheFileItLeadsToAndKeepsItsMode(t *testing.T) {
	identity, recipient := newKey(t)
	root := project(t, identity, recipient)
	path := encryptAt(t, root, "secrets/a.sops.yaml")
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "secrets", "link.sops.yaml")
	if err := os.Symlink("a.sops.yaml", link); err != nil {
		t.Fatal(err)
	}
	if err := Set(context.Background(), tooltest.Env(t, root), "secrets/link.sops.yaml", "x", "added"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link is replaced: %v, %v", info, err)
	}
	value(t, path, "added")
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o640 {
		t.Errorf("%v, %v", info, err)
	}
}

func TestAFileThatDoesNotReadIsRefusedWithoutItsText(t *testing.T) {
	var into map[string]int
	err := OneDocument("a.sops.yaml", []byte("key: "+sentinel+"\n"), &into)
	if err == nil || err.Error() != "a.sops.yaml is not the YAML it should be" {
		t.Error("not refused, or with more than the file's name")
	}
}

func TestOneSopsRunsAtATime(t *testing.T) {
	ran := t.TempDir()
	tooltest.Stub(t, "sops", "mkdir "+ran+"/running || echo two >>"+ran+"/together\nsleep 0.05\nrmdir "+ran+"/running\necho one >>"+ran+"/calls\necho '{}'")
	env := tooltest.Env(t, t.TempDir())
	reads := map[string]func() error{
		"Value":   func() error { _, err := Value(t.Context(), env, "a.sops.yaml", "k"); return err },
		"Open":    func() error { _, err := Open(t.Context(), env, "a.sops.yaml"); return err },
		"Values":  func() error { _, err := Values(t.Context(), env, "a.sops.yaml"); return err },
		"Encrypt": func() error { _, err := Encrypt(t.Context(), env, "a.sops.yaml", nil); return err },
	}
	var wait sync.WaitGroup
	for name, read := range reads {
		for range 2 {
			wait.Go(func() {
				if err := read(); err != nil {
					t.Errorf("%s: %v", name, err)
				}
			})
		}
	}
	wait.Wait()
	calls, _ := os.ReadFile(filepath.Join(ran, "calls"))
	if got := strings.Count(string(calls), "one"); got != 2*len(reads) {
		t.Errorf("sops ran %d times, want %d", got, 2*len(reads))
	}
	if _, err := os.Stat(filepath.Join(ran, "together")); err == nil {
		t.Error("two sops ran at once")
	}
}
