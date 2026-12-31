// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package project

import (
	"crypto/rsa"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"filippo.io/age"
	"golang.org/x/crypto/ssh"

	"github.com/a-h-i/autark8s/cli/internal/homepath"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// sshKeyTypes are the kinds of SSH public key an admin may have.
var sshKeyTypes = map[string]bool{
	"ssh-ed25519":                        true,
	"sk-ssh-ed25519@openssh.com":         true,
	"ecdsa-sha2-nistp256":                true,
	"ecdsa-sha2-nistp384":                true,
	"ecdsa-sha2-nistp521":                true,
	"sk-ecdsa-sha2-nistp256@openssh.com": true,
	"ssh-rsa":                            true,
}

// minRSABits is the smallest SSH RSA key the hosts accept.
const minRSABits = 2048

// publicKey returns an SSH public key as its type and data, without its comment.
func publicKey(key string) (string, error) {
	text, _, err := parseAdminKey(key)
	return text, err
}

func parseAdminKey(key string) (string, ssh.PublicKey, error) {
	fields := strings.Fields(key)
	if len(fields) < 2 {
		return "", nil, fmt.Errorf("an SSH public key is its type and its data, as in a .pub file")
	}
	kind, data := fields[0], fields[1]
	if !sshKeyTypes[kind] {
		return "", nil, fmt.Errorf("the supplied type is not a kind of SSH public key this takes")
	}
	pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(kind + " " + data))
	if err != nil {
		return "", nil, fmt.Errorf("the key's data is not a %s key", kind)
	}
	if kind == "ssh-rsa" {
		cryptoKey, ok := pub.(ssh.CryptoPublicKey)
		if !ok {
			return "", nil, fmt.Errorf("the key's data is not a %s key", kind)
		}
		rsaKey, ok := cryptoKey.CryptoPublicKey().(*rsa.PublicKey)
		if !ok {
			return "", nil, fmt.Errorf("the key's data is not a %s key", kind)
		}
		if bits := rsaKey.N.BitLen(); bits < minRSABits {
			return "", nil, fmt.Errorf("an ssh-rsa key must be at least %d bits, and this one is %d bits", minRSABits, bits)
		}
	}
	return kind + " " + data, pub, nil
}

// keyOrFile returns the public key that is given itself or as the file that holds it. A file's name
// gets .pub when it lacks it, so the private key beside it is never read.
func keyOrFile(given string) (string, error) {
	if len(strings.Fields(given)) != 1 {
		return publicKey(given)
	}
	path := homepath.Expand(given)
	if !strings.HasSuffix(path, ".pub") {
		path += ".pub"
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("%q is not a public key, and as a file: %w", given, err)
	}
	key, err := publicKey(strings.SplitN(strings.TrimSpace(string(raw)), "\n", 2)[0])
	if err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	return key, nil
}

// CheckAdminSSH says why given is not an SSH public key, or the file that holds one.
func CheckAdminSSH(given string) error {
	_, err := keyOrFile(given)
	return err
}

// CheckAdminAge says why given is not an age recipient.
func CheckAdminAge(given string) error {
	if err := ageRecipient(given); err != nil {
		return fmt.Errorf("not an age recipient, as `age-keygen -y` prints it: %w", err)
	}
	return nil
}

// AdminKeys are the keys to give an admin: an SSH public key, given itself or as its file, and an age recipient.
// An empty one is not given.
type AdminKeys struct{ SSH, Age string }

// Claim returns those of the given keys that the admin does not have yet, each as the project file holds it. It refuses
// a key of another holder, and a second key of one kind.
func (k Keys) Claim(name string, given AdminKeys) (AdminKeys, error) {
	if err := checkAdminName(name); err != nil {
		return AdminKeys{}, err
	}
	if given.SSH == "" && given.Age == "" {
		return AdminKeys{}, errors.New("give an SSH key or an age key")
	}
	var claimed AdminKeys
	me := adminHolder(name)
	if given.SSH != "" {
		key, err := keyOrFile(given.SSH)
		if err != nil {
			return AdminKeys{}, err
		}
		added, err := sshOwners(k).claim(me, sshIdentity(key), "remove it there first, or give this key a name of its own")
		if err != nil {
			return AdminKeys{}, err
		}
		if added {
			claimed.SSH = key
		}
	}
	if given.Age != "" {
		if err := CheckAdminAge(given.Age); err != nil {
			return AdminKeys{}, err
		}
		added, err := ageOwners(k).claim(me, given.Age, "remove the admin first, as the old key must stop decrypting")
		if err != nil {
			return AdminKeys{}, err
		}
		if added {
			claimed.Age = given.Age
		}
	}
	return claimed, nil
}

// AnAdminDecrypts says whether an admin holds an age key, without which the project has no secrets.
func (k Keys) AnAdminDecrypts() bool {
	for _, admin := range k.Admins {
		if admin.AgeKey != "" {
			return true
		}
	}
	return false
}

// CheckRemoval refuses to take the admin out of the settings when no other admin holds an age key, unless the admin
// surely holds none. It says whether the admin may hold one. Nothing else in an entry counts.
func CheckRemoval(settings *yamledit.Node, name string) (mayDecrypt bool, err error) {
	var file struct {
		Admins map[string]any `yaml:"admins"`
	}
	if err := settings.Decode(&file); err != nil {
		return false, fmt.Errorf("%s: %w", File, err)
	}
	key, readable := entryAgeKey(file.Admins[name])
	if readable && (key == nil || key == "") {
		return false, nil
	}
	for other, entry := range file.Admins {
		held, _ := entryAgeKey(entry)
		if text, _ := held.(string); other != name && text != "" {
			return true, nil
		}
	}
	if !readable {
		return true, fmt.Errorf("can't tell whether %s has an age key, and no other admin has one: correct admins.%s in %s first", name, name, File)
	}
	return true, fmt.Errorf("%s is the only admin with an age key: nobody could decrypt the project's secrets after", name)
}

