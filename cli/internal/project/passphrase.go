// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/secrets"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// passphraseKey is the host variable that holds a host's LUKS passphrase.
const passphraseKey = "luks_passphrase"

// Passphrase says what HostPassphrase or NewPassphrase did: Created the host's secrets file, Added the key to it,
// Replaced the one there, or Kept it.
type Passphrase struct {
	Path   string
	Status string
}

// The statuses of a Passphrase.
const (
	PassphraseCreated  = "created"
	PassphraseAdded    = "added"
	PassphraseReplaced = "replaced"
	PassphraseKept     = "kept"
)

// HostVarsSecrets is the path of the host's encrypted host variables, relative to the project's root.
func HostVarsSecrets(host string) string {
	return filepath.Join("ansible", "inventory", "host_vars", host+".sops.yaml")
}

// PlanNewPassphrase says what NewPassphrase would do for the host, and changes nothing.
func PlanNewPassphrase(root, host string) (Passphrase, error) {
	p, _, err := planPassphrase(root, host, true)
	return p, err
}

// CheckPassphrasesCommitted fails, naming the files, when NewPassphrase would replace a passphrase git's last commit lacks.
func CheckPassphrasesCommitted(root string, hosts []string) error {
	var replaced, uncommitted []string
	for _, h := range hosts {
		planned, rel, err := planPassphrase(root, h, true)
		if err != nil {
			return err
		}
		if planned.Status == PassphraseReplaced {
			replaced = append(replaced, filepath.ToSlash(rel))
		}
	}
	for _, rel := range replaced {
		ok, err := committed(root, rel)
		if err != nil {
			return fmt.Errorf("a real install replaces a host's LUKS passphrase, and git can't say that it is committed: keep the project in a git repository and commit %s, then install again: %w", strings.Join(replaced, " "), err)
		}
		if !ok {
			uncommitted = append(uncommitted, rel)
		}
	}
	if len(uncommitted) == 0 {
		return nil
	}
	return fmt.Errorf("a real install replaces a host's LUKS passphrase, and only git's history keeps the one before, such as the one a failed install made: commit %s, then install again", strings.Join(uncommitted, " "))
}

// HostPassphrase gives the host a random LUKS passphrase in its encrypted host variables unless it has one.
func HostPassphrase(root, host string) (Passphrase, error) {
	return writePassphrase(root, host, false)
}

// NewPassphrase gives the host a new random LUKS passphrase in its encrypted host variables, replacing the one it has.
func NewPassphrase(root, host string) (Passphrase, error) {
	return writePassphrase(root, host, true)
}

// ReadPassphrase decrypts the host's LUKS passphrase.
func ReadPassphrase(root, host string) ([]byte, error) {
	if err := checkName(host); err != nil {
		return nil, err
	}
	rel := HostVarsSecrets(host)
	if _, err := os.Stat(filepath.Join(root, rel)); err != nil {
		return nil, fmt.Errorf("no passphrase for %s: %s", host, rel)
	}
	return secrets.Value(context.Background(), tool.For(root), rel, passphraseKey)
}

func writePassphrase(root, host string, replace bool) (Passphrase, error) {
	planned, rel, err := planPassphrase(root, host, replace)
	if err != nil || planned.Status == PassphraseKept {
		return planned, err
	}
	done := Passphrase{Path: planned.Path}
	passphrase, err := luksPassphrase()
	if err != nil {
		return done, err
	}
	if planned.Status == PassphraseCreated {
		plain, err := yaml.Marshal(map[string]string{passphraseKey: passphrase})
		if err != nil {
			return done, err
		}
		encrypted, err := secrets.Encrypt(root, rel, plain)
		if err != nil {
			return done, noPassphrase(err)
		}
		if err := writeNew(planned.Path, encrypted); err != nil {
			return done, err
		}
	} else if err := secrets.Set(root, rel, passphraseKey, passphrase); err != nil {
		return done, noPassphrase(err)
	}
	return planned, nil
}

// planPassphrase reads the host's secrets file: Created when there is none, Added when it lacks the key, and else
// Replaced when replace is set, Kept when not.
func planPassphrase(root, host string, replace bool) (Passphrase, string, error) {
	if err := checkName(host); err != nil {
		return Passphrase{}, "", err
	}
	rel := HostVarsSecrets(host)
	p := Passphrase{Path: filepath.Join(root, rel)}
	raw, err := os.ReadFile(p.Path)
	if errors.Is(err, fs.ErrNotExist) {
		p.Status = PassphraseCreated
		return p, rel, nil
	}
	if err != nil {
		return p, rel, err
	}
	var vars map[string]any
	if err := yaml.Unmarshal(raw, &vars); err != nil {
		return p, rel, fmt.Errorf("%s: %w", rel, err)
	}
	switch _, ok := vars[passphraseKey]; {
	case !ok:
		p.Status = PassphraseAdded
	case replace:
		p.Status = PassphraseReplaced
	default:
		p.Status = PassphraseKept
	}
	return p, rel, nil
}

// committed says whether git's last commit holds the file at rel as it is on disk, for an ignored file too.
func committed(root, rel string) (bool, error) {
	if _, err := git(root, "rev-parse", "--git-dir"); err != nil {
		return false, err
	}
	last, err := git(root, "rev-parse", "--verify", "--quiet", "HEAD:./"+rel)
	if err != nil {
		return false, nil
	}
	onDisk, err := git(root, "hash-object", "--", rel)
	return last == onDisk, err
}

// git runs git in root and returns its output; its error wraps no exec.ExitError, which main exits on without a message.
func git(root string, args ...string) (string, error) {
	var out, errOut strings.Builder
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %v: %s", args[0], err, strings.TrimSpace(errOut.String()))
	}
	return strings.TrimSpace(out.String()), nil
}

func noPassphrase(err error) error {
	return fmt.Errorf("%w: the passphrase is encrypted to the admins' age keys; with none, add one with autark8s admin add <name> --age <key>", err)
}

// luksPassphrase is 64 random bytes as hex.
func luksPassphrase() (string, error) {
	b := make([]byte, 64)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
