// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package project

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/binary"
	"path/filepath"
	"strings"
	"testing"

	"filippo.io/age"
	"golang.org/x/crypto/ssh"
)

// testKey is a made-up public key of the kind, well formed; fill tells two apart.
func testKey(kind string, fill byte) string {
	blob := binary.BigEndian.AppendUint32(nil, uint32(len(kind)))
	blob = append(blob, kind...)
	blob = binary.BigEndian.AppendUint32(blob, 32)
	for i := 0; i < 32; i++ {
		blob = append(blob, fill)
	}
	return kind + " " + base64.StdEncoding.EncodeToString(blob)
}

// cutShort is the key with the end of its data missing, still base64.
func cutShort(key string) string {
	kind, data, _ := strings.Cut(key, " ")
	blob, _ := base64.StdEncoding.DecodeString(data)
	return kind + " " + base64.StdEncoding.EncodeToString(blob[:len(blob)-8])
}

// sshKey is a generated public key of the kind, without a comment.
func sshKey(t *testing.T, kind string) string {
	t.Helper()
	var pub any
	switch kind {
	case "ssh-ed25519":
		pub, _, _ = ed25519.GenerateKey(rand.Reader)
	case "ecdsa-sha2-nistp256", "ecdsa-sha2-nistp384", "ecdsa-sha2-nistp521":
		curve := map[string]elliptic.Curve{"ecdsa-sha2-nistp256": elliptic.P256(), "ecdsa-sha2-nistp384": elliptic.P384(), "ecdsa-sha2-nistp521": elliptic.P521()}[kind]
		k, err := ecdsa.GenerateKey(curve, rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		pub = &k.PublicKey
	case "ssh-rsa":
		pub = rsaPublicKey(t, 2048)
	}
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
}

// rsaPublicKey is a generated RSA public key of the given size in bits.
func rsaPublicKey(t *testing.T, bits int) *rsa.PublicKey {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, bits)
	if err != nil {
		t.Fatal(err)
	}
	return &k.PublicKey
}

func TestPublicKeyTakesEachKindAndDropsTheComment(t *testing.T) {
	for _, kind := range []string{"ssh-ed25519", "ecdsa-sha2-nistp256", "ecdsa-sha2-nistp384", "ecdsa-sha2-nistp521", "ssh-rsa"} {
		key := sshKey(t, kind)
		if got, err := publicKey(key + " someone@laptop"); err != nil || got != key {
			t.Errorf("%s: %q, %v", kind, got, err)
		}
	}
}

func TestPublicKeyRefusesAnRSAShorterThan2048Bits(t *testing.T) {
	key, err := ssh.NewPublicKey(rsaPublicKey(t, 1024))
	if err != nil {
		t.Fatal(err)
	}
	short := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
	if _, err := publicKey(short); err == nil || !strings.Contains(err.Error(), "at least 2048 bits") || !strings.Contains(err.Error(), "1024") {
		t.Errorf("a 1024-bit ssh-rsa key: %v, want an error saying it is under 2048 bits", err)
	}
}

func TestPublicKeyRefusesWhatIsNotAKeyItTakes(t *testing.T) {
	ed := sshKey(t, "ssh-ed25519")
	for name, c := range map[string][2]string{
		"a type alone":               {"ssh-ed25519", "its type and its data"},
		"a private key's first line": {"-----BEGIN OPENSSH PRIVATE KEY-----", "not a kind"},
		"a kind it does not take":    {testKey("ssh-dss", 1), "not a kind"},
		"data that is not base64":    {"ssh-ed25519 not*base64", "not a ssh-ed25519 key"},
		"data cut short":             {cutShort(ed), "not a ssh-ed25519 key"},
		"data of another kind":       {"ssh-rsa " + strings.Fields(ed)[1], "not a ssh-rsa key"},
	} {
		if _, err := publicKey(c[0]); err == nil || !strings.Contains(err.Error(), c[1]) {
			t.Errorf("%s: %v, want an error saying %q", name, err, c[1])
		}
	}
}

func TestAgeRecipientTakesX25519AndHybridRecipients(t *testing.T) {
	x, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	pq, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []string{x.Recipient().String(), pq.Recipient().String()} {
		if err := ageRecipient(r); err != nil {
			t.Errorf("%.20s...: %v", r, err)
		}
	}
}

