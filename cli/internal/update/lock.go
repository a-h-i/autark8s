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
	ignored, err := ignoredOutput(root, file)
	if err != nil {
		return err
	}
	if ignored {
		if exists && !slices.Contains(owned, file) {
			return fmt.Errorf("%s is ignored: move it outside the project and remove the ignore rule before update --continue", file)
		}
		return fmt.Errorf("%s is ignored: remove the ignore rule before update --continue", file)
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

var managedDependency = regexp.MustCompile(`^\.mise/locks/(pipx-ansible-core/[0-9][0-9a-zA-Z.+_-]*/(pyproject\.toml|uv\.lock)|prettier/[0-9][0-9a-zA-Z.+_-]*/(package\.json|aube-lock\.yaml))$`)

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
	tracked, err := gitFiles(env.Root, "ls-tree", "-r", "--name-only", "HEAD", "--", lockFile, ".mise/locks")
	if err != nil {
		return nil, err
	}
	if slices.Contains(tracked, lockFile) && slices.Contains(p.Changed, lockFile) {
		if _, err := git(env.Root, "restore", "--source=HEAD", "--worktree", "--", lockFile); err != nil {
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
		if strings.HasPrefix(file, ".mise/locks/") {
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
	if len(bytes.TrimSpace(raw)) == 0 {
		return files, errors.Join(runErr, errors.New("mise lock produced an empty mise.lock: check mise.toml before update --continue"))
	}
	generated, err := sidecars(raw)
	if err != nil {
		return files, errors.Join(runErr, err)
	}
	for _, file := range generated {
		data, err := readLockFile(env.Root, file)
		if err != nil {
			return files, errors.Join(runErr, err)
		}
		if data == nil {
			return files, errors.Join(runErr, fmt.Errorf("mise did not generate %s: repair the lock and retry", file))
		}
		if err := checkOutput(env.Root, file, false, nil); err != nil {
			return files, errors.Join(runErr, err)
		}
		files = append(files, file)
	}
	if runErr == nil {
		// A partial output from a previous attempt may no longer be selected.
		p.Changed = slices.DeleteFunc(p.Changed, func(file string) bool { return managedDependency.MatchString(file) && !slices.Contains(files, file) })
	}
	return files, runErr
}
