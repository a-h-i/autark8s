// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package project

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"filippo.io/age"
)

var (
	testAgesMu sync.Mutex
	testAges   = map[string]string{}
)

// testAge is a generated age recipient, the same for the same fill; fill tells two apart.
func testAge(fill string) string {
	testAgesMu.Lock()
	defer testAgesMu.Unlock()
	if r, ok := testAges[fill]; ok {
		return r
	}
	id, err := age.GenerateX25519Identity()
	if err != nil {
		panic(err)
	}
	testAges[fill] = id.Recipient().String()
	return testAges[fill]
}

func readSOPS(t *testing.T, root string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, SOPSFile))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestTheSOPSConfigGivesEachClusterTheAdminsAndItsOwnKey(t *testing.T) {
	root := t.TempDir()
	keys := Keys{
		Admins:   map[string]AdminEntry{"grace": {AgeKey: testAge("g")}, "ada": {AgeKey: testAge("a")}},
		Clusters: map[string]ClusterEntry{"a": {}, "b": {AgeKey: testAge("b")}},
	}
	if changed, err := RenderSOPS(root, keys); err != nil || !changed {
		t.Fatalf("changed %v, %v", changed, err)
	}
	got := readSOPS(t, root)
	for _, want := range []string{
		"x-admins: &admins\n  - &admin-ada " + testAge("a") + "\n  - &admin-grace " + testAge("g") + "\n",
		"  b: &cluster-b " + testAge("b") + "\n",
		"  - path_regex: kubernetes/b/.*\\.sops\\.ya?ml$\n    encrypted_regex: ^(data|stringData)$\n    age:\n      - *admin-ada\n      - *admin-grace\n      - *cluster-b\n",
		"  - path_regex: (talos|tofu|ansible|accounts|dns)/.*\\.sops\\.ya?ml$\n    age: *admins\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "kubernetes/a/") {
		t.Error("a rule for a cluster with no key")
	}
	if changed, err := RenderSOPS(root, keys); err != nil || changed {
		t.Errorf("a second render: changed %v, %v", changed, err)
	}
	if current, err := SOPSIsCurrent(root, keys); err != nil || !current {
		t.Errorf("current %v, %v", current, err)
	}
	keys.Admins["linus"] = AdminEntry{AgeKey: testAge("l")}
	if current, _ := SOPSIsCurrent(root, keys); current {
		t.Error("current after the keys changed")
	}
}

func TestTheSOPSConfigNeedsAnAdminWhoCanDecrypt(t *testing.T) {
	root := t.TempDir()
	keys := Keys{
		Admins:   map[string]AdminEntry{"ada": {SSHKey: testKey("ssh-ed25519", 1)}},
		Clusters: map[string]ClusterEntry{"a": {AgeKey: testAge("c")}},
	}
	if _, err := RenderSOPS(root, keys); err == nil || !strings.Contains(err.Error(), "no admin has an age key") {
		t.Fatalf("error %v, want a refusal", err)
	}
	if _, err := os.Stat(filepath.Join(root, SOPSFile)); err == nil {
		t.Error("wrote the file")
	}
}

func TestSOPSTakesTheConfigOfAClusterWithAnUnusualName(t *testing.T) {
	if _, err := exec.LookPath("sops"); err != nil {
		t.Skip("sops is not installed")
	}
	names := []string{"ci.dev", "Mon_1", "a: b #c", "two\nlines"}
	keys := Keys{Admins: map[string]AdminEntry{"ada": {AgeKey: testAge("a")}}, Clusters: map[string]ClusterEntry{}}
	for _, name := range names {
		keys.Clusters[name] = ClusterEntry{AgeKey: testAge(name)}
	}
	root := t.TempDir()
	if _, err := RenderSOPS(root, keys); err != nil {
		t.Fatal(err)
	}
	encrypt := func(folder string) (string, error) {
		path := filepath.Join(root, "kubernetes", folder, "x.sops.yaml")
		writeTestFile(t, path, "stringData: {key: example-value}\n")
		out, err := exec.Command("sops", "--config", filepath.Join(root, SOPSFile), "encrypt", path).CombinedOutput()
		return string(out), err
	}
	for _, name := range names {
		if out, err := encrypt(name); err != nil || !strings.Contains(out, testAge(name)) || !strings.Contains(out, testAge("a")) {
			t.Errorf("%q: %v, or it lacks a recipient:\n%s", name, err, out)
		}
	}
	if out, err := encrypt("cixdev"); err == nil {
		t.Errorf("the rule of ci.dev takes another cluster's file:\n%s", out)
	}
}