func TestAgeRecipientRefusesWhatIsNotARecipient(t *testing.T) {
	id, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	r := id.Recipient().String()
	typo := "q"
	if strings.HasSuffix(r, typo) {
		typo = "p"
	}
	for name, s := range map[string]string{
		"empty":                        "",
		"a typo":                       r[:len(r)-1] + typo,
		"cut short":                    r[:len(r)-1],
		"the right shape, no checksum": "age1" + strings.Repeat("a", 58),
		"the secret key":               id.String(),
		"an SSH key":                   sshKey(t, "ssh-ed25519"),
		"a hybrid prefix on X25519":    "age1pq1" + r[len("age1"):],
	} {
		if err := ageRecipient(s); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestSSHProblemsNamesEachAdminWhoseKeyIsWrong(t *testing.T) {
	root := tofuProject(t)
	good := testKey("ssh-ed25519", 1)
	for name, key := range map[string]string{
		"ada":   good,
		"bob":   cutShort(testKey("ssh-ed25519", 2)),
		"dee":   testKey("ssh-ed25519", 4) + " dee@laptop",
		"eve":   good,
		"grace": testKey("ssh-ed25519", 5),
	} {
		if err := setValue(root, []string{"admins", name, "ssh_key"}, key); err != nil {
			t.Fatal(err)
		}
	}
	if err := setValue(root, []string{"admins", "hal", "age_key"}, testAge("h")); err != nil {
		t.Fatal(err)
	}
	problems := readKeys(t, root).SSHProblems()
	var named []string
	for _, p := range problems {
		named = append(named, strings.SplitN(p, ":", 2)[0])
	}
	if strings.Join(named, " ") != "bob dee eve" {
		t.Errorf("wrong keys named %v, want bob dee eve:\n%s", named, strings.Join(problems, "\n"))
	}
	if len(problems) == 3 && !strings.Contains(problems[2], "ada") {
		t.Errorf("a shared key does not name its other admin: %s", problems[2])
	}
}

func TestAgeProblemsNamesEachAdminWhoseKeyIsWrong(t *testing.T) {
	root := tofuProject(t)
	if err := setValue(root, []string{"clusters", "b", "age_key"}, testAge("b")); err != nil {
		t.Fatal(err)
	}
	good := testAge("a")
	typo := "q"
	if strings.HasSuffix(good, typo) {
		typo = "p"
	}
	for name, key := range map[string]string{
		"ada":   good,
		"bob":   good[:len(good)-1] + typo,
		"cy":    good,
		"dee":   testAge("b"),
		"grace": testAge("g"),
	} {
		if err := setValue(root, []string{"admins", name, "age_key"}, key); err != nil {
			t.Fatal(err)
		}
	}
	if err := setValue(root, []string{"admins", "ivy", "ssh_key"}, testKey("ssh-ed25519", 1)); err != nil {
		t.Fatal(err)
	}
	problems := readKeys(t, root).AgeProblems()
	var named []string
	for _, p := range problems {
		named = append(named, strings.SplitN(p, ":", 2)[0])
	}
	if strings.Join(named, " ") != "bob cy dee" {
		t.Errorf("wrong keys named %v, want bob cy dee:\n%s", named, strings.Join(problems, "\n"))
	}
	if len(problems) == 3 && (!strings.Contains(problems[1], "ada") || !strings.Contains(problems[2], "the b cluster")) {
		t.Errorf("a shared key does not name its other owner:\n%s", strings.Join(problems, "\n"))
	}
}

func TestAgeProblemsNamesEachClusterWhoseKeyIsWrong(t *testing.T) {
	root := tofuProject(t)
	shared := testAge("shared")
	for cluster, key := range map[string]string{"a": shared, "b": shared, "c": "not-an-age-key", "d": testAge("d")} {
		if err := setValue(root, []string{"clusters", cluster, "age_key"}, key); err != nil {
			t.Fatal(err)
		}
	}
	if err := setValue(root, []string{"admins", "ada", "age_key"}, shared); err != nil {
		t.Fatal(err)
	}
	problems := readKeys(t, root).AgeProblems()
	want := []string{"the b cluster: the key is the a cluster's too", "the c cluster: the key is not an age recipient", "ada: the key is the a cluster's too"}
	if len(problems) != len(want) {
		t.Fatalf("problems:\n%s", strings.Join(problems, "\n"))
	}
	for i, w := range want {
		if !strings.HasPrefix(problems[i], w) {
			t.Errorf("problem %d: %q, want it to start %q", i, problems[i], w)
		}
	}
}

func TestAgeProblemsPassesClustersAndAdminsWithTheirOwnKeys(t *testing.T) {
	root := tofuProject(t)
	for cluster, key := range map[string]string{"a": testAge("a"), "b": testAge("b")} {
		if err := setValue(root, []string{"clusters", cluster, "age_key"}, key); err != nil {
			t.Fatal(err)
		}
	}
	if err := setValue(root, []string{"admins", "ada", "age_key"}, testAge("ada")); err != nil {
		t.Fatal(err)
	}
	if problems := readKeys(t, root).AgeProblems(); len(problems) != 0 {
		t.Errorf("problems %v", problems)
	}
}

func TestAnSSHKeyIsTakenFromItsFileAndOnlyThePublicOneIsRead(t *testing.T) {
	dir := t.TempDir()
	key := testKey("ssh-ed25519", 1)
	// The file beside the public key stands for the private key: reading it would fail the run.
	writeTestFile(t, filepath.Join(dir, "id"), "not for reading\n")
	writeTestFile(t, filepath.Join(dir, "id.pub"), key+" ada@laptop\n")
	for _, name := range []string{"id", "id.pub"} {
		if got, err := (Keys{}).Claim("ada", AdminKeys{SSH: filepath.Join(dir, name)}); err != nil || got.SSH != key {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	if _, err := (Keys{}).Claim("eve", AdminKeys{SSH: filepath.Join(dir, "absent")}); err == nil || !strings.Contains(err.Error(), "absent.pub") {
		t.Errorf("a file that is not there: %v", err)
	}
}

func TestAdminSSHKeysNamesTheLineOfBrokenSettings(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, File), "admins:\n\tada: key-sentinel\n")
	_, err := AdminSSHKeys(root)
	if want := "cannot read settings in autark8s.yaml near line 2"; err == nil || err.Error() != want {
		t.Fatalf("got %v, want %s", err, want)
	}
}
