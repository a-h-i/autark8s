// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/update"
)

// stepFailsAfterWriting is a step that writes a file and fails, the first time it runs.
type stepFailsAfterWriting struct{ failed *bool }

func (s stepFailsAfterWriting) Apply(env update.Env) ([]string, error) {
	if err := os.WriteFile(filepath.Join(env.Root, "added.txt"), []byte("added\n"), 0o644); err != nil {
		return nil, err
	}
	if !*s.failed {
		*s.failed = true
		return []string{"added.txt"}, errors.New("network down")
	}
	return []string{"added.txt"}, nil
}

// failingAtV003 is an update to v0.0.3 whose step fails once after writing added.txt.
func failingAtV003() update.Options {
	failed := false
	return update.Options{Releases: releases(pinned, "v0.0.3"), Snapshots: update.Snapshots{"v0.0.3": {Steps: []update.Step{stepFailsAfterWriting{&failed}}}}}
}

// aborted runs --abort and checks the project is back as it was at start on main.
func aborted(t *testing.T, root, start string, o update.Options) {
	t.Helper()
	if res, err := runWith(t, root, o, update.Abort); err != nil {
		t.Fatalf("abort: %v\n%s", err, res.out)
	}
	if got := git(t, root, "status", "--porcelain"); got != "" {
		t.Errorf("abort left changes:\n%s", got)
	}
	unchanged(t, root, start)
}

// continued runs --continue and checks v0.0.3 is one commit that holds each of files.
func continued(t *testing.T, root, start string, o update.Options, files ...string) {
	t.Helper()
	if res, err := runWith(t, root, o, update.Continue); err != nil {
		t.Fatalf("continue: %v\n%s", err, res.out)
	}
	if got := subjects(t, root, start); got != "chore(deps): update autark8s to v0.0.3" {
		t.Errorf("commits:\n%s", got)
	}
	committed := strings.Split(git(t, root, "show", "--name-only", "--format=", "HEAD"), "\n")
	for _, f := range files {
		if !slices.Contains(committed, f) {
			t.Errorf("the commit lacks %s: %v", f, committed)
		}
	}
	if got := git(t, root, "status", "--porcelain"); got != "" {
		t.Errorf("changes left uncommitted:\n%s", got)
	}
}

func TestAnUpdateWhoseFirstStepFailsCanBeAbortedOrContinued(t *testing.T) {
	for _, then := range []string{"abort", "continue"} {
		t.Run(then, func(t *testing.T) {
			root := newProject(t, pinned, "a")
			start := git(t, root, "rev-parse", "HEAD")
			o := failingAtV003()
			res, err := runUpdate(t, root, o)
			if err == nil || !strings.Contains(err.Error(), "network down") {
				t.Fatalf("error %v, want the step's", err)
			}
			for _, want := range []string{
				"failed at v0.0.3 on branch deps/autark8s; go on or give up:\n",
				"go on:   mise exec autark8s@v0.0.3 -- autark8s update --continue\n",
				"give up: mise exec autark8s@v0.0.3 -- autark8s update --abort\n",
			} {
				if !strings.Contains(res.out, want) {
					t.Errorf("the output does not say %q:\n%s", want, res.out)
				}
			}
			if then == "abort" {
				aborted(t, root, start, o)
			} else {
				continued(t, root, start, o, "added.txt", "mise.toml")
			}
		})
	}
}

func TestAnUpdateWhoseCommitAHookRefusesCanBeAbortedOrContinued(t *testing.T) {
	for _, then := range []string{"abort", "continue"} {
		t.Run(then, func(t *testing.T) {
			root := newProject(t, pinned, "a")
			start := git(t, root, "rev-parse", "HEAD")
			hook := filepath.Join(root, ".git", "hooks", "pre-commit")
			if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			o := update.Options{Releases: releases(pinned, "v0.0.3"), Snapshots: update.Snapshots{"v0.0.3": {Steps: []update.Step{stepWrites{"added.txt"}}}}}
			if _, err := runUpdate(t, root, o); err == nil || !strings.Contains(err.Error(), "git commit") {
				t.Fatalf("error %v, want the commit's", err)
			}
			if err := os.Remove(hook); err != nil {
				t.Fatal(err)
			}
			if then == "abort" {
				aborted(t, root, start, o)
			} else {
				continued(t, root, start, o, "added.txt", "mise.toml")
			}
		})
	}
}