// entryAgeKey is age_key of an admin's entry, and false when the entry is no mapping.
func entryAgeKey(entry any) (key any, readable bool) {
	switch fields := entry.(type) {
	case nil:
		return nil, true
	case map[string]any:
		return fields["age_key"], true
	case map[any]any: // a mapping with a key that is not text
		return fields["age_key"], true
	}
	return nil, false
}

// AdminSSHKey holds a validated project key and its owner.
type AdminSSHKey struct {
	Name, Data string
	Public     ssh.PublicKey
}

// SSHProblems lists the admins' invalid SSH keys, in admin order.
func (k Keys) SSHProblems() []string {
	_, problems := k.adminSSHKeys()
	return problems
}

// AdminSSHKeys returns all configured SSH keys in admin order or refuses the whole set.
func AdminSSHKeys(root string) ([]AdminSSHKey, error) {
	have, err := ReadSettings(root)
	if err != nil {
		return nil, errors.New("cannot read settings in autark8s.yaml" + topology.NearLine(errors.Unwrap(err)))
	}
	for name, admin := range have.Admins {
		if admin.SSHKey != "" && !adminName.MatchString(name) {
			return nil, errors.New("invalid admin name in autark8s.yaml")
		}
	}
	keys, problems := have.adminSSHKeys()
	if len(problems) > 0 {
		return nil, errors.New(strings.Join(problems, "\n"))
	}
	if len(keys) == 0 {
		return nil, errors.New("no admin has an SSH key")
	}
	return keys, nil
}

func (k Keys) adminSSHKeys() ([]AdminSSHKey, []string) {
	var keys []AdminSSHKey
	owners := map[string]string{}
	var problems []string
	for _, name := range slices.Sorted(maps.Keys(k.Admins)) {
		key := k.Admins[name].SSHKey
		if key == "" {
			continue
		}
		parsed, pub, err := parseAdminKey(key)
		var owner string
		if err == nil {
			blob := string(pub.Marshal())
			owner = owners[blob]
			if owner == "" {
				owners[blob] = name
			}
		}
		switch {
		case err != nil:
			problems = append(problems, fmt.Sprintf("%s: %v", name, err))
		case parsed != key:
			problems = append(problems, fmt.Sprintf("%s: the key has more than its type and data, such as a comment", name))
		case owner != "":
			problems = append(problems, fmt.Sprintf("%s: same SSH key as %s", name, owner))
		default:
			keys = append(keys, AdminSSHKey{name, key, pub})
		}
	}
	return keys, problems
}

// PostQuantum says whether the age recipient is of a post-quantum key; any other is of a classic one.
func PostQuantum(recipient string) bool { return strings.HasPrefix(recipient, "age1pq1") }

// ageRecipient returns why the text is not an age recipient.
func ageRecipient(recipient string) error {
	_, err := parseAgeRecipient(recipient)
	return err
}

// parseAgeRecipient reads an age recipient: an X25519 or hybrid post-quantum public key.
func parseAgeRecipient(recipient string) (age.Recipient, error) {
	if PostQuantum(recipient) {
		return age.ParseHybridRecipient(recipient)
	}
	return age.ParseX25519Recipient(recipient)
}

// AgeProblems lists what is wrong with the age keys, one line per admin or cluster that holds one, clusters first:
// a key that does not parse, or another holder has.
func (k Keys) AgeProblems() []string {
	owners := ageOwners(k)
	var holders []holder
	for _, name := range slices.Sorted(maps.Keys(k.Clusters)) {
		holders = append(holders, clusterHolder(name))
	}
	for _, name := range slices.Sorted(maps.Keys(k.Admins)) {
		holders = append(holders, adminHolder(name))
	}
	var problems []string
	for _, h := range holders {
		key, ok := owners.key[h]
		if !ok {
			continue
		}
		owner, _ := owners.owner(key)
		switch err := ageRecipient(key); {
		case err != nil:
			problems = append(problems, fmt.Sprintf("%s: the key is not an age recipient: %v", h, err))
		case owner != h:
			problems = append(problems, fmt.Sprintf("%s: %s too", h, heldBy(owner)))
		}
	}
	return problems
}

// AgeRecipients are the admins' age keys, to encrypt to. It refuses to leave nobody who could decrypt.
func (k Keys) AgeRecipients() ([]age.Recipient, error) {
	var recipients []age.Recipient
	for _, name := range slices.Sorted(maps.Keys(k.Admins)) {
		key := k.Admins[name].AgeKey
		if key == "" {
			continue
		}
		recipient, err := parseAgeRecipient(key)
		if err != nil {
			return nil, fmt.Errorf("the age key of %s in %s: %w", name, File, err)
		}
		recipients = append(recipients, recipient)
	}
	if len(recipients) == 0 {
		return nil, fmt.Errorf("no admin in %s has an age key, so nobody could decrypt it: give one with `autark8s admin add <name> --age <key>`", File)
	}
	return recipients, nil
}
