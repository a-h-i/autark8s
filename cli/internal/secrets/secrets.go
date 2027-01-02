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
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// sopsConfig is the project's SOPS configuration, relative to its root.
const sopsConfig = ".sops.yaml"

// oneSops has one sops run at a time: each can ask for a passphrase at the terminal.
var oneSops sync.Mutex

func sops(ctx context.Context, env tool.Env, stdin []byte, args ...string) ([]byte, error) {
	oneSops.Lock()
	defer oneSops.Unlock()
	return env.Output(ctx, stdin, "sops", args...)
}

// Encrypt returns plain, a YAML document, encrypted by the rule of the project's .sops.yaml that matches rel, the
// path it will have in the project.
func Encrypt(ctx context.Context, env tool.Env, rel string, plain []byte) ([]byte, error) {
	out, err := sops(ctx, env, plain, "--config", filepath.Join(env.Root(), sopsConfig), "encrypt",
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
	return fmt.Errorf("decrypt %s: %w", what, keyError(err))
}

// keyError is sops's error, as ErrNoKey too where it found no key that opens the file.
func keyError(err error) error {
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == noKeyExit {
		return fmt.Errorf("%w: %w", ErrNoKey, err)
	}
	return err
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
	was, err := os.ReadFile(filepath.Join(env.Root(), rel))
	if err != nil {
		return err
	}
	staged, err := Stage(ctx, env, rel, was, fields...)
	if err != nil {
		return err
	}
	defer staged.Discard()
	_, err = Commit(staged)
	return err
}

// Staged is an encrypted file made ready beside the one it is to replace.
type Staged struct {
	rel, target, folder string
	// was is the file it replaces, or nil when there is none.
	was []byte
}

func (s Staged) file() string { return filepath.Join(s.folder, filepath.Base(s.target)) }

// Discard removes what is left of the staged file, also after a Commit.
func (s Staged) Discard() { os.RemoveAll(s.folder) }

// Commit puts the staged files in place, in their order. It changes none when one of the files they replace is not as it was.
// done is the paths, relative to the project, of those it put in place, also with an error.
func Commit(staged ...Staged) (done []string, err error) {
	for _, s := range staged {
		now, err := os.ReadFile(s.target)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		if (err != nil) != (s.was == nil) || !bytes.Equal(now, s.was) {
			return nil, fmt.Errorf("%s changed while this ran, and is kept as it is now: run this again", s.rel)
		}
	}
	return put(staged)
}

// Replace is Commit over files that were edited since they were read; it refuses only a new file that is there by now.
func Replace(staged ...Staged) (done []string, err error) {
	for _, s := range staged {
		if _, err := os.Lstat(s.target); s.was == nil && err == nil {
			return nil, fmt.Errorf("%s: %w", s.rel, os.ErrExist)
		}
	}
	return put(staged)
}

func put(staged []Staged) (done []string, err error) {
	for _, s := range staged {
		if err := os.Rename(s.file(), s.target); err != nil {
			return done, err
		}
		done = append(done, s.rel)
	}
	return done, nil
}

func stage(rel, target string, content, was []byte, perm os.FileMode) (Staged, error) {
	folder, err := os.MkdirTemp(filepath.Dir(target), ".autark8s-secret-*")
	if err != nil {
		return Staged{}, err
	}
	s := Staged{rel: rel, target: target, folder: folder, was: was}
	err = os.WriteFile(s.file(), content, 0o600)
	if err == nil {
		err = os.Chmod(s.file(), perm)
	}
	if err != nil {
		s.Discard()
		return Staged{}, err
	}
	return s, nil
}

// StageNew makes ready the document, encrypted by the project's rule for rel, as a file that doesn't exist yet. fields are its
// values; it refuses one that the rule leaves in clear.
func StageNew(ctx context.Context, env tool.Env, rel string, document any, fields ...Field) (Staged, error) {
	plain, err := text(document)
	if err != nil {
		return Staged{}, err
	}
	encrypted, err := Encrypt(ctx, env, rel, plain)
	if err != nil {
		return Staged{}, err
	}
	if err := CheckEncrypted(rel, encrypted, fields...); err != nil {
		return Staged{}, err
	}
	target := filepath.Join(env.Root(), rel)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return Staged{}, err
	}
	return stage(rel, target, encrypted, nil, 0o644)
}