func TestAnUpdateWhoseMiseLockFailsAfterWritingCanBeAbortedOrContinued(t *testing.T) {
	for _, then := range []string{"abort", "continue"} {
		t.Run(then, func(t *testing.T) {
			root := newProject(t, pinned, "a")
			write(t, root, "mise.lock", "before\n")
			git(t, root, "add", "-f", "mise.lock")
			git(t, root, "commit", "-q", "-m", "lock")
			start := git(t, root, "rev-parse", "HEAD")
			locks := 0
			o := update.Options{Releases: releases(pinned, "v0.0.3")}
			o.Run = func(dir, name string, args ...string) error {
				if name != "mise" || len(args) != 1 || args[0] != "lock" {
					return nil
				}
				locks++
				if locks == 1 {
					write(t, dir, "mise.lock", "half\n")
					return errors.New("network down")
				}
				write(t, dir, "mise.lock", "locked\n")
				return nil
			}
			if _, err := runUpdate(t, root, o); err == nil || !strings.Contains(err.Error(), "network down") {
				t.Fatalf("error %v, want mise lock's", err)
			}
			if then == "abort" {
				aborted(t, root, start, o)
				return
			}
			continued(t, root, start, o, "mise.lock", "mise.toml")
			if got := read(t, root, "mise.lock"); got != "locked\n" {
				t.Errorf("mise.lock holds %q, so it was not locked again", got)
			}
		})
	}
}

func readOnly(t *testing.T, root, file string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root writes read-only files")
	}
	if err := os.Chmod(filepath.Join(root, file), 0o444); err != nil {
		t.Fatal(err)
	}
}

func TestAnUpdateThatCannotWriteOnePinCanStillBeAborted(t *testing.T) {
	root := newProject(t, pinned, "a")
	start := git(t, root, "rev-parse", "HEAD")
	readOnly(t, root, "tofu/clusters/a/main.tf")
	o := update.Options{Releases: releases(pinned, "v0.0.3")}
	if _, err := runUpdate(t, root, o); err == nil || !strings.Contains(err.Error(), "main.tf") {
		t.Fatalf("error %v, want the write's", err)
	}
	aborted(t, root, start, o)
}

func TestAStepThatFailsPartWayReportsTheFilesItAlreadyChanged(t *testing.T) {
	for name, c := range map[string]struct {
		step   update.Step
		file   func(cluster string) string
		before string
	}{
		"rename text": {
			step:   update.RenameText{Path: "notes-*.txt", Pairs: [][2]string{{"old", "new"}}},
			file:   func(cluster string) string { return "notes-" + cluster + ".txt" },
			before: "old\n",
		},
		"signature check": {
			step: update.SignatureCheck{},
			file: func(cluster string) string { return "kubernetes/" + cluster + "/" + cluster + ".autark8s.yaml" },
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := newProject(t, pinned, "a", "b")
			for _, cluster := range []string{"a", "b"} {
				if c.before != "" {
					write(t, root, c.file(cluster), c.before)
				} else {
					beforeTheSignatureCheck(t, root, cluster)
				}
			}
			readOnly(t, root, c.file("b"))
			changed, err := c.step.Apply(update.Env{Root: root})
			if err == nil {
				t.Fatal("no error")
			}
			if !slices.Contains(changed, c.file("a")) {
				t.Errorf("changed %v lacks %s, which was written", changed, c.file("a"))
			}
		})
	}
}

// stepDies is a step that ends the run without returning, as a killed one does.
type stepDies struct{}

func (stepDies) Apply(update.Env) ([]string, error) { panic("killed") }

func TestAnUpdateRefusedAfterAKilledRunNamesTheReleaseItWasTaking(t *testing.T) {
	root := newProject(t, pinned, "a")
	o := update.Options{Releases: releases(pinned, "v0.0.3"), Snapshots: update.Snapshots{"v0.0.3": {Steps: []update.Step{stepDies{}}}}}
	func() {
		defer func() { _ = recover() }()
		_, _ = runUpdate(t, root, o)
	}()
	res, err := runUpdate(t, root, o)
	if !errors.Is(err, update.ErrStopped) || !strings.Contains(res.out, "stopped at v0.0.3 ") {
		t.Errorf("error %v, output:\n%s", err, res.out)
	}
}

