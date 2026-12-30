// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// git.go holds Run's git work: the dirty-tree check, the branch name and the commit of each version.

package update

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"syscall"

	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// git runs a git that only reads, in root, and returns its output; a failure carries git's own message. The terminal's
// Ctrl-C does not reach it: an interrupted update still saves its state with it.
func git(root string, args ...string) (string, error) {
	cmd := exec.Command("git", gitArgs(root, args)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return gitOutput(cmd, cmd.Run, args)
}

// gitChange is git for a command that changes the repository: an interrupted update waits for it, and starts no other.
func gitChange(root string, args ...string) error {
	cmd := tool.Attached("git", gitArgs(root, args)...)
	cmd.Name = "git " + args[0]
	_, err := gitOutput(cmd.Cmd, cmd.Run, args)
	if errors.Is(err, context.Canceled) {
		return fmt.Errorf("%w before `git %s`", context.Canceled, args[0])
	}
	return err
}

func gitArgs(root string, args []string) []string {
	return append([]string{"-C", root, "--literal-pathspecs"}, args...)
}

func gitOutput(cmd *exec.Cmd, run func() error, args []string) (string, error) {
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(errOut.String()))
	}
	return strings.TrimRight(out.String(), "\n"), nil
}

// gitFiles runs git with -z and returns the paths it prints, unquoted.
func gitFiles(root, command string, args ...string) ([]string, error) {
	out, err := git(root, append([]string{command, "-z"}, args...)...)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, f := range strings.Split(out, "\x00") {
		if f != "" {
			files = append(files, f)
		}
	}
	return files, nil
}

// filesWithCRLF lists the tracked files that have CRLF in the working tree.
func filesWithCRLF(root string) ([]string, error) {
	listed, err := gitFiles(root, "ls-files", "--eol")
	if err != nil {
		return nil, err
	}
	var files []string
	for _, entry := range listed {
		ends, file, _ := strings.Cut(entry, "\t")
		if strings.Contains(ends, " w/crlf ") || strings.Contains(ends, " w/mixed ") {
			files = append(files, file)
		}
	}
	return files, nil
}

// trackedChanges lists the tracked files with uncommitted changes.
func trackedChanges(root string) ([]string, error) {
	out, err := git(root, "status", "--porcelain", "--untracked-files=no")
	if err != nil || out == "" {
		return nil, err
	}
	return strings.Split(out, "\n"), nil
}

// writtenFolders and writtenFiles are where an update's steps write, but for mise's lock files and the pins file, which have checks of their own.
var (
	writtenFolders = []string{"ansible/", "dashboards/", "kubernetes/", "tofu/", "topology/"}
	writtenFiles   = []string{miseFile, projectFile, "AGENTS.md", ".gitignore", ".gitleaks.toml", ".sops.yaml"}
)

// inReach says whether an update may write the path; a folder's path ends in a slash.
func inReach(path string) bool {
	return slices.Contains(writtenFiles, path) || slices.ContainsFunc(writtenFolders, func(f string) bool { return strings.HasPrefix(path, f) })
}

// untrackedInReach lists the files where an update writes that git neither tracks nor ignores, a folder of only such files as one.
func untrackedInReach(root string) ([]string, error) {
	files, err := gitFiles(root, "ls-files", "--others", "--exclude-standard", "--directory", "--no-empty-directory")
	return slices.DeleteFunc(files, func(f string) bool { return !inReach(f) }), err
}

// freeBranch returns deps/autark8s, or deps/autark8s-1, -2, … when the name is taken.
func freeBranch(root string) (string, error) {
	for n := 0; ; n++ {
		name := "deps/autark8s"
		if n > 0 {
			name = fmt.Sprintf("%s-%d", name, n)
		}
		if _, err := git(root, "rev-parse", "--verify", "--quiet", "refs/heads/"+name); err != nil {
			return name, nil
		}
	}
}

// projectFiles restricts Git's listing to exact file names, including paths that look like patterns.
func projectFiles(root string, files []string, tracked bool) ([]string, error) {
	if len(files) == 0 {
		return nil, nil
	}
	args := []string{"--others", "--exclude-standard"}
	if tracked {
		args = append(args, "--cached")
	}
	args = append(args, "--")
	out, err := gitFiles(root, "ls-files", append(args, files...)...)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(out, func(path string) bool { return !slices.Contains(files, path) }), nil
}

// commit stages the files, removals too, but none that is ignored, and commits them with what is staged already. It unstages them when the commit fails.
func commit(root, message string, files []string) error {
	add, err := projectFiles(root, files, true)
	if err != nil {
		return err
	}
	if len(add) == 0 {
		return fmt.Errorf("nothing to commit for %q", message)
	}
	if err := gitChange(root, append([]string{"add", "--ignore-errors", "--"}, add...)...); err != nil {
		return err
	}
	if err := gitChange(root, "commit", "--quiet", "-m", message); err != nil {
		// A `git stash push` of any file also stores what is staged.
		_ = gitChange(root, append([]string{"reset", "--quiet", "--"}, add...)...)
		return err
	}
	return nil
}

// commitAll commits the files and every other change to a tracked file.
func commitAll(root, message string, files []string) error {
	if err := gitChange(root, "add", "--update"); err != nil {
		return err
	}
	add, err := projectFiles(root, files, true)
	if err != nil {
		return err
	}
	if len(add) > 0 {
		if err := gitChange(root, append([]string{"add", "--ignore-errors", "--"}, add...)...); err != nil {
			return err
		}
	}
	if _, err := git(root, "diff", "--cached", "--quiet"); err == nil {
		return fmt.Errorf("nothing to commit for %q", message)
	}
	return gitChange(root, "commit", "--quiet", "-m", message)
}

// startBranch makes the update's branch from HEAD and checks it out. It returns the branch HEAD was on, or the
// commit when HEAD was detached, and the new branch.
func startBranch(root string) (start string, detached bool, branch string, err error) {
	if branch, err = freeBranch(root); err != nil {
		return "", false, "", err
	}
	if start, err = git(root, "symbolic-ref", "--short", "-q", "HEAD"); err != nil {
		detached = true
		if start, err = git(root, "rev-parse", "HEAD"); err != nil {
			return "", false, "", err
		}
	}
	if err := gitChange(root, "checkout", "-b", branch); err != nil {
		return "", false, "", err
	}
	return start, detached, branch, nil
}
