// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"filippo.io/age"
	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/update"
)

const (
	hostsFile  = "ansible/inventory/group_vars/hosts.sops.yaml"
	addressKey = "alloy_ingest_url_unencrypted"
	// hostsPlain has the key between others, with values of other types and a comment beside it.
	hostsPlain = "# The hosts' own.\nalloy_ingest_password: s3cret\n" + addressKey + ": https://old.example.com\nport: 8443\nnested:\n  list: [a, b]\nempty: \"\"\n"
)

// sopsWith runs sops with the age identity alone, and none of the machine's.
func sopsWith(t *testing.T, dir, identity string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("sops", args...)
	cmd.Dir = dir
	home := t.TempDir()
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "XDG_CONFIG_HOME=" + home, "SOPS_AGE_KEY=" + identity}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func newIdentity(t *testing.T) *age.X25519Identity {
	t.Helper()
	id, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// encryptFor is the plain YAML as sops encrypts it to the identities.
func encryptFor(t *testing.T, plain string, ids ...*age.X25519Identity) string {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, "plain.yaml", plain)
	var to []string
	for _, id := range ids {
		to = append(to, id.Recipient().String())
	}
	out, err := sopsWith(t, dir, "", "encrypt", "--age", strings.Join(to, ","), "plain.yaml")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return out
}

// toV030 updates a v0.2.4 project to v0.3.0; the sops it runs has the identity.
func toV030(t *testing.T, identity string) update.Options {
	return update.Options{
		Releases: releases("v0.2.4", "v0.3.0"), Snapshots: update.Registered(), Apply: true,
		Run: func(dir, name string, args ...string) error {
			if i := slices.Index(args, "--"); name == "mise" && args[0] == "exec" && i > 0 && args[i+1] == "sops" {
				_, err := sopsWith(t, dir, identity, args[i+2:]...)
				return err
			}
			return (&calls{}).run(dir, name, args...)
		},
	}
}

// changedByUpdate lists the files the update's last commit changed.
func changedByUpdate(t *testing.T, root string) []string {
	t.Helper()
	return strings.Fields(git(t, root, "diff-tree", "--no-commit-id", "--name-only", "-r", "HEAD"))
}

// clearOf is the encrypted file without its MAC and the time it was written.
func clearOf(t *testing.T, content string) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(content), &doc); err != nil {
		t.Fatal(err)
	}
	meta := doc["sops"].(map[string]any)
	delete(meta, "mac")
	delete(meta, "lastmodified")
	return doc
}

func TestTheHostsOwnAddressGoesAndNothingElseInTheirSecretsChanges(t *testing.T) {
	t.Parallel()
	root := newProject(t, "v0.2.4", "a")
	ada, bob := newIdentity(t), newIdentity(t)
	before := encryptFor(t, hostsPlain, ada, bob)
	commitFiles(t, root, map[string]string{hostsFile: before})

	res, err := runUpdate(t, root, toV030(t, ada.String()))
	if err != nil {
		t.Fatalf("%v\n%s", err, res.out)
	}

	after := read(t, root, hostsFile)
	if strings.Contains(after, addressKey) {
		t.Errorf("the key is still there:\n%s", after)
	}
	want, got := clearOf(t, before), clearOf(t, after)
	delete(want, addressKey)
	if w, g := mustYAML(t, want), mustYAML(t, got); w != g {
		t.Errorf("the encrypted values or the recipients changed:\n%s\nwant:\n%s", g, w)
	}
	for name, id := range map[string]*age.X25519Identity{"ada": ada, "bob": bob} {
		plain, err := sopsWith(t, root, id.String(), "decrypt", hostsFile)
		if err != nil {
			t.Fatalf("%s can't decrypt it: %v\n%s", name, err, plain)
		}
		var values map[string]any
		if err := yaml.Unmarshal([]byte(plain), &values); err != nil {
			t.Fatal(err)
		}
		if values["alloy_ingest_password"] != "s3cret" || values["port"] != 8443 || values["empty"] != "" || len(values) != 4 {
			t.Errorf("%s decrypts %v", name, values)
		}
	}
	if !slices.Contains(changedByUpdate(t, root), hostsFile) {
		t.Errorf("the commit lacks %s: %v", hostsFile, changedByUpdate(t, root))
	}

	head := git(t, root, "rev-parse", "HEAD")
	if res, err := runUpdate(t, root, toV030(t, ada.String())); err != nil {
		t.Fatalf("a second update: %v\n%s", err, res.out)
	}
	if git(t, root, "rev-parse", "HEAD") != head || git(t, root, "status", "--porcelain") != "" {
		t.Error("a second update changed the project")
	}
}

func mustYAML(t *testing.T, v any) string {
	t.Helper()
	out, err := yaml.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestAProjectWithoutTheHostsOwnAddressKeepsItsFiles(t *testing.T) {
	t.Parallel()
	ada := newIdentity(t)
	without := encryptFor(t, "alloy_ingest_password: s3cret\n", ada)
	for name, files := range map[string]map[string]string{
		"no key in the hosts' file": {hostsFile: without},
		"no hosts' file":            {},
		"the name in a comment and a page": {
			"ansible/inventory/group_vars/hosts.yaml": "# " + addressKey + ": gone since v0.3\nmine: 1\n",
			"docs/hosts.md": "We used to set `" + addressKey + "`.\n",
		},
		"another name that ends like it": {"ansible/inventory/host_vars/host-1.yaml": "my_" + addressKey + ": x\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := newProject(t, "v0.2.4", "a")
			files := files
			if len(files) > 0 {
				commitFiles(t, root, files)
			}
			// Without an identity, any use of sops fails and stops the update.
			res, err := runUpdate(t, root, toV030(t, ""))
			if err != nil {
				t.Fatalf("%v\n%s", err, res.out)
			}
			for f, want := range files {
				if got := read(t, root, f); got != want {
					t.Errorf("%s:\n%s\nwant:\n%s", f, got, want)
				}
			}
			if _, err := os.Stat(filepath.Join(root, hostsFile)); files[hostsFile] == "" && !os.IsNotExist(err) {
				t.Errorf("the update made %s (%v)", hostsFile, err)
			}
		})
	}
}

