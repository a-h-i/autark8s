// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

type lockVersion struct {
	Version  string
	UV, Aube struct{ Path string }
}

var lockVersionName = regexp.MustCompile(`^[0-9][0-9a-zA-Z.+_-]*$`)

func sidecars(raw []byte) ([]string, error) {
	if !bytes.Contains(raw, []byte(".mise/locks/")) {
		return nil, nil
	}
	var lock struct{ Tools map[string][]lockVersion }
	if err := toml.Unmarshal(raw, &lock); err != nil {
		return nil, fmt.Errorf("read mise.lock: %w", err)
	}
	var files []string
	for _, tool := range []string{"pipx:ansible-core", "prettier"} {
		for _, record := range lock.Tools[tool] {
			dir, names := record.UV.Path, []string{"pyproject.toml", "uv.lock"}
			if tool == "prettier" {
				dir, names = record.Aube.Path, []string{"package.json", "aube-lock.yaml"}
			}
			if dir == "" {
				continue
			}
			expected := ".mise/locks/" + strings.ReplaceAll(tool, ":", "-") + "/" + record.Version
			if !lockVersionName.MatchString(record.Version) || dir != expected {
				return nil, fmt.Errorf("unexpected sidecar %q for %s: repair mise.lock before retrying", dir, tool)
			}
			for _, name := range names {
				files = append(files, dir+"/"+name)
			}
		}
	}
	return files, nil
}

// Reject symlinks in any component before opening a project lock file.
func readLockFile(root, file string) ([]byte, error) {
	path := root
	for _, part := range strings.Split(file, "/") {
		path = filepath.Join(path, part)
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("%s is a symlink: move it aside before retrying", path)
		}
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file: move it aside before retrying", path)
	}
	return os.ReadFile(path)
}

func checkOutput(root, file string, exists bool, owned []string) error {
	tracked, err := gitFiles(root, "ls-files", "--cached", "--", file)
	if err != nil {
		return err
	}
	if slices.Contains(tracked, file) {
		return nil
	}
	if exists && !slices.Contains(owned, file) {
		return fmt.Errorf("%s is untracked: move it aside before update --continue", file)
	}
	// check-ignore rejects --literal-pathspecs. Only validated sidecar names reach it.
	err = exec.Command("git", "-C", root, "check-ignore", "-q", "--", file).Run()
	if err == nil {
		return fmt.Errorf("%s is ignored: remove the ignore rule before update --continue", file)
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return nil
	}
	return fmt.Errorf("git check-ignore %s: %w", file, err)
}

func copySidecars(root, work string, raw []byte, owned []string) ([]string, error) {
	files, err := sidecars(raw)
	if err != nil {
		return nil, err
	}
	var changed []string
	for _, file := range files {
		data, err := readLockFile(work, file)
		if err != nil {
			return changed, err
		}
		if data == nil {
			return changed, fmt.Errorf("mise did not generate %s: repair the lock and retry", file)
		}
		before, err := readLockFile(root, file)
		if err != nil {
			return changed, err
		}
		if err := checkOutput(root, file, before != nil, owned); err != nil {
			return changed, err
		}
		if bytes.Equal(data, before) {
			continue
		}
		path := filepath.Join(root, file)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return changed, err
		}
		if err := writeAtomic(path, data); err != nil {
			return changed, err
		}
		changed = append(changed, file)
	}
	return changed, nil
}

// mise writes and prunes dependency files beside the resolved lock target.
func lockProject(env Env, owned []string) ([]string, error) {
	before, err := readLockFile(env.Root, lockFile)
	if err != nil {
		return nil, err
	}
	work, err := os.MkdirTemp(env.Root, ".autark8s-lock-")
	if err != nil {
		return nil, err
	}
	defer func() {
		if _, err := os.Lstat(filepath.Join(work, "original")); os.IsNotExist(err) {
			os.RemoveAll(work)
		}
	}()
	target := filepath.Join(work, lockFile)
	if err := os.WriteFile(target, before, 0600); err != nil {
		return nil, err
	}
	files, err := sidecars(before)
	if err != nil {
		return nil, err
	}
	for _, file := range files {
		data, err := readLockFile(env.Root, file)
		if err != nil {
			return nil, err
		}
		if data == nil {
			continue
		}
		path := filepath.Join(work, file)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			return nil, err
		}
	}
	runErr := runLock(env, work, before != nil)
	raw, err := os.ReadFile(target)
	if err != nil || len(raw) == 0 {
		return nil, errors.Join(runErr, err)
	}
	if before != nil && !slices.Contains(owned, lockFile) {
		tracked, err := gitFiles(env.Root, "ls-files", "--cached", "--", lockFile)
		if err != nil {
			return nil, err
		}
		if len(tracked) == 0 {
			if runErr != nil || bytes.Equal(raw, before) {
				return nil, runErr
			}
			return nil, fmt.Errorf("mise.lock is untracked: move it aside before update --continue")
		}
	}
	if runErr != nil {
		if before == nil {
			err = writeAtomic(filepath.Join(env.Root, lockFile), raw)
			return []string{lockFile}, errors.Join(runErr, err)
		}
		return nil, runErr
	}
	changed, err := copySidecars(env.Root, work, raw, owned)
	if err != nil {
		return changed, err
	}
	if !bytes.Equal(raw, before) {
		if err := writeAtomic(filepath.Join(env.Root, lockFile), raw); err != nil {
			return changed, err
		}
	}
	return append(changed, lockFile), nil
}

func runLock(env Env, work string, exists bool) (err error) {
	path := filepath.Join(env.Root, lockFile)
	target, err := filepath.Abs(filepath.Join(work, lockFile))
	if err != nil {
		return err
	}
	original := filepath.Join(work, "original")
	if exists {
		if err = os.Rename(path, original); err != nil {
			return err
		}
		defer func() { err = errors.Join(err, os.Rename(original, path)) }()
	}
	if err = os.Symlink(target, path); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.Remove(path)) }()
	return env.Run(env.Root, "mise", "lock")
}
