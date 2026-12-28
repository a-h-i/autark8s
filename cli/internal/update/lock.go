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
	"slices"
	"strings"
)

// locksDir holds the locks mise writes for the tools' own dependencies.
const locksDir = ".mise/locks"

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
	ignored, err := ignoredOutput(root, file)
	if err != nil {
		return err
	}
	if ignored {
		if exists && !slices.Contains(owned, file) {
			return fmt.Errorf("%s is ignored: move it outside the project and remove the ignore rule before update --continue, and commit that edit after the update", file)
		}
		return fmt.Errorf("%s is ignored: remove the ignore rule before update --continue, and commit that edit after the update", file)
	}
	if exists && !slices.Contains(owned, file) {
		return fmt.Errorf("%s is untracked: move it outside the project before update --continue", file)
	}
	return nil
}

// Git check-ignore rejects literal pathspecs, so only validated lock paths reach it.
func ignoredOutput(root, file string) (bool, error) {
	err := exec.Command("git", "-C", root, "check-ignore", "-q", "--", file).Run()
	if err == nil {
		return true, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false, nil
	}
	return false, fmt.Errorf("git check-ignore %s: %w", file, err)
}

// mise prunes entire version directories, including files Git ignores.
func protectDependencies(root string, owned []string) error {
	dir := filepath.Join(root, ".mise")
	if info, err := os.Lstat(dir); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	} else if !info.IsDir() {
		return fmt.Errorf("%s must be a directory before update --continue", dir)
	}
	return filepath.WalkDir(filepath.Join(dir, "locks"), func(path string, d os.DirEntry, err error) error {
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		file, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		file = filepath.ToSlash(file)
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s is not a regular file: move it aside before update --continue", file)
		}
		return checkOutput(root, file, true, owned)
	})
}

func lockProject(env Env, st *state) ([]string, error) {
	p := st.Pending
	if err := protectDependencies(env.Root, p.Changed); err != nil {
		return nil, err
	}
	before, err := readLockFile(env.Root, lockFile)
	if err != nil {
		return nil, err
	}
	tracked, err := gitFiles(env.Root, "ls-tree", "-r", "--name-only", "HEAD", "--", lockFile, locksDir)
	if err != nil {
		return nil, err
	}
	if slices.Contains(tracked, lockFile) && slices.Contains(p.Changed, lockFile) {
		if err := gitChange(env.Root, "restore", "--source=HEAD", "--worktree", "--", lockFile); err != nil {
			return nil, err
		}
	}
	if before != nil && !slices.Contains(tracked, lockFile) {
		if err := os.Remove(filepath.Join(env.Root, lockFile)); err != nil {
			return nil, err
		}
	}
	files := []string{lockFile}
	for _, file := range tracked {
		if strings.HasPrefix(file, locksDir+"/") {
			files = append(files, file)
		}
	}
	p.Changed = unionOf(p.Changed, files)
	if err := st.save(env.Root); err != nil {
		return nil, err
	}
	runErr := env.Run(env.Root, "mise", "lock")
	raw, err := readLockFile(env.Root, lockFile)
	if err != nil {
		return files, errors.Join(runErr, err)
	}
	if runErr != nil {
		return files, runErr
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return files, errors.New("mise lock produced an empty mise.lock: check mise.toml before update --continue")
	}
	hidden, err := gitFiles(env.Root, "ls-files", "--others", "--ignored", "--exclude-standard", "--", locksDir)
	if err != nil {
		return files, err
	}
	if len(hidden) > 0 {
		return files, fmt.Errorf("%s is ignored: remove the ignore rule before update --continue, and commit that edit after the update", hidden[0])
	}
	written, err := writtenLocks(env.Root)
	return append(files, written...), err
}

// ownWrittenLocks adds to the stopped step's changed files the dependency files its mise lock wrote before it stopped.
func ownWrittenLocks(root string, p *pending) error {
	if p == nil || !slices.Contains(p.Changed, lockFile) {
		return nil
	}
	if _, err := readLockFile(root, lockFile); err != nil {
		return err
	}
	files, err := writtenLocks(root)
	if err != nil {
		return err
	}
	for _, file := range files {
		if slices.Contains(p.UntrackedBefore, file) {
			continue
		}
		if _, err := readLockFile(root, file); err != nil {
			return err
		}
		p.Changed = unionOf(p.Changed, []string{file})
	}
	return nil
}

// writtenLocks lists the dependency files that are neither tracked nor ignored.
func writtenLocks(root string) ([]string, error) {
	return gitFiles(root, "ls-files", "--others", "--exclude-standard", "--", locksDir)
}