func TestAStepThatFailsAfterAMergeConflictNamesItAndContinueWaitsForItsFix(t *testing.T) {
	root := newProject(t, pinned, "a")
	start := git(t, root, "rev-parse", "HEAD")
	commitFiles(t, root, map[string]string{"values.yaml": strings.Replace(valuesBase, "1.36", "1.35", 1)})
	failed := false
	o := update.Options{Releases: releases(pinned, "v0.0.3"), Snapshots: update.Snapshots{"v0.0.3": {Steps: []update.Step{valuesMerge("values.yaml"), stepFailsOnce{&failed}}}}, Apply: true}
	res, err := runUpdate(t, root, o)
	if err == nil || !strings.Contains(err.Error(), "network down") {
		t.Fatalf("error %v, want the step's", err)
	}
	if !strings.Contains(res.out, "  values.yaml: conflict\n") {
		t.Errorf("the output does not name the conflict:\n%s", res.out)
	}
	conflicted := read(t, root, "values.yaml")

	res, err = runWith(t, root, o, update.Continue)
	if err == nil || !strings.Contains(err.Error(), "values.yaml: still has conflict markers") {
		t.Fatalf("continue before the fix: error %v, want a refusal\n%s", err, res.out)
	}
	if got := read(t, root, "values.yaml"); got != conflicted {
		t.Errorf("a refused --continue changed values.yaml:\n%s", got)
	}

	write(t, root, "values.yaml", valuesTheirs)
	if res, err := runWith(t, root, o, update.Continue); err != nil {
		t.Fatalf("continue after the fix: %v\n%s", err, res.out)
	}
	if got := subjects(t, root, start); got != "chore(deps): update autark8s to v0.0.3\nthe adopter's files" {
		t.Errorf("commits:\n%s", got)
	}
	if got := read(t, root, "values.yaml"); got != valuesTheirs {
		t.Errorf("values.yaml after the update:\n%s", got)
	}
}

func TestInterruptedLockOwnership(t *testing.T) {
	for _, ignored := range []bool{false, true} {
		for _, action := range []string{"abort", "continue"} {
			label := "new"
			if ignored {
				label = "ignored"
			}
			t.Run(label+"/"+action, func(t *testing.T) {
				root := newProject(t, pinned, "a")
				if ignored {
					write(t, root, ".git/info/exclude", "mise.lock\nkeep\n")
					write(t, root, "mise.lock", "existing")
					write(t, root, "keep", "user")
				}
				start := git(t, root, "rev-parse", "HEAD")
				o := update.Options{Releases: releases(pinned, "v0.0.3")}
				o.Run = func(dir, name string, args ...string) error {
					if name == "mise" && slices.Equal(args, []string{"lock"}) && !ignored {
						write(t, dir, "mise.lock", "new")
					}
					return errors.New("lock failed")
				}
				if _, err := runUpdate(t, root, o); err == nil || !strings.Contains(err.Error(), "lock failed") {
					t.Fatalf("lock error: %v", err)
				}
				o.Run = nil
				if action == "abort" {
					aborted(t, root, start, o)
					if !ignored {
						if _, err := os.Stat(filepath.Join(root, "mise.lock")); !os.IsNotExist(err) {
							t.Errorf("lock after abort: %v", err)
						}
					}
				} else {
					continued(t, root, start, o, "mise.toml")
					if tracked := git(t, root, "ls-files", "mise.lock") != ""; tracked == ignored {
						t.Errorf("tracked = %t", tracked)
					}
				}
				if ignored && (read(t, root, "mise.lock") != "existing" || read(t, root, "keep") != "user") {
					t.Error("ignored files changed")
				}
			})
		}
	}
}

const sidecarLock = `[[tools."pipx:ansible-core"]]
version="2.22.1"
uv={path=".mise/locks/pipx-ansible-core/2.22.1"}
[[tools.prettier]]
version="3.10.2"
aube={path=".mise/locks/prettier/3.10.2"}
`

var sidecarFiles = []string{".mise/locks/pipx-ansible-core/2.22.1/pyproject.toml", ".mise/locks/pipx-ansible-core/2.22.1/uv.lock", ".mise/locks/prettier/3.10.2/package.json", ".mise/locks/prettier/3.10.2/aube-lock.yaml"}

func writeSidecar(t *testing.T, root, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(root, path)), 0755); err != nil {
		t.Fatal(err)
	}
	write(t, root, path, text)
}

func sidecarRunner(t *testing.T) update.Runner {
	return func(root, name string, args ...string) error {
		if name != "mise" || !slices.Equal(args, []string{"lock"}) {
			return nil
		}
		write(t, root, "mise.lock", sidecarLock)
		path, err := filepath.EvalSymlinks(filepath.Join(root, "mise.lock"))
		if err != nil {
			return err
		}
		for _, file := range sidecarFiles {
			writeSidecar(t, filepath.Dir(path), file, "generated")
		}
		return nil
	}
}