// Sealed is the document as StageNew would write it, not written. No error of it holds what sops said, which can quote a value.
func Sealed(ctx context.Context, env tool.Env, rel string, document any, fields ...Field) ([]byte, error) {
	plain, err := text(document)
	if err != nil {
		return nil, err
	}
	encrypted, err := Encrypt(ctx, env, rel, plain)
	if err != nil {
		return nil, Unquoted("encrypt "+rel, err)
	}
	if err := checkHeld(rel, encrypted, fields); err != nil {
		return nil, err
	}
	return encrypted, CheckEncrypted(rel, encrypted, fields...)
}

// checkHeld refuses raw, the encrypted YAML file for rel, when a field that has a value is not at its place in it.
func checkHeld(rel string, raw []byte, fields []Field) error {
	var document any
	if err := OneDocument(rel, raw, &document); err != nil {
		return err
	}
	for _, f := range fields {
		if f.Value != "" && f.in(document) == nil {
			return fmt.Errorf("%s would not hold %s, so it is not written", rel, strings.Join(f.Key, "."))
		}
	}
	return nil
}

// in is what the document holds at the field's key; nil when there is nothing.
func (f Field) in(document any) any {
	value := document
	for _, key := range f.Key {
		block, _ := value.(map[string]any)
		value = block[key]
	}
	return value
}

// Unquoted is err without what sops said, for a run of sops on values that no message may hold; what says what was tried.
func Unquoted(what string, err error) error {
	var exit *exec.ExitError
	switch {
	case !errors.As(err, &exit):
		return err
	case exit.ExitCode() == noKeyExit:
		return fmt.Errorf("%s: %w", what, ErrNoKey)
	case strings.Contains(err.Error(), "no matching creation rules"):
		return fmt.Errorf("%s: no rule in %s matches the file: run `autark8s secret sync`", what, sopsConfig)
	}
	return fmt.Errorf("%s: sops failed with exit status %d, and what it said is left out, since it can hold a credential: check %s and the project's keys", what, exit.ExitCode(), sopsConfig)
}

// text is the document as YAML.
func text(document any) ([]byte, error) {
	file, err := yamledit.Parse(nil)
	if err != nil {
		return nil, err
	}
	file.Docs()[0].Set(document)
	return file.Bytes()
}

// Stage makes ready the encrypted file at rel in the project with the fields set, as SetAll does. was is the file as read before
// anything the fields come from, so that Commit sees every change since.
func Stage(ctx context.Context, env tool.Env, rel string, was []byte, fields ...Field) (Staged, error) {
	return stageChange(env, rel, was, func(s Staged) error { return setFields(ctx, env, s, fields) })
}

// Changed is was, the text of the encrypted file at rel, with the fields set as SetAll does and without the keys of gone, each a path
// from the top. Nothing of the project is written. It gives ErrNoKey where no key here opens the file.
func Changed(ctx context.Context, env tool.Env, rel string, was []byte, fields []Field, gone ...[]string) ([]byte, error) {
	folder, err := os.MkdirTemp("", "autark8s-secret-*")
	if err != nil {
		return nil, err
	}
	s := Staged{rel: rel, target: rel, folder: folder}
	defer s.Discard()
	if err := os.WriteFile(s.file(), was, 0o600); err != nil {
		return nil, err
	}
	if err := setFields(ctx, env, s, fields); err != nil {
		return nil, err
	}
	for _, key := range gone {
		path, err := keyPath(key)
		if err != nil {
			return nil, err
		}
		if _, err := sops(ctx, env, nil, "--config", filepath.Join(env.Root(), sopsConfig), "unset", s.file(), path); err != nil {
			return nil, fmt.Errorf("take %s out of %s: %w", strings.Join(key, "."), rel, keyError(err))
		}
	}
	return os.ReadFile(s.file())
}

