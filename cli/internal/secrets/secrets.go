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
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// sopsConfig is the project's SOPS configuration, relative to its root.
const sopsConfig = ".sops.yaml"

// Encrypt returns plain, a YAML document, encrypted by the rule of the project's .sops.yaml that matches rel, the
// path it will have in the project at root.
func Encrypt(root, rel string, plain []byte) ([]byte, error) {
	out, err := tool.For(root).Output(context.Background(), plain, "sops", "--config", filepath.Join(root, sopsConfig), "encrypt",
		"--filename-override", filepath.ToSlash(rel), "--input-type", "yaml", "--output-type", "yaml", "/dev/stdin")
	if err != nil {
		return nil, fmt.Errorf("encrypt %s: %w", rel, err)
	}
	return out, nil
}

// Set sets key, at the top of the encrypted file at rel in the project at root, to value; the value reaches sops on stdin.
func Set(root, rel, key, value string) error {
	path, err := json.Marshal([]string{key})
	if err != nil {
		return err
	}
	quoted, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if _, err := tool.For(root).Output(context.Background(), quoted, "sops", "--config", filepath.Join(root, sopsConfig), "set", "--value-stdin", filepath.ToSlash(rel), string(path)); err != nil {
		return fmt.Errorf("set %s in %s: %w", key, rel, err)
	}
	return nil
}

// Value decrypts one value of the encrypted file at rel in the project: key is the path to it, from the top.
func Value(ctx context.Context, env tool.Env, rel string, key ...string) ([]byte, error) {
	var path strings.Builder
	for _, k := range key {
		quoted, err := json.Marshal([]string{k})
		if err != nil {
			return nil, err
		}
		path.Write(quoted)
	}
	out, err := env.Output(ctx, nil, "sops", "decrypt", "--extract", path.String(), filepath.ToSlash(rel))
	if err != nil {
		return nil, fmt.Errorf("decrypt %s from %s: %w", strings.Join(key, "."), rel, err)
	}
	return out, nil
}

// Failure is a file that could not be re-encrypted, and why.
type Failure struct {
	Path string
	Err  error
}

// ReEncrypt re-encrypts every secrets file git lists in the project at root, tracked or not yet added, to the
// recipients .sops.yaml names. With newDataKey, each file also gets a new data key, so a recipient taken off can't
// read it with the key it had. It returns the files it re-encrypted and those it could not, relative to root and in
// order.
func ReEncrypt(root string, newDataKey bool) ([]string, []Failure, error) {
	files, err := secretFiles(root)
	if err != nil {
		return nil, nil, err
	}
	env := tool.For(root)
	config := filepath.Join(root, sopsConfig)
	var done []string
	var failed []Failure
	for _, rel := range files {
		_, err := env.Output(context.Background(), nil, "sops", "--config", config, "updatekeys", "-y", rel)
		if err == nil && newDataKey {
			_, err = env.Output(context.Background(), nil, "sops", "--config", config, "rotate", "-i", rel)
		}
		if err != nil {
			failed = append(failed, Failure{rel, err})
			continue
		}
		done = append(done, rel)
	}
	return done, failed, nil
}

// secretFiles lists the *.sops.yaml files git knows in the project at root, tracked or untracked but not ignored,
// relative to root and sorted.
func secretFiles(root string) ([]string, error) {
	out, err := exec.Command("git", "-C", root, "ls-files", "-z", "--cached", "--others", "--exclude-standard",
		"--", "*.sops.yaml", "*.sops.yml").Output()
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
