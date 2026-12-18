// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/secrets"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// TSIG is the ADI bridge's TSIG keys, one per provider, in a Secret adi-bridge-tsig in each namespace that uses them:
// the bridge's, external-dns, and the DNS-01 solver's, cert-manager. Both files hold the same keys.
type TSIG struct {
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

// ReadTSIG finds the keys the cluster's TSIG files lack for providers, without decrypting them: sops leaves keys in clear.
func ReadTSIG(root, cluster string, providers []string) (TSIG, error) {
	t := TSIG{}
	if len(providers) == 0 {
		return t, nil
	}
	for _, f := range []struct{ layer, namespace string }{{"controllers", "external-dns"}, {"configs", "cert-manager"}} {
		file := tsigFile{rel: path.Join("kubernetes", cluster, f.layer, entail.TSIGFile), namespace: f.namespace}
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
		if slices.ContainsFunc(t.files, func(f tsigFile) bool { return !slices.Contains(f.keys, p) }) {
			t.providers = append(t.providers, p)
		}
	}
	return t, nil
}

// Paths are the files Write creates or changes.
func (t TSIG) Paths() []string {
	var paths []string
	for _, f := range t.files {
		if slices.ContainsFunc(t.providers, func(p string) bool { return !slices.Contains(f.keys, p) }) {
			paths = append(paths, f.rel)
		}
	}
	return paths
}

// Write gives each file the keys it lacks: a file that doesn't exist is made encrypted, which needs no age key; a key added
// to a file that exists needs one. A key one file holds is copied into the other, so both stay the same.
func (t TSIG) Write(ctx context.Context, env tool.Env, out io.Writer) error {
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
			fmt.Fprintf(out, "create %s\n", f.rel)
			continue
		}
		changed := false
		for _, p := range t.providers {
			if slices.Contains(f.keys, p) {
				continue
			}
			if err := secrets.Set(ctx, env, f.rel, values[p], "stringData", p); err != nil {
				return err
			}
			changed = true
		}
		if changed {
			fmt.Fprintf(out, "change %s\n", f.rel)
		}
	}
	return nil
}

// held is the provider's key from the file that holds it, or a new one when none does.
func (t TSIG) held(ctx context.Context, env tool.Env, provider string) (string, error) {
	for _, f := range t.files {
		if slices.Contains(f.keys, provider) {
			value, err := secrets.Value(ctx, env, f.rel, "stringData", provider)
			return strings.TrimSpace(string(value)), err
		}
	}
	key := make([]byte, 64)
	if _, err := rand.Read(key); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(key), nil
}

// create writes the Secret with values, encrypted by the project's rule for its path.
func (f tsigFile) create(ctx context.Context, env tool.Env, values map[string]string) error {
	plain, err := yaml.Marshal(struct {
		APIVersion string            `yaml:"apiVersion"`
		Kind       string            `yaml:"kind"`
		Metadata   map[string]string `yaml:"metadata"`
		StringData map[string]string `yaml:"stringData"`
	}{"v1", "Secret", map[string]string{"name": "adi-bridge-tsig", "namespace": f.namespace}, values})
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
