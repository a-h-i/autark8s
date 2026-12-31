// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package check

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

func TestAnInterruptedCheckLeavesNoToolRunningThatIgnoredSIGTERM(t *testing.T) {
	grace := termGrace
	termGrace = 200 * time.Millisecond
	t.Cleanup(func() { termGrace = grace })
	checks, state := t.TempDir(), t.TempDir()
	pidFile := filepath.Join(state, "pid")
	script := "check_stubborn() {\n  trap '' TERM\n  sleep 60 &\n  echo $! >" + pidFile + "\n  wait\n}\n"
	if err := os.WriteFile(filepath.Join(checks, "stubborn.sh"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		for ctx.Err() == nil {
			if _, err := os.Stat(pidFile); err == nil {
				cancel()
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()

	_, err := Run(ctx, tool.Plain(t.TempDir()), release.GitHub{}, Options{Folders: []string{checks}, Only: []string{"stubborn", "topology-schema"}})
	if err == nil {
		t.Error("an interrupted run passed")
	}

	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); alive(pid); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("the check's sleep, pid %d, outlived the run", pid)
		}
	}
}

func TestAnInterruptStopsTheBuildsTheChecksShare(t *testing.T) {
	grace := termGrace
	termGrace = 200 * time.Millisecond
	t.Cleanup(func() { termGrace = grace })
	bin, trees, state := t.TempDir(), t.TempDir(), t.TempDir()
	folder := filepath.Join(trees, "ci", "kubernetes", "ci")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	pidFile := filepath.Join(state, "pid")
	for file, text := range map[string]string{
		filepath.Join(folder, "kustomization.yaml"): "",
		filepath.Join(bin, "kustomize"):             "#!/bin/sh\ntrap '' TERM\nsleep 60 &\necho $! >" + pidFile + "\nwait\n",
	} {
		tooltest.WriteProgram(t, file, text)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		for ctx.Err() == nil {
			if raw, err := os.ReadFile(pidFile); err == nil && strings.HasSuffix(string(raw), "\n") {
				cancel()
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()

	env := tool.Plain(t.TempDir())
	started := time.Now()
	if err := layOutBuilds(ctx, env.With("PATH", bin+":"+env.Get("PATH")), trees, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(started); took > 10*time.Second {
		t.Errorf("the interrupted builds took %s to end", took)
	}
	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); alive(pid); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("what the build started, pid %d, outlived the run", pid)
		}
	}
}

// alive says whether pid is a process that has not exited; a zombie has.
func alive(pid int) bool {
	if syscall.Kill(pid, 0) != nil {
		return false
	}
	stat, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if err != nil {
		return true
	}
	_, after, _ := strings.Cut(string(stat), ") ")
	return !strings.HasPrefix(after, "Z")
}

func TestTopologySchemaFileSelection(t *testing.T) {
	for _, inGit := range []bool{false, true} {
		t.Run(strconv.FormatBool(inGit), func(t *testing.T) {
			root := t.TempDir()
			if inGit {
				for _, key := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE"} {
					t.Setenv(key, "")
					os.Unsetenv(key)
				}
				if err := exec.Command("git", "init", "-q", root).Run(); err != nil {
					t.Fatal(err)
				}
			}
			dir := filepath.Join(root, "topology", "hosts")
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "broken"), []byte("address: private-marker\n"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("../../broken", filepath.Join(dir, "linked.yaml")); err != nil {
				t.Fatal(err)
			}
			results, err := Run(t.Context(), tool.Plain(root), release.GitHub{}, Options{Only: []string{"topology-schema"}})
			if err != nil || len(results) != 1 || results[0].Passed == inGit || inGit && !strings.Contains(results[0].Output, "linked.yaml") || strings.Contains(results[0].Output, "private-marker") {
				t.Fatalf("checks: %v %v", results, err)
			}
		})
	}
}

func TestAChecksFolderIsNotReadAsAPattern(t *testing.T) {
	parent := t.TempDir()
	folder := filepath.Join(parent, "checks[1]")
	for _, script := range []string{filepath.Join(folder, "ours.sh"), filepath.Join(parent, "checks1", "theirs.sh")} {
		if err := os.MkdirAll(filepath.Dir(script), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(script, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	files, err := checks([]string{folder})
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(folder, "ours.sh"); files["ours"].origin != want {
		t.Errorf("ours is from %q, want %q", files["ours"].origin, want)
	}
	if _, ok := files["theirs"]; ok {
		t.Error("a check of another folder is registered")
	}
}

func TestACheckThatCannotStartSaysWhy(t *testing.T) {
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, "ours.sh"), []byte("check_ours() { :; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	results, err := Run(t.Context(), tool.Plain(t.TempDir()), release.GitHub{}, Options{Folders: []string{folder}, Only: []string{"ours"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Passed || !strings.Contains(results[0].Output, `"bash": executable file not found`) {
		t.Errorf("results %+v, want a failure that names bash", results)
	}
}

func TestAFailedChecksOutputIsOnlyWhatItPrinted(t *testing.T) {
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, "ours.sh"), []byte("check_ours() { echo broken; return 3; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	results, err := Run(t.Context(), tool.Plain(t.TempDir()), release.GitHub{}, Options{Folders: []string{folder}, Only: []string{"ours"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Passed || results[0].Output != "broken" {
		t.Errorf("results %+v, want a failure with the output %q", results, "broken")
	}
}
