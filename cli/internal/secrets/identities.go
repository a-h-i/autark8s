// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package secrets

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"filippo.io/age"

	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// Identities are the person's age keys, from every place where sops looks for them. A key of another kind than an admin's
// recipient can have, such as a plugin's, is left out.
func Identities(ctx context.Context, env tool.Env) ([]age.Identity, error) {
	texts := []string{env.Get("SOPS_AGE_KEY")}
	places := []string{"SOPS_AGE_KEY", "SOPS_AGE_KEY_FILE", "SOPS_AGE_KEY_CMD"}
	var faults []error
	var files []string
	if file := env.Get("SOPS_AGE_KEY_FILE"); file != "" {
		files = append(files, file)
	}
	if config := configDir(env); config != "" {
		file := filepath.Join(config, "sops", "age", "keys.txt")
		files, places = append(files, file), append(places, file)
	}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil && !(errors.Is(err, os.ErrNotExist) && file != env.Get("SOPS_AGE_KEY_FILE")) {
			faults = append(faults, err)
		}
		texts = append(texts, string(raw))
	}
	if command := env.Get("SOPS_AGE_KEY_CMD"); command != "" {
		out, err := env.Output(ctx, nil, "sh", "-c", command)
		if err != nil {
			faults = append(faults, fmt.Errorf("SOPS_AGE_KEY_CMD: %w", err))
		}
		texts = append(texts, string(out))
	}
	var found []age.Identity
	for _, text := range texts {
		for line := range strings.Lines(text) {
			if strings.HasPrefix(line, "#") {
				continue
			}
			for word := range strings.FieldsSeq(line) {
				if identity := identity(word); identity != nil {
					found = append(found, identity)
				}
			}
		}
	}
	if len(found) == 0 {
		return nil, errors.Join(append([]error{fmt.Errorf("found no age key of yours. Looked where sops does: %s", strings.Join(places, ", "))}, faults...)...)
	}
	return found, nil
}

// identity is the age key that the word is, or nil.
func identity(word string) age.Identity {
	if key, err := age.ParseX25519Identity(word); err == nil {
		return key
	}
	if key, err := age.ParseHybridIdentity(word); err == nil {
		return key
	}
	return nil
}

// configDir is the folder where sops looks for its own.
func configDir(env tool.Env) string {
	if dir := env.Get("XDG_CONFIG_HOME"); dir != "" {
		return dir
	}
	home := env.Get("HOME")
	if home == "" {
		return ""
	}
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Application Support")
	}
	return filepath.Join(home, ".config")
}
