// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package project

import (
	"context"
	"crypto/rsa"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"filippo.io/age"
	"golang.org/x/crypto/ssh"
	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/homepath"
	"github.com/a-h-i/autark8s/cli/internal/tool"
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

// AdminAdded says what AddAdmin did: whether each key changed the project file, and, when an age key was
// given, what bringing the secrets in line did.
type AdminAdded struct {
	SSHChanged, AgeChanged bool
	Secrets                SecretsSync
}

// AddAdmin sets the keys of admins.<name> in the project file of the project at root, and brings the
// secrets in line when an age key was given. Both keys are checked before either is written; an admin who has a
// key already changes nothing for it.
func AddAdmin(ctx context.Context, env tool.Env, name string, keys AdminKeys) (AdminAdded, error) {
	root := env.Root()
	var added AdminAdded
	if err := checkAdminName(name); err != nil {
		return added, err
	}
	if keys.SSH == "" && keys.Age == "" {
		return added, errors.New("give an SSH key or an age key")
	}
	if keys.SSH != "" {
		key, err := keyOrFile(keys.SSH)
		if err != nil {
			return added, err
		}
		keys.SSH = key
	}
	if keys.Age != "" {
		if err := CheckAdminAge(keys.Age); err != nil {
			return added, err
		}
	}
	have, err := ReadSettings(root)
	if err != nil {
		return added, err
	}
	me := adminHolder(name)
	if keys.SSH != "" {
		if added.SSHChanged, err = sshOwners(have).claim(me, sshIdentity(keys.SSH), sshHint); err != nil {
			return AdminAdded{}, err
		}
	}
	if keys.Age != "" {
		if added.AgeChanged, err = ageOwners(have).claim(me, keys.Age, ageHint); err != nil {
			return AdminAdded{}, err
		}
	}
	if added.SSHChanged || added.AgeChanged {
		err := editProject(root, func(file *yaml.Node) error {
			if added.SSHChanged {
				if err := setIn(file, []string{"admins", name, "ssh_key"}, keys.SSH); err != nil {
					return err
				}
			}
			if added.AgeChanged {
				return setIn(file, []string{"admins", name, "age_key"}, keys.Age)
			}
			return nil
		})
		if err != nil {
			return AdminAdded{}, err
		}
	}
	switch {
	case added.AgeChanged:
		added.Secrets, err = syncAfterChange(ctx, env)
	case keys.Age != "":
		added.Secrets, err = SyncSecrets(ctx, env)
	}
	return added, err
}

const (
	sshHint = "remove it there first, or give this key a name of its own"
	ageHint = "remove the admin first, as the old key must stop decrypting"
)

// AdminSSHKey holds a validated project key and its owner.
type AdminSSHKey struct {
	Name, Data string
	Public     ssh.PublicKey
}

// CheckAdminSSHKeys lists invalid stored keys in admin order.
func CheckAdminSSHKeys(root string) ([]string, error) {
	have, err := ReadSettings(root)
	if err != nil {
		return nil, err
	}
	_, problems := adminSSHKeys(have)
	return problems, nil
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
	keys, problems := adminSSHKeys(have)
	if len(problems) > 0 {
		return nil, errors.New(strings.Join(problems, "\n"))
	}
	if len(keys) == 0 {
		return nil, errors.New("no admin has an SSH key")
	}
	return keys, nil
}

func adminSSHKeys(have Settings) ([]AdminSSHKey, []string) {
	var keys []AdminSSHKey
	owners := map[string]string{}
	var problems []string
	for _, name := range slices.Sorted(maps.Keys(have.Admins)) {
		key := have.Admins[name].SSHKey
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

// ageRecipient returns why the text is not an age recipient: an X25519 or hybrid post-quantum public key.
func ageRecipient(recipient string) error {
	var err error
	if strings.HasPrefix(recipient, "age1pq1") {
		_, err = age.ParseHybridRecipient(recipient)
	} else {
		_, err = age.ParseX25519Recipient(recipient)
	}
	return err
}

// CheckAgeKeys returns what is wrong with the age keys in the project file of the project at root, one
// line per admin or cluster that holds one, clusters first: a key that does not parse, or another holder has.
func CheckAgeKeys(root string) ([]string, error) {
	have, err := ReadSettings(root)
	if err != nil {
		return nil, err
	}
	owners := ageOwners(have)
	var holders []holder
	for _, name := range slices.Sorted(maps.Keys(have.Clusters)) {
		holders = append(holders, clusterHolder(name))
	}
	for _, name := range slices.Sorted(maps.Keys(have.Admins)) {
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
	return problems, nil
}

// AdminRemoved says what RemoveAdmin did, also when it fails.
type AdminRemoved struct {
	// Removed says the admin left the project file.
	Removed bool
	// HadAgeKey says the admin it removed could decrypt the secrets.
	HadAgeKey bool
	Secrets   SecretsSync
}

// RemoveAdmin removes admins.<name> from the project file of the project at root, and brings the secrets in line with
// the file, also for a name it doesn't have, which finishes an interrupted removal and then fails.
// The last admin with an age key stays: nobody could decrypt after.
// A project where no admin has an age key has no secrets to bring in line.
func RemoveAdmin(ctx context.Context, env tool.Env, name string) (AdminRemoved, error) {
	root := env.Root()
	have, err := ReadSettings(root)
	if err != nil {
		return AdminRemoved{}, err
	}
	admin, ok := have.Admins[name]
	if !ok {
		missing := fmt.Errorf("%s has no admin %s: nobody was removed; its admins are %s", File, name, strings.Join(slices.Sorted(maps.Keys(have.Admins)), ", "))
		if len(have.Admins) == 0 {
			missing = fmt.Errorf("%s has no admins: nobody was removed", File)
		}
		if !anotherAdminHoldsAnAgeKey(ageOwners(have), name) {
			return AdminRemoved{}, missing
		}
		synced, err := SyncSecrets(ctx, env)
		if err != nil {
			missing = fmt.Errorf("%w; and its secrets can't be brought in line: %w", missing, err)
		}
		return AdminRemoved{Secrets: synced}, missing
	}
	if admin.AgeKey != "" && !anotherAdminHoldsAnAgeKey(ageOwners(have), name) {
		return AdminRemoved{}, fmt.Errorf("%s is the only admin with an age key: nobody could decrypt the project's secrets after", name)
	}
	if err := removeAdminEntry(root, name); err != nil {
		return AdminRemoved{}, err
	}
	removed := AdminRemoved{Removed: true, HadAgeKey: admin.AgeKey != ""}
	if !anotherAdminHoldsAnAgeKey(ageOwners(have), name) {
		return removed, nil
	}
	removed.Secrets, err = syncAfterChange(ctx, env)
	return removed, err
}

// removeAdminEntry writes the project file without admins.<name>, only when it then reads without the admin.
func removeAdminEntry(root, name string) error {
	path := filepath.Join(root, File)
	text, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	file, err := yamledit.Parse(text)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	file.Docs()[0].Get("admins", name).Remove()
	out, err := file.Bytes()
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	after, err := parseSettings(root, out)
	if err != nil {
		return err
	}
	if _, left := after.Admins[name]; left {
		return fmt.Errorf("%s: cannot remove admin %s from the file as it is written; nobody was removed", path, name)
	}
	return os.WriteFile(path, out, 0o644)
}

// anotherAdminHoldsAnAgeKey says whether an admin other than name holds an age key.
func anotherAdminHoldsAnAgeKey(owners keyOwners, name string) bool {
	for h := range owners.key {
		if !h.cluster && h.name != name {
			return true
		}
	}
	return false
}

// setIn sets the value at the path of mappings under the mapping, making the mappings it lacks.
func setIn(file *yaml.Node, path []string, value string) error {
	at := file
	for _, key := range path[:len(path)-1] {
		next, err := yamledit.EnsureMap(at, key)
		if err != nil {
			return err
		}
		at = next
	}
	last := path[len(path)-1]
	node := yamledit.Get(at, last)
	if node == nil {
		node = &yaml.Node{}
		at.Style = 0
		at.Content = append(at.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: last}, node)
	}
	node.SetString(value)
	return nil
}

// editProject changes the project file of the project at root, keeping its comments.
func editProject(root string, change func(file *yaml.Node) error) error {
	path := filepath.Join(root, File)
	return yamledit.Edit(path, func(docs []*yaml.Node) (bool, error) {
		err := changeSettings(docs[0], change)
		if errors.Is(err, errNotMapping) {
			return false, fmt.Errorf("%s %w", path, err)
		}
		if err != nil {
			return false, fmt.Errorf("%s: %w", File, err)
		}
		return true, nil
	})
}

var errNotMapping = errors.New("is not a mapping")

// changeSettings makes change to the mapping of the project file's document.
func changeSettings(doc *yaml.Node, change func(file *yaml.Node) error) error {
	if len(doc.Content) == 0 {
		doc.Content = []*yaml.Node{{Kind: yaml.MappingNode}}
	}
	if doc.Content[0].Kind != yaml.MappingNode {
		return errNotMapping
	}
	return change(doc.Content[0])
}
