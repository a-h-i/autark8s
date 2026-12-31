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

	"github.com/a-h-i/autark8s/cli/internal/project"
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
	// keys are the providers whose key the file holds.
	keys []string
	// was is the file as it was read, or nil when there is none.
	was []byte
}

// readTSIG finds the keys the TSIG files in the controllers and configs folders lack for providers, without decrypting
// them: sops leaves keys in clear.
func readTSIG(root, controllers, configs string, providers []DNSProvider) (tsig, error) {
	t := tsig{}
	if len(providers) == 0 {
		return t, nil
	}
	for _, f := range []struct{ folder, namespace string }{{controllers, project.DNSNamespace}, {configs, "cert-manager"}} {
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
			if err := decode(raw, &secret); err != nil {
				return t, fmt.Errorf("%s: %w", file.rel, err)
			}
			file.was = raw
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

// changes are the files stage makes ready.
func (t tsig) changes() []Change {
	var changes []Change
	for _, f := range t.files {
		if slices.ContainsFunc(t.providers, func(p string) bool { return !slices.Contains(f.keys, p) }) {
			action := Update
			if f.was == nil {
				action = Create
			}
			changes = append(changes, Change{Path: f.rel, Action: action, secret: true})
		}
	}
	return changes
}

// stage makes ready each file with the keys it lacks: a file that doesn't exist is made encrypted, which needs no age key; a key
// added to a file that exists needs one. A key one file holds is copied into the other, so both stay the same.
func (t tsig) stage(ctx context.Context, env tool.Env) ([]secrets.Staged, error) {
	values := map[string]string{}
	for _, p := range t.providers {
		value, err := t.held(ctx, env, p)
		if err != nil {
			return nil, err
		}
		values[p] = value
	}
	var staged []secrets.Staged
	for _, f := range t.files {
		var fields []secrets.Field
		for _, p := range t.providers {
			if !slices.Contains(f.keys, p) {
				fields = append(fields, secrets.Field{Key: []string{"stringData", p}, Value: values[p]})
			}
		}
		if len(fields) == 0 {
			continue
		}
		s, err := f.stage(ctx, env, values, fields)
		if err != nil {
			return staged, err
		}
		staged = append(staged, s)
	}
	return staged, nil
}

// stage makes ready the Secret with values when there is none, encrypted by the project's rule for its path, or with the fields added.
func (f tsigFile) stage(ctx context.Context, env tool.Env, values map[string]string, fields []secrets.Field) (secrets.Staged, error) {
	if f.was == nil {
		return stageSecret(ctx, env, f.rel, f.namespace, tsigSecret, "", values)
	}
	return secrets.Stage(ctx, env, f.rel, f.was, fields...)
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