func TestSidecarOwnership(t *testing.T) {
	for _, action := range []string{"continue", "abort", "untracked", "ignored", "excluded", "failure"} {
		t.Run(action, func(t *testing.T) {
			root := newProject(t, pinned)
			file := sidecarFiles[1]
			old := ".mise/locks/pipx-ansible-core/2.20.0/uv.lock"
			writeSidecar(t, root, old, "old")
			writeSidecar(t, root, sidecarFiles[0], "tracked")
			git(t, root, "add", old, sidecarFiles[0])
			git(t, root, "commit", "-qm", "existing")
			start := git(t, root, "rev-parse", "HEAD")
			if action == "ignored" || action == "excluded" {
				write(t, root, ".git/info/exclude", file+"\n")
			}
			if action == "untracked" || action == "ignored" {
				writeSidecar(t, root, file, "mine")
			}
			o := update.Options{Releases: releases(pinned, "v0.0.3"), Run: sidecarRunner(t)}
			switch action {
			case "continue", "abort":
				hook := filepath.Join(root, ".git/hooks/pre-commit")
				if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0755); err != nil {
					t.Fatal(err)
				}
				if _, err := runUpdate(t, root, o); err == nil || !strings.Contains(err.Error(), "git commit") {
					t.Fatalf("commit error: %v", err)
				}
				if err := os.Remove(hook); err != nil {
					t.Fatal(err)
				}
				if action == "abort" {
					aborted(t, root, start, o)
					if read(t, root, sidecarFiles[0]) != "tracked" {
						t.Fatal("lost original")
					}
				} else {
					continued(t, root, start, o, sidecarFiles...)
				}
			case "failure":
				o.Run = func(dir, name string, args ...string) error {
					if err := sidecarRunner(t)(dir, name, args...); err != nil {
						return err
					}
					return errors.New("interrupted lock")
				}
				if _, err := runUpdate(t, root, o); err == nil || !strings.Contains(err.Error(), "interrupted lock") {
					t.Fatalf("lock error: %v", err)
				}
				aborted(t, root, start, o)
			default:
				reason := action
				if action == "excluded" {
					reason = "ignored"
				}
				if _, err := runUpdate(t, root, o); err == nil || !strings.Contains(err.Error(), file+" is "+reason) || !strings.Contains(err.Error(), "--continue") {
					t.Fatalf("unsafe sidecar: %v", err)
				}
				if _, err := runWith(t, root, o, update.Abort); err != nil {
					t.Fatal(err)
				}
				if action != "excluded" && read(t, root, file) != "mine" {
					t.Fatal("overwrote user file")
				}
			}
			if read(t, root, old) != "old" {
				t.Fatal("lost unrelated version")
			}
		})
	}
}

func TestLockProcessExit(t *testing.T) {
	o := update.Options{Releases: releases(pinned, "v0.0.3")}
	if root := os.Getenv("AUTARK8S_TEST_EXIT_ROOT"); root != "" {
		o.Run = func(dir, name string, args ...string) error {
			if name == "mise" && slices.Equal(args, []string{"lock"}) {
				write(t, dir, "mise.lock", "partial")
				signal := os.Kill
				if os.Getenv("AUTARK8S_TEST_INTERRUPT") == "interrupt" {
					signal = os.Interrupt
				}
				self, err := os.FindProcess(os.Getpid())
				if err != nil {
					t.Fatal(err)
				}
				if err := self.Signal(signal); err != nil {
					t.Fatal(err)
				}
				time.Sleep(time.Second)
				t.Fatal("signal did not interrupt update")
			}
			return errors.New("unexpected command")
		}
		_, err := runUpdate(t, root, o)
		t.Fatal(err)
	}
	for _, signal := range []os.Signal{os.Interrupt, os.Kill} {
		for _, kind := range []string{"tracked", "ignored", "untracked", "absent"} {
			for _, action := range []string{"continue", "abort"} {
				t.Run(signal.String()+"/"+kind+"/"+action, func(t *testing.T) { checkInterruptedLock(t, o, signal, kind, action) })
			}
		}
	}
	for _, action := range []string{"replace", "tamper"} {
		t.Run(action, func(t *testing.T) { checkInterruptedLock(t, o, os.Kill, "tracked", action) })
	}
}

