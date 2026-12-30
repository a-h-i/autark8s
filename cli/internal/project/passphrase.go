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

// Passphrase is a host's LUKS passphrase to be made: Created makes the host's secrets file, Added adds the key to it, Replaced
// replaces the one there, and Kept leaves it.
type Passphrase struct {
	Path   string
	Status string

	host string
	was  []byte // the file as it was planned from, or nil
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

// PlanPassphrase plans a random LUKS passphrase for the host, for one that has none or, with replace, for any. It changes nothing.
func PlanPassphrase(root, host string, replace bool) (Passphrase, error) {
	if err := topology.CheckName(topology.HostKind, host); err != nil {
		return Passphrase{}, err
	}
	rel := HostVarsSecrets(host)
	p := Passphrase{Path: filepath.Join(root, rel), host: host}
	raw, err := os.ReadFile(p.Path)
	if errors.Is(err, fs.ErrNotExist) {
		p.Status = PassphraseCreated
		return p, nil
	}
	if err != nil {
		return p, err
	}
	vars, err := secretKeys(raw)
	if err != nil {
		return p, fmt.Errorf("%s: invalid YAML%s", rel, topology.NearLine(err))
	}
	p.was = raw
	switch _, ok := vars[passphraseKey]; {
	case !ok:
		p.Status = PassphraseAdded
	case replace:
		p.Status = PassphraseReplaced
	default:
		p.Status = PassphraseKept
	}
	return p, nil
}

// Stage makes the host's encrypted variables ready with a new passphrase. One that is Kept has none.
func (p Passphrase) Stage(ctx context.Context, env tool.Env) (secrets.Staged, error) {
	passphrase, err := luksPassphrase()
	if err != nil {
		return secrets.Staged{}, err
	}
	rel, field := HostVarsSecrets(p.host), secrets.Field{Key: []string{passphraseKey}, Value: passphrase}
	var staged secrets.Staged
	if p.Status == PassphraseCreated {
		staged, err = secrets.StageNew(ctx, env, rel, map[string]string{passphraseKey: passphrase}, field)
	} else {
		staged, err = secrets.Stage(ctx, env, rel, p.was, field)
	}
	if err != nil {
		return staged, fmt.Errorf("%w: the passphrase is encrypted to the admins' age keys; with none, add one with autark8s admin add <name> --age <key>", err)
	}
	return staged, nil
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

// secretKeys is the content of an encrypted file, whose values stay encrypted.
func secretKeys(raw []byte) (map[string]any, error) {
	file, err := yamledit.Parse(raw)
	if err != nil {
		return nil, err
	}
	var keys map[string]any
	return keys, file.Docs()[0].Decode(&keys)
}

// luksPassphrase is 64 random bytes as hex.
func luksPassphrase() (string, error) {
	b := make([]byte, 64)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