func TestTheOldAddressAnywhereElseIsAConflictUntilThePersonTakesItOut(t *testing.T) {
	t.Parallel()
	ada := newIdentity(t)
	for name, c := range map[string]struct{ file, content, fixed string }{
		"a host's vars":            {"ansible/inventory/host_vars/host-1.yaml", "a: 1\n" + addressKey + ": https://x.example.com\n", "a: 1\n"},
		"another group file":       {"ansible/inventory/group_vars/all.yml", addressKey + ": https://x.example.com\nb: 2\n", "b: 2\n"},
		"a file beside the hosts'": {"ansible/inventory/group_vars/hosts.yaml", addressKey + ": https://x.example.com\nb: 2\n", "b: 2\n"},
		"a YAML inventory":         {"ansible/hosts.yaml", "all:\n  vars: {" + addressKey + ": https://x.example.com}\n", "all: {}\n"},
		"an INI inventory":         {"inventory.ini", "[hosts:vars]\n" + addressKey + "=https://x.example.com\n", "[hosts:vars]\n"},
		"a template that reads it": {"ansible/inventory/host_vars/host-1.yaml", "alloy_ingest_url: \"{{ " + addressKey + " }}\"\n", "a: 1\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := newProject(t, "v0.2.4", "a")
			commitFiles(t, root, map[string]string{c.file: c.content, hostsFile: encryptFor(t, hostsPlain, ada)})
			start := git(t, root, "rev-parse", "HEAD")
			o := toV030(t, ada.String())

			res, err := runUpdate(t, root, o)
			if !errors.Is(err, update.ErrStopped) {
				t.Fatalf("got %v, want a stop\n%s", err, res.out)
			}
			if !strings.Contains(res.out, "  "+c.file+": conflict: ") || !strings.Contains(res.out, addressKey) {
				t.Errorf("the stop does not name the conflict in %s:\n%s", c.file, res.out)
			}
			if got := read(t, root, c.file); got != c.content {
				t.Errorf("the update changed %s:\n%s", c.file, got)
			}
			if res, err := runWith(t, root, o, update.Continue); !errors.Is(err, update.ErrStopped) || !strings.Contains(res.out, c.file) {
				t.Fatalf("--continue with nothing fixed: %v, want the same stop\n%s", err, res.out)
			}
			if got := git(t, root, "rev-parse", "HEAD"); got != start {
				t.Error("a stopped version was committed")
			}

			write(t, root, c.file, c.fixed)
			if res, err := runWith(t, root, o, update.Continue); err != nil {
				t.Fatalf("--continue after the fix: %v\n%s", err, res.out)
			}
			if got := changedByUpdate(t, root); !slices.Contains(got, c.file) || !slices.Contains(got, hostsFile) {
				t.Errorf("the commit has %v, want the fix and %s in it", got, hostsFile)
			}
			if out, err := exec.Command("git", "-C", root, "grep", "-l", "-e", addressKey, "HEAD").Output(); err == nil {
				t.Errorf("the old name is still in:\n%s", out)
			}
		})
	}
}

func TestWithoutAKeyTheUpdateStopsAndGoesOnWhereThereIsOne(t *testing.T) {
	t.Parallel()
	root := newProject(t, "v0.2.4", "a")
	ada := newIdentity(t)
	before := encryptFor(t, hostsPlain, ada)
	commitFiles(t, root, map[string]string{hostsFile: before})

	res, err := runUpdate(t, root, toV030(t, newIdentity(t).String()))
	if !errors.Is(err, update.ErrStopped) {
		t.Fatalf("got %v, want a stop\n%s", err, res.out)
	}
	if n := strings.Count(res.out, "  "+hostsFile+": "); n != 1 || !strings.Contains(res.out, "sops unset "+hostsFile+` '["`+addressKey+`"]'`) {
		t.Errorf("the stop names the file %d times, want once with the command:\n%s", n, res.out)
	}
	if got := read(t, root, hostsFile); got != before {
		t.Errorf("the file changed:\n%s", got)
	}

	if res, err := runWith(t, root, toV030(t, ada.String()), update.Continue); err != nil {
		t.Fatalf("%v\n%s", err, res.out)
	}
	if got := read(t, root, hostsFile); strings.Contains(got, addressKey) {
		t.Errorf("the key is still there:\n%s", got)
	}
}

func TestTheHeaderSaysThatHostsFollowTheIngestToo(t *testing.T) {
	t.Parallel()
	root := newProject(t, "v0.2.4", "a")
	const now, was = "Unset, no cluster runs Alloy, and each host's is off.\n", "Unset, no cluster runs Alloy.\n"
	fresh := read(t, root, "autark8s.yaml")
	old := strings.Replace(fresh, now, was, 1)
	if old == fresh {
		t.Fatalf("a new project's header lacks %q:\n%s", now, fresh)
	}
	commitFiles(t, root, map[string]string{"autark8s.yaml": old})

	res, err := runUpdate(t, root, toV030(t, ""))
	if err != nil {
		t.Fatalf("%v\n%s", err, res.out)
	}
	if got := read(t, root, "autark8s.yaml"); got != fresh {
		t.Errorf("autark8s.yaml:\n%s\nwant a new project's:\n%s", got, fresh)
	}
}
