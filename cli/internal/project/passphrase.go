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
	"path/filepath"

	"github.com/a-h-i/autark8s/cli/internal/secrets"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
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

// HostPassphrase gives the host a random LUKS passphrase in its encrypted host variables unless it has one.
func HostPassphrase(ctx context.Context, env tool.Env, host string) (Passphrase, error) {
	return writePassphrase(ctx, env, host, false)
}

// NewPassphrase gives the host a new random LUKS passphrase in its encrypted host variables, replacing the one it has.
func NewPassphrase(ctx context.Context, env tool.Env, host string) (Passphrase, error) {
	return writePassphrase(ctx, env, host, true)
}

// CheckPassphraseFile refuses a host that has no file for its LUKS passphrase; it decrypts nothing.
func CheckPassphraseFile(root, host string) error {
	if err := topology.CheckName(topology.HostKind, host); err != nil {
		return err
	}
	rel := HostVarsSecrets(host)
	if _, err := os.Stat(filepath.Join(root, rel)); err != nil {
		return fmt.Errorf("no passphrase for %s: %s", host, rel)
	}
	return nil
}

// ReadPassphrase decrypts the host's LUKS passphrase.
func ReadPassphrase(ctx context.Context, env tool.Env, host string) ([]byte, error) {
	if err := CheckPassphraseFile(env.Root(), host); err != nil {
		return nil, err
	}
	return secrets.Value(ctx, env, HostVarsSecrets(host), passphraseKey)
}

func writePassphrase(ctx context.Context, env tool.Env, host string, replace bool) (Passphrase, error) {
	planned, rel, err := planPassphrase(env.Root(), host, replace)
	if err != nil || planned.Status == PassphraseKept {
		return planned, err
	}
	done := Passphrase{Path: planned.Path}
	passphrase, err := luksPassphrase()
	if err != nil {
		return done, err
	}
	if planned.Status == PassphraseCreated {
		plain, err := yamledit.Marshal(map[string]string{passphraseKey: passphrase})
		if err != nil {
			return done, err
		}
		encrypted, err := secrets.Encrypt(ctx, env, rel, plain)
		if err != nil {
			return done, noPassphrase(err)
		}
		if err := writeNew(planned.Path, encrypted); err != nil {
			return done, err
		}
	} else if err := secrets.Set(ctx, env, rel, passphrase, passphraseKey); err != nil {
		return done, noPassphrase(err)
	}
	return planned, nil
}

// planPassphrase reads the host's secrets file: Created when there is none, Added when it lacks the key, and else
// Replaced when replace is set, Kept when not.
func planPassphrase(root, host string, replace bool) (Passphrase, string, error) {
	if err := topology.CheckName(topology.HostKind, host); err != nil {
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
	vars, err := secretKeys(raw)
	if err != nil {
		return p, rel, fmt.Errorf("%s: invalid YAML%s", rel, topology.NearLine(err))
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

// secretKeys is the content of an encrypted file, whose values stay encrypted.
func secretKeys(raw []byte) (map[string]any, error) {
	file, err := yamledit.Parse(raw)
	if err != nil {
		return nil, err
	}
	var keys map[string]any
	return keys, file.Docs()[0].Decode(&keys)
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
