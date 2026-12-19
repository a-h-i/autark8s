// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package entail

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/secrets"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// tsig is the ADI bridge's TSIG keys, one per provider, in a Secret adi-bridge-tsig in each namespace that uses them:
// the bridge's, external-dns, and the DNS-01 solver's, cert-manager. Both files hold the same keys.
type tsig struct {
	files []tsigFile
	// providers are the providers whose key some file lacks.
	providers []string
}

type tsigFile struct {
	rel, namespace string
	// keys are the providers whose key the file holds; exists says the file does.
	keys   []string
	exists bool
}

// readTSIG finds the keys the TSIG files in the controllers and configs folders lack for providers, without decrypting
// them: sops leaves keys in clear.
func readTSIG(root, controllers, configs string, providers []DNSProvider) (tsig, error) {
	t := tsig{}
	if len(providers) == 0 {
		return t, nil
	}
	for _, f := range []struct{ folder, namespace string }{{controllers, bridgeNamespace}, {configs, "cert-manager"}} {
		file := tsigFile{rel: path.Join(f.folder, TSIGFile), namespace: f.namespace}
		raw, err := os.ReadFile(filepath.Join(root, file.rel))
		switch {
		case errors.Is(err, os.ErrNotExist):
		case err != nil:
			return t, err
		default:
			var secret struct {
				StringData map[string]any `yaml:"stringData"`
			}
			if err := yaml.Unmarshal(raw, &secret); err != nil {
				return t, fmt.Errorf("%s: %w", file.rel, err)
			}
			file.exists = true
			for key := range secret.StringData {
				file.keys = append(file.keys, key)
			}
		}
		t.files = append(t.files, file)
	}
	for _, p := range providers {
		if slices.ContainsFunc(t.files, func(f tsigFile) bool { return !slices.Contains(f.keys, p.Name) }) {
			t.providers = append(t.providers, p.Name)
		}
	}
	return t, nil
}

// changes are the files write creates or changes.
func (t tsig) changes() []Change {
	var changes []Change
	for _, f := range t.files {
		if slices.ContainsFunc(t.providers, func(p string) bool { return !slices.Contains(f.keys, p) }) {
			action := Update
			if !f.exists {
				action = Create
			}
			changes = append(changes, Change{Path: f.rel, Action: action, secret: true})
		}
	}
	return changes
}

// write gives each file the keys it lacks: a file that doesn't exist is made encrypted, which needs no age key; a key added
// to a file that exists needs one. A key one file holds is copied into the other, so both stay the same.
func (t tsig) write(ctx context.Context, env tool.Env) error {
	if len(t.providers) == 0 {
		return nil
	}
	values := map[string]string{}
	for _, p := range t.providers {
		value, err := t.held(ctx, env, p)
		if err != nil {
			return err
		}
		values[p] = value
	}
	for _, f := range t.files {
		if !f.exists {
			if err := f.create(ctx, env, values); err != nil {
				return err
			}
			continue
		}
		for _, p := range t.providers {
			if slices.Contains(f.keys, p) {
				continue
			}
			if err := secrets.Set(ctx, env, f.rel, values[p], "stringData", p); err != nil {
				return err
			}
		}
	}
	return nil
}

// held is the provider's key from the file that holds it, or a new one when none does.
func (t tsig) held(ctx context.Context, env tool.Env, provider string) (string, error) {
	for _, f := range t.files {
		if slices.Contains(f.keys, provider) {
			value, err := secrets.Value(ctx, env, f.rel, "stringData", provider)
			if err != nil {
				return "", fmt.Errorf("copy %s's TSIG key from %s into %s: %w; if your age key is missing, run again with it, or delete both files for new keys", provider, f.rel, t.other(f.rel), err)
			}
			return strings.TrimSpace(string(value)), nil
		}
	}
	key := make([]byte, 64)
	if _, err := rand.Read(key); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(key), nil
}

// other is the TSIG file that is not rel.
func (t tsig) other(rel string) string {
	for _, f := range t.files {
		if f.rel != rel {
			return f.rel
		}
	}
	return rel
}

// create writes the Secret with values, encrypted by the project's rule for its path.
func (f tsigFile) create(ctx context.Context, env tool.Env, values map[string]string) error {
	plain, err := yaml.Marshal(struct {
		APIVersion string            `yaml:"apiVersion"`
		Kind       string            `yaml:"kind"`
		Metadata   map[string]string `yaml:"metadata"`
		StringData map[string]string `yaml:"stringData"`
	}{"v1", "Secret", map[string]string{"name": tsigSecret, "namespace": f.namespace}, values})
	if err != nil {
		return err
	}
	encrypted, err := secrets.Encrypt(ctx, env, f.rel, plain)
	if err != nil {
		return err
	}
	file := filepath.Join(env.Root(), f.rel)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return os.WriteFile(file, encrypted, 0o644)
}