// stageChange makes ready a copy of the file at rel, which was is the text of, and has change edit it.
func stageChange(env tool.Env, rel string, was []byte, change func(Staged) error) (Staged, error) {
	target, err := filepath.EvalSymlinks(filepath.Join(env.Root(), rel))
	if err != nil {
		return Staged{}, err
	}
	info, err := os.Stat(target)
	if err != nil {
		return Staged{}, err
	}
	s, err := stage(rel, target, was, was, info.Mode().Perm())
	if err != nil {
		return Staged{}, err
	}
	if err := change(s); err != nil {
		s.Discard()
		return Staged{}, err
	}
	return s, nil
}

func setFields(ctx context.Context, env tool.Env, s Staged, fields []Field) error {
	// A stand-in goes first, so that a secret the rule leaves in clear never reaches the disk.
	for _, f := range fields {
		if f.Public || f.Value == "" {
			continue
		}
		if err := setField(ctx, env, s.file(), s.rel, Field{Key: f.Key, Value: "stand-in"}); err != nil {
			return err
		}
	}
	if err := checkStaged(s.file(), s.rel, fields); err != nil {
		return err
	}
	for _, f := range fields {
		if err := setField(ctx, env, s.file(), s.rel, f); err != nil {
			return err
		}
	}
	return checkStaged(s.file(), s.rel, fields)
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
	if _, err := sops(ctx, env, quoted, "--config", filepath.Join(env.Root(), sopsConfig), "set", "--value-stdin", staged, path); err != nil {
		return fmt.Errorf("set %s in %s: %w", strings.Join(f.Key, "."), rel, keyError(err))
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
// not public. A field that is empty or not in the file is passed over.
func CheckEncrypted(rel string, raw []byte, fields ...Field) error {
	var document any
	if err := OneDocument(rel, raw, &document); err != nil {
		return err
	}
	for _, f := range fields {
		if f.Public || f.Value == "" {
			continue
		}
		value := f.in(document)
		if text, _ := value.(string); value != nil && (!strings.HasPrefix(text, "ENC[") || text == f.Value) {
			return fmt.Errorf("%s would hold %s in clear, so it is not written: its sops rule, in %s or in the file itself, does not encrypt that key", rel, strings.Join(f.Key, "."), sopsConfig)
		}
	}
	return nil
}

// OneDocument reads raw, the YAML file at rel, into v, and refuses a file of more than one document: sops sets a value in the first
// alone.
func OneDocument(rel string, raw []byte, v any) error {
	file, err := yamledit.Parse(raw)
	if err != nil {
		return fmt.Errorf("%s is not the YAML it should be", rel)
	}
	if len(file.Docs()) > 1 {
		return fmt.Errorf("%s holds more than one YAML document: give each a file of its own", rel)
	}
	if err := file.Docs()[0].Decode(v); err != nil {
		return fmt.Errorf("%s is not the YAML it should be", rel)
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
	out, err := sops(ctx, env, nil, "decrypt", "--extract", path, filepath.ToSlash(rel))
	if err != nil {
		return nil, decryptError(strings.Join(key, ".")+" from "+rel, err)
	}
	return out, nil
}

// Open decrypts the encrypted YAML file at rel in the project into memory.
func Open(ctx context.Context, env tool.Env, rel string) ([]byte, error) {
	out, err := sops(ctx, env, nil, "decrypt", filepath.ToSlash(rel))
	if err != nil {
		return nil, decryptError(rel, err)
	}
	return out, nil
}

// Values decrypts the encrypted file at rel in the project, a mapping of strings, into memory.
func Values(ctx context.Context, env tool.Env, rel string) (map[string]string, error) {
	out, err := sops(ctx, env, nil, "decrypt", "--output-type", "json", filepath.ToSlash(rel))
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
