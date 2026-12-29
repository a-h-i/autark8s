// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package secrets makes a project's secrets and runs the tools that encrypt them. A decrypted value stays in
// memory: it reaches a tool on stdin and comes back on stdout, never through a file or an argument.
package secrets

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// sopsConfig is the project's SOPS configuration, relative to its root.
const sopsConfig = ".sops.yaml"

// Encrypt returns plain, a YAML document, encrypted by the rule of the project's .sops.yaml that matches rel, the
// path it will have in the project.
func Encrypt(ctx context.Context, env tool.Env, rel string, plain []byte) ([]byte, error) {
	return encrypt(ctx, env, env.Output, rel, plain)
}

// EncryptWithoutStderr is Encrypt for a plain that must not be shown: its error holds nothing sops wrote.
func EncryptWithoutStderr(ctx context.Context, env tool.Env, rel string, plain []byte) ([]byte, error) {
	return encrypt(ctx, env, env.OutputWithoutStderr, rel, plain)
}

func encrypt(ctx context.Context, env tool.Env, output func(context.Context, []byte, string, ...string) ([]byte, error), rel string, plain []byte) ([]byte, error) {
	out, err := output(ctx, plain, "sops", "--config", filepath.Join(env.Root(), sopsConfig), "encrypt",
		"--filename-override", filepath.ToSlash(rel), "--input-type", "yaml", "--output-type", "yaml", "/dev/stdin")
	if err != nil {
		return nil, fmt.Errorf("encrypt %s: %w", rel, err)
	}
	return out, nil
}

// Set sets the value at key, a path from the top of the encrypted file at rel in the project; the value reaches sops on stdin.
func Set(ctx context.Context, env tool.Env, rel, value string, key ...string) error {
	path, err := keyPath(key)
	if err != nil {
		return err
	}
	quoted, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if _, err := env.Output(ctx, quoted, "sops", "--config", filepath.Join(env.Root(), sopsConfig), "set", "--value-stdin", filepath.ToSlash(rel), path); err != nil {
		return fmt.Errorf("set %s in %s: %w", strings.Join(key, "."), rel, err)
	}
	return nil
}

// keyPath is a path of keys as sops takes it: ["a"]["b"].
func keyPath(key []string) (string, error) {
	var path strings.Builder
	for _, k := range key {
		quoted, err := json.Marshal([]string{k})
		if err != nil {
			return "", err
		}
		path.Write(quoted)
	}
	return path.String(), nil
}

// Value decrypts one value of the encrypted file at rel in the project: key is the path to it, from the top.
func Value(ctx context.Context, env tool.Env, rel string, key ...string) ([]byte, error) {
	path, err := keyPath(key)
	if err != nil {
		return nil, err
	}
	out, err := env.Output(ctx, nil, "sops", "decrypt", "--extract", path, filepath.ToSlash(rel))
	if err != nil {
		return nil, fmt.Errorf("decrypt %s from %s: %w", strings.Join(key, "."), rel, err)
	}
	return out, nil
}

// Values decrypts the encrypted file at rel in the project, a mapping of strings, into memory.
func Values(ctx context.Context, env tool.Env, rel string) (map[string]string, error) {
	out, err := env.Output(ctx, nil, "sops", "decrypt", "--output-type", "json", filepath.ToSlash(rel))
	if err != nil {
		return nil, fmt.Errorf("decrypt %s: %w", rel, err)
	}
	var values map[string]string
	if err := json.Unmarshal(out, &values); err != nil {
		// The parser's error quotes its input, which is the secret.
		return nil, fmt.Errorf("decrypt %s: it is not a mapping of strings", rel)
	}
	return values, nil
}

// secretFiles lists the *.sops.yaml files git knows in the project, tracked or untracked but not ignored,
// relative to its root and sorted.
func secretFiles(ctx context.Context, env tool.Env) ([]string, error) {
	root := env.Root()
	out, err := env.Output(ctx, nil, "git", "-C", root, "ls-files", "-z", "--cached", "--others", "--exclude-standard",
		"--", "*.sops.yaml", "*.sops.yml")
	if err != nil {
		return nil, fmt.Errorf("list the secrets files with git in %s: %w", root, err)
	}
	var files []string
	for _, rel := range strings.Split(string(out), "\x00") {
		if rel != "" && path.Base(rel) != sopsConfig {
			if _, err := os.Stat(filepath.Join(root, rel)); err == nil {
				files = append(files, rel)
			}
		}
	}
	slices.Sort(files)
	return files, nil
}
