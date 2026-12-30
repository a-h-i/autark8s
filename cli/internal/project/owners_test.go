// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package project

import (
	"strings"
	"testing"
)

// heldKeys are the keys of a project whose admin ada holds an age key and an SSH key, and whose cluster a holds an age key.
func heldKeys() Keys {
	return Keys{
		Admins:   map[string]AdminEntry{"ada": {SSHKey: testKey("ssh-ed25519", 1), AgeKey: testAge("ada")}},
		Clusters: map[string]ClusterEntry{"a": {AgeKey: testAge("cluster a")}},
	}
}

func TestClaimReturnsTheKeysTheAdminLacks(t *testing.T) {
	ssh, other := testKey("ssh-ed25519", 1), testKey("ssh-ed25519", 2)
	for name, c := range map[string]struct {
		admin       string
		given, want AdminKeys
	}{
		"both it has":                {"ada", AdminKeys{SSH: ssh, Age: testAge("ada")}, AdminKeys{}},
		"its SSH key with a comment": {"ada", AdminKeys{SSH: ssh + " ada@laptop"}, AdminKeys{}},
		"both of a new admin":        {"eve", AdminKeys{SSH: other + " eve@laptop", Age: testAge("eve")}, AdminKeys{SSH: other, Age: testAge("eve")}},
		"an admin named as a cluster, with a key of its own": {"a", AdminKeys{Age: testAge("admin a")}, AdminKeys{Age: testAge("admin a")}},
	} {
		if got, err := heldKeys().Claim(c.admin, c.given); err != nil || got != c.want {
			t.Errorf("%s: %+v, %v; want %+v", name, got, err, c.want)
		}
	}
}

func TestClaimRefusesWhatIsNotAKeyTheAdminMayTake(t *testing.T) {
	for name, c := range map[string]struct {
		admin string
		given AdminKeys
		says  string
	}{
		"no key":                             {"eve", AdminKeys{}, "give an SSH key or an age key"},
		"another admin's age key":            {"eve", AdminKeys{Age: testAge("ada")}, "ada's"},
		"another admin's SSH key":            {"eve", AdminKeys{SSH: testKey("ssh-ed25519", 1)}, "ada's"},
		"another admin's age key, among two": {"eve", AdminKeys{SSH: testKey("ssh-ed25519", 2), Age: testAge("ada")}, "ada's"},
		"a cluster's key":                    {"eve", AdminKeys{Age: testAge("cluster a")}, "the a cluster's"},
		"the key of the cluster of its name": {"a", AdminKeys{Age: testAge("cluster a")}, "the a cluster's"},
		"a second age key":                   {"ada", AdminKeys{Age: testAge("x")}, "another age key"},
		"a second SSH key":                   {"ada", AdminKeys{SSH: testKey("ssh-ed25519", 2)}, "another SSH key"},
		"an age identity's shape":            {"eve", AdminKeys{Age: "AGE-SECRET-KEY-1" + strings.Repeat("Q", 58)}, "not an age recipient"},
		"a private key's first line":         {"eve", AdminKeys{SSH: "-----BEGIN OPENSSH PRIVATE KEY-----"}, "not a kind"},
		"a kind it does not take":            {"eve", AdminKeys{SSH: testKey("ssh-dss", 3)}, "not a kind"},
		"data that is not base64":            {"eve", AdminKeys{SSH: "ssh-ed25519 not*base64"}, "not a ssh-ed25519 key"},
		"data of another kind":               {"eve", AdminKeys{SSH: "ssh-rsa " + strings.Fields(testKey("ssh-ed25519", 3))[1]}, "not a ssh-rsa key"},
	} {
		if got, err := heldKeys().Claim(c.admin, c.given); err == nil || got != (AdminKeys{}) || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %+v, %v; want a refusal that says %q", name, got, err, c.says)
		}
	}
}

func TestClaimTakesOnlyANameAnAdminCanHave(t *testing.T) {
	for _, name := range []string{"", "ada l", "-ada", ".ada", "ada/x", strings.Repeat("a", 65)} {
		if _, err := heldKeys().Claim(name, AdminKeys{Age: testAge("x")}); err == nil || !strings.Contains(err.Error(), "letters, digits") {
			t.Errorf("%q: %v", name, err)
		}
	}
	for _, name := range []string{"ada2", "a.b-c_d@e", "0", strings.Repeat("a", 64)} {
		if _, err := heldKeys().Claim(name, AdminKeys{Age: testAge("x")}); err != nil {
			t.Errorf("%q: %v", name, err)
		}
	}
}

func TestAgeProblemsNamesTheFirstHolderOfASharedKey(t *testing.T) {
	keys := heldKeys()
	keys.Admins["bob"] = AdminEntry{AgeKey: testAge("ada")}
	keys.Admins["cy"] = AdminEntry{AgeKey: testAge("cluster a")}
	keys.Admins["dee"] = AdminEntry{AgeKey: testAge("cluster a")}
	problems := keys.AgeProblems()
	want := []string{"bob: ada", "cy: cluster", "dee: cluster"}
	if len(problems) != len(want) {
		t.Fatalf("problems:\n%s", strings.Join(problems, "\n"))
	}
	for i, w := range want {
		who, other, _ := strings.Cut(w, ": ")
		if !strings.HasPrefix(problems[i], who+":") || !strings.Contains(problems[i], other) {
			t.Errorf("problem %d: %q, want %s naming %s", i, problems[i], who, other)
		}
	}
}

func TestAnSSHKeyStoredWithACommentStillCountsAsItsAdmins(t *testing.T) {
	key := testKey("ssh-ed25519", 1)
	keys := Keys{Admins: map[string]AdminEntry{"ada": {SSHKey: key + " ada@laptop"}}}
	if _, err := keys.Claim("eve", AdminKeys{SSH: key}); err == nil || !strings.Contains(err.Error(), "ada") {
		t.Errorf("error %v, want the key refused as ada's", err)
	}
	if problems := keys.SSHProblems(); len(problems) != 1 || strings.Contains(problems[0], "same") {
		t.Errorf("problems %v: want only the comment reported", problems)
	}
}
