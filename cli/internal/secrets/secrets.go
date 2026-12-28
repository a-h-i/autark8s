// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package secrets makes a project's secrets and runs the tools that encrypt them. A decrypted value stays in
// memory: it reaches a tool on stdin and comes back on stdout, never through a file or an argument.
package secrets

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// sopsConfig is the project's SOPS configuration, relative to its root.
const sopsConfig = ".sops.yaml"

// Encrypt returns plain, a YAML document, encrypted by the rule of the project's .sops.yaml that matches rel, the
// path it will have in the project.
func Encrypt(ctx context.Context, env tool.Env, rel string, plain []byte) ([]byte, error) {
	out, err := env.Output(ctx, plain, "sops", "--config", filepath.Join(env.Root(), sopsConfig), "encrypt",
		"--filename-override", filepath.ToSlash(rel), "--input-type", "yaml", "--output-type", "yaml", "/dev/stdin")
	if err != nil {
		return nil, fmt.Errorf("encrypt %s: %w", rel, err)
	}
	return out, nil
}

// ErrNoKey says that no age key here opens a file. A file that is broken gives another error.
var ErrNoKey = errors.New("no key here opens it")

// noKeyExit is how sops ends when no key it finds opens a file.
const noKeyExit = 128

// decryptError is what sops's failure to read a file means.
func decryptError(what string, err error) error {
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == noKeyExit {
		return fmt.Errorf("decrypt %s: %w: %w", what, ErrNoKey, err)
	}
	return fmt.Errorf("decrypt %s: %w", what, err)
}

// Field is a value for an encrypted file, at Key, a path from the top.
type Field struct {
	Key   []string
	Value string
	// Public says the value may stay in clear, where the file's rule leaves it so.
	Public bool
}

// Set sets the value at key, a path from the top of the encrypted file at rel in the project, as SetAll does.
func Set(ctx context.Context, env tool.Env, rel, value string, key ...string) error {
	return SetAll(ctx, env, rel, Field{Key: key, Value: value})
}

// SetAll sets the fields of the encrypted file at rel in the project, all or none; a value reaches sops on stdin. It refuses a field
// that the file's rule would leave in clear.
func SetAll(ctx context.Context, env tool.Env, rel string, fields ...Field) error {
	target, err := filepath.EvalSymlinks(filepath.Join(env.Root(), rel))
	if err != nil {
		return err
	}
	info, err := os.Stat(target)
	if err != nil {
		return err
	}
	old, err := os.ReadFile(target)
	if err != nil {
		return err
	}
	folder, err := os.MkdirTemp(filepath.Dir(target), ".autark8s-secret-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(folder)
	staged := filepath.Join(folder, filepath.Base(target))
	if err := os.WriteFile(staged, old, 0o600); err != nil {
		return err
	}
	// A stand-in goes first, so that a secret the rule leaves in clear never reaches the disk.
	for _, f := range fields {
		if f.Public || f.Value == "" {
			continue
		}
		if err := setField(ctx, env, staged, rel, Field{Key: f.Key, Value: "stand-in"}); err != nil {
			return err
		}
	}
	if err := checkStaged(staged, rel, fields); err != nil {
		return err
	}
	for _, f := range fields {
		if err := setField(ctx, env, staged, rel, f); err != nil {
			return err
		}
	}
	if err := checkStaged(staged, rel, fields); err != nil {
		return err
	}
	if err := os.Chmod(staged, info.Mode().Perm()); err != nil {
		return err
	}
	return os.Rename(staged, target)
}

func setField(ctx context.Context, env tool.Env, staged, rel string, f Field) error {
	path, err := keyPath(f.Key)
	if err != nil {
		return err
	}
	quoted, err := json.Marshal(f.Value)
	if err != nil {
		return err
	}
	if _, err := env.Output(ctx, quoted, "sops", "--config", filepath.Join(env.Root(), sopsConfig), "set", "--value-stdin", staged, path); err != nil {
		return fmt.Errorf("set %s in %s: %w", strings.Join(f.Key, "."), rel, err)
	}
	return nil
}

func checkStaged(staged, rel string, fields []Field) error {
	raw, err := os.ReadFile(staged)
	if err != nil {
		return err
	}
	return CheckEncrypted(rel, raw, fields...)
}

// CheckEncrypted refuses raw, the encrypted YAML file for rel, when it holds more than one document, or a field in clear that is
// not public.
func CheckEncrypted(rel string, raw []byte, fields ...Field) error {
	var document any
	if err := OneDocument(rel, raw, &document); err != nil {
		return err
	}
	for _, f := range fields {
		if f.Public || f.Value == "" {
			continue
		}
		value := document
		for _, key := range f.Key {
			block, _ := value.(map[string]any)
			value = block[key]
		}
		if text, _ := value.(string); value != nil && !strings.HasPrefix(text, "ENC[") {
			return fmt.Errorf("%s would hold %s in clear, so it is not written: its sops rule, in %s or in the file itself, does not encrypt that key", rel, strings.Join(f.Key, "."), sopsConfig)
		}
	}
	return nil
}

// OneDocument reads raw, the YAML file at rel, into v, and refuses a file of more than one document: sops sets a value in the first
// alone.
func OneDocument(rel string, raw []byte, v any) error {
	documents := yaml.NewDecoder(bytes.NewReader(raw))
	if err := documents.Decode(v); err != nil && !errors.Is(err, io.EOF) {
		// The parser's error quotes its input, which can be the secret.
		return fmt.Errorf("%s is not the YAML it should be", rel)
	}
	var more any
	if err := documents.Decode(&more); !errors.Is(err, io.EOF) {
		return fmt.Errorf("%s holds more than one YAML document: give each a file of its own", rel)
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
		return nil, decryptError(strings.Join(key, ".")+" from "+rel, err)
	}
	return out, nil
}

// Open decrypts the encrypted YAML file at rel in the project into memory.
func Open(ctx context.Context, env tool.Env, rel string) ([]byte, error) {
	out, err := env.Output(ctx, nil, "sops", "decrypt", filepath.ToSlash(rel))
	if err != nil {
		return nil, decryptError(rel, err)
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
