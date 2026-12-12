// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package project

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"filippo.io/age"
	"golang.org/x/crypto/ssh"
	"gopkg.in/yaml.v3"
)

var adminName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._@-]{0,63}$`)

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

// publicKey returns an SSH public key as its type and data, without its comment.
func publicKey(key string) (string, error) {
	fields := strings.Fields(key)
	if len(fields) < 2 {
		return "", fmt.Errorf("an SSH public key is its type and its data, as in a .pub file")
	}
	kind, data := fields[0], fields[1]
	if !sshKeyTypes[kind] {
		return "", fmt.Errorf("%q is not a kind of SSH public key this takes", kind)
	}
	if _, _, _, _, err := ssh.ParseAuthorizedKey([]byte(kind + " " + data)); err != nil {
		return "", fmt.Errorf("the key's data is not a %s key: %w", kind, err)
	}
	return kind + " " + data, nil
}

// keyOrFile returns the public key that is given itself or as the file that holds it. A file's name
// gets .pub when it lacks it, so the private key beside it is never read.
func keyOrFile(given string) (string, error) {
	if len(strings.Fields(given)) != 1 {
		return publicKey(given)
	}
	path := given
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

// AddAdminSSHKey sets admins.<name>.ssh_key in the project file of the project at root to the public
// key, given itself or as its file, and says whether the file changed: an admin who has this key
// changes nothing.
func AddAdminSSHKey(root, name, key string) (bool, error) {
	if !adminName.MatchString(name) {
		return false, fmt.Errorf("the name %q must be letters, digits, dots, dashes, underscores or @, at most 64", name)
	}
	key, err := keyOrFile(key)
	if err != nil {
		return false, err
	}
	have, err := ReadSettings(root)
	if err != nil {
		return false, err
	}
	for other, a := range have.Admins {
		switch {
		case other == name && a.SSHKey == key:
			return false, nil
		case other == name && a.SSHKey != "":
			return false, fmt.Errorf("%s has another SSH key in %s: remove it there first, or give this key a name of its own", name, File)
		case other != name && a.SSHKey == key:
			return false, fmt.Errorf("this key is %s's in %s", other, File)
		}
	}
	return true, setValue(root, []string{"admins", name, "ssh_key"}, key)
}

// CheckAdminSSHKeys returns what is wrong with the admins' SSH keys in the project file of the project
// at root, one line per admin, by name: a key that does not parse, has a comment, or another admin has.
func CheckAdminSSHKeys(root string) ([]string, error) {
	have, err := ReadSettings(root)
	if err != nil {
		return nil, err
	}
	names := slices.Sorted(maps.Keys(have.Admins))
	owner := map[string]string{}
	var problems []string
	for _, name := range names {
		key := have.Admins[name].SSHKey
		if key == "" {
			continue
		}
		parsed, err := publicKey(key)
		switch {
		case err != nil:
			problems = append(problems, fmt.Sprintf("%s: %v", name, err))
		case parsed != key:
			problems = append(problems, fmt.Sprintf("%s: the key has more than its type and data, such as a comment", name))
		case owner[parsed] != "":
			problems = append(problems, fmt.Sprintf("%s: the key is %s's too", name, owner[parsed]))
		default:
			owner[parsed] = name
		}
	}
	return problems, nil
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

// CheckAdminAgeKeys returns what is wrong with the admins' age keys in the project file of the project
// at root, one line per admin, by name: a key that does not parse, or another admin or a cluster has.
func CheckAdminAgeKeys(root string) ([]string, error) {
	have, err := ReadSettings(root)
	if err != nil {
		return nil, err
	}
	cluster := map[string]string{}
	for name, c := range have.Clusters {
		cluster[c.AgeKey] = name
	}
	owner := map[string]string{}
	var problems []string
	for _, name := range slices.Sorted(maps.Keys(have.Admins)) {
		key := have.Admins[name].AgeKey
		if key == "" {
			continue
		}
		switch err := ageRecipient(key); {
		case err != nil:
			problems = append(problems, fmt.Sprintf("%s: the key is not an age recipient: %v", name, err))
		case owner[key] != "":
			problems = append(problems, fmt.Sprintf("%s: the key is %s's too", name, owner[key]))
		case cluster[key] != "":
			problems = append(problems, fmt.Sprintf("%s: the key is the %s cluster's too", name, cluster[key]))
		default:
			owner[key] = name
		}
	}
	return problems, nil
}

// AddAdminAgeKey sets admins.<name>.age_key in the project file of the project at root to the age
// recipient, and says whether the file changed: an admin who has this recipient changes nothing.
func AddAdminAgeKey(root, name, recipient string) (bool, error) {
	if !adminName.MatchString(name) {
		return false, fmt.Errorf("the name %q must be letters, digits, dots, dashes, underscores or @, at most 64", name)
	}
	if err := ageRecipient(recipient); err != nil {
		return false, fmt.Errorf("not an age recipient, as `age-keygen -y` prints it: %w", err)
	}
	have, err := ReadSettings(root)
	if err != nil {
		return false, err
	}
	for other, a := range have.Admins {
		switch {
		case other == name && a.AgeKey == recipient:
			return false, nil
		case other == name && a.AgeKey != "":
			return false, fmt.Errorf("%s has another age key in %s: remove the admin first, as the old key must stop decrypting", name, File)
		case other != name && a.AgeKey == recipient:
			return false, fmt.Errorf("this key is %s's in %s", other, File)
		}
	}
	for cluster, c := range have.Clusters {
		if c.AgeKey == recipient {
			return false, fmt.Errorf("this key is the %s cluster's in %s", cluster, File)
		}
	}
	return true, setValue(root, []string{"admins", name, "age_key"}, recipient)
}

// RemoveAdmin removes admins.<name> from the project file of the project at root, and says whether
// the admin had an age key. The last admin with an age key stays: nobody could decrypt after.
func RemoveAdmin(root, name string) (bool, error) {
	have, err := ReadSettings(root)
	if err != nil {
		return false, err
	}
	admin, ok := have.Admins[name]
	if !ok {
		return false, fmt.Errorf("%s has no admin %s", File, name)
	}
	if admin.AgeKey != "" {
		others := 0
		for other, a := range have.Admins {
			if other != name && a.AgeKey != "" {
				others++
			}
		}
		if others == 0 {
			return false, fmt.Errorf("%s is the only admin with an age key: nobody could decrypt the project's secrets after", name)
		}
	}
	return admin.AgeKey != "", editProject(root, func(file *yaml.Node) error {
		admins, err := child(file, "admins", File)
		if err != nil {
			return err
		}
		for i := 0; i+1 < len(admins.Content); i += 2 {
			if admins.Content[i].Value == name {
				admins.Content = append(admins.Content[:i], admins.Content[i+2:]...)
				break
			}
		}
		return nil
	})
}

// SetClusterAgeKey sets clusters.<cluster>.age_key in the project file of the project at root to the
// cluster's age recipient, and says whether the file changed.
func SetClusterAgeKey(root, cluster, recipient string) (bool, error) {
	if _, err := os.Stat(filepath.Join(root, "topology", "clusters", cluster+".yaml")); err != nil {
		return false, fmt.Errorf("the project has no cluster %s (topology/clusters/%s.yaml)", cluster, cluster)
	}
	if err := ageRecipient(recipient); err != nil {
		return false, fmt.Errorf("not an age recipient, as autark8s-cluster-key-init prints it: %w", err)
	}
	have, err := ReadSettings(root)
	if err != nil {
		return false, err
	}
	for other, c := range have.Clusters {
		switch {
		case other == cluster && c.AgeKey == recipient:
			return false, nil
		case other == cluster && c.AgeKey != "":
			return false, fmt.Errorf("the %s cluster has another age key in %s: a cluster's key is replaced by hand, with its secrets", cluster, File)
		case other != cluster && c.AgeKey == recipient:
			return false, fmt.Errorf("this key is the %s cluster's in %s", other, File)
		}
	}
	for admin, a := range have.Admins {
		if a.AgeKey == recipient {
			return false, fmt.Errorf("this key is %s's in %s", admin, File)
		}
	}
	return true, setValue(root, []string{"clusters", cluster, "age_key"}, recipient)
}

// setValue sets the value at the path of mappings in the project file, making the mappings it lacks.
func setValue(root string, path []string, value string) error {
	return editProject(root, func(file *yaml.Node) error { return setIn(file, path, value) })
}

// setIn sets the value at the path of mappings under the mapping, making the mappings it lacks.
func setIn(file *yaml.Node, path []string, value string) error {
	at := file
	for _, key := range path[:len(path)-1] {
		next, err := child(at, key, File)
		if err != nil {
			return err
		}
		at = next
	}
	last := path[len(path)-1]
	for i := 0; i+1 < len(at.Content); i += 2 {
		if at.Content[i].Value == last {
			at.Content[i+1] = &yaml.Node{Kind: yaml.ScalarNode, Value: value}
			return nil
		}
	}
	at.Style = 0
	at.Content = append(at.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: last}, &yaml.Node{Kind: yaml.ScalarNode, Value: value})
	return nil
}

// editProject changes the project file of the project at root, keeping its comments.
func editProject(root string, change func(file *yaml.Node) error) error {
	path := filepath.Join(root, File)
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if len(doc.Content) == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}}
	}
	if doc.Content[0].Kind != yaml.MappingNode {
		return fmt.Errorf("%s is not a mapping", path)
	}
	if err := change(doc.Content[0]); err != nil {
		return err
	}
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return err
	}
	if err := enc.Close(); err != nil {
		return err
	}
	return os.WriteFile(path, out.Bytes(), 0o644)
}

// child returns the mapping under key in the mapping, made empty when the mapping lacks it.
func child(m *yaml.Node, key, path string) (*yaml.Node, error) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value != key {
			continue
		}
		if m.Content[i+1].Kind != yaml.MappingNode {
			return nil, fmt.Errorf("%s: %s is not a mapping", path, key)
		}
		return m.Content[i+1], nil
	}
	n := &yaml.Node{Kind: yaml.MappingNode}
	m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, n)
	return n, nil
}