func checkInterruptedLock(t *testing.T, o update.Options, signal os.Signal, kind, action string) {
	t.Helper()
	root := newProject(t, pinned, "a")
	if kind != "absent" {
		write(t, root, "mise.lock", "original")
		if kind == "tracked" {
			git(t, root, "add", "mise.lock")
			git(t, root, "commit", "-m", "original")
		} else if kind == "ignored" {
			write(t, root, ".git/info/exclude", "mise.lock\n")
		}
	}
	start := git(t, root, "rev-parse", "HEAD")
	before := git(t, root, "status", "--porcelain")
	cmd := exec.Command(os.Args[0], "-test.run=^TestLockProcessExit$")
	cmd.Env = append(os.Environ(), "AUTARK8S_TEST_EXIT_ROOT="+root, "AUTARK8S_TEST_INTERRUPT="+signal.String())
	out, err := cmd.CombinedOutput()
	if err == nil || cmd.ProcessState == nil || cmd.ProcessState.Sys().(syscall.WaitStatus).Signal() != signal {
		t.Fatalf("%v %s", err, out)
	}
	path := filepath.Join(root, "mise.lock")
	if action == "tamper" {
		target, err := os.Readlink(path)
		if err != nil {
			t.Fatal(err)
		}
		work := filepath.Dir(target)
		write(t, work, "original", "substituted")
		for _, entry := range []func(update.Options) error{update.Continue, update.Abort} {
			if _, err := runWith(t, root, o, entry); err == nil || !strings.Contains(err.Error(), "original changed") {
				t.Fatalf("expected backup refusal, got %v", err)
			}
			if got, _ := os.Readlink(path); got != target || read(t, work, "original") != "substituted" {
				t.Fatal("changed lock or backup")
			}
		}
		return
	}
	if action == "replace" {
		other := t.TempDir()
		write(t, other, "keep", "safe")
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(other, "keep")
		if err := os.Symlink(target, path); err != nil {
			t.Fatal(err)
		}
		for _, entry := range []func(update.Options) error{update.Continue, update.Abort} {
			if _, err := runWith(t, root, o, entry); err == nil {
				t.Fatal("accepted foreign link")
			}
			if got, _ := os.Readlink(path); got != target || read(t, other, "keep") != "safe" {
				t.Fatal("changed foreign link or target")
			}
		}
		return
	}
	if action == "abort" {
		if _, err := runWith(t, root, o, update.Abort); err != nil {
			t.Fatal(err)
		}
		if git(t, root, "rev-parse", "HEAD") != start || git(t, root, "status", "--porcelain") != before || git(t, root, "branch", "--list", "deps/*") != "" {
			t.Fatal("abort changed project")
		}
	} else {
		next := o
		next.Run = func(dir, name string, args ...string) error {
			if name == "mise" && slices.Equal(args, []string{"lock"}) {
				write(t, dir, "mise.lock", "complete")
			}
			return nil
		}
		if kind == "ignored" || kind == "untracked" {
			_, err := runWith(t, root, next, update.Continue)
			if err == nil || !strings.Contains(err.Error(), "mise.lock is "+kind) || !strings.Contains(err.Error(), "move") || !strings.Contains(err.Error(), "--continue") {
				t.Fatalf("expected %s refusal, got %v", kind, err)
			}
			if read(t, root, "mise.lock") != "original" || git(t, root, "ls-files", "mise.lock") != "" {
				t.Fatal("changed local lock")
			}
			if err := os.Rename(path, filepath.Join(t.TempDir(), "saved")); err != nil {
				t.Fatal(err)
			}
		}
		continued(t, root, start, next, "mise.toml")
	}
	if action == "abort" && kind == "absent" {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatal("left lock")
		}
		return
	}
	want := "original"
	if action == "continue" {
		want = "complete"
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || read(t, root, "mise.lock") != want {
		t.Fatalf("want regular %s lock, got %v %v", want, info, err)
	}
	if action == "continue" && (git(t, root, "ls-files", "mise.lock") != "") != (kind != "ignored") {
		t.Fatal("wrong committed lock ownership")
	}
}

func TestEmptyLockStopsUpdate(t *testing.T) {
	root := newProject(t, pinned, "a")
	start := git(t, root, "rev-parse", "HEAD")
	o := update.Options{Releases: releases(pinned, "v0.0.3"), Run: func(dir, name string, args ...string) error {
		write(t, dir, "mise.lock", "")
		return nil
	}}
	if _, err := runUpdate(t, root, o); err == nil || !strings.Contains(err.Error(), "empty mise.lock") {
		t.Fatalf("got %v", err)
	}
	aborted(t, root, start, o)
}
