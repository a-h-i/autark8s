// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package check

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/platform"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

// runAll runs the checks to their end, and returns their results in name order.
func runAll(ctx context.Context, env tool.Env, opts Options) ([]Result, error) {
	run, err := Start(ctx, env, release.GitHub{}, opts)
	if err != nil {
		return nil, err
	}
	return drain(run), ctx.Err()
}

func drain(run *Run) []Result {
	var results []Result
	for r := range run.Results {
		results = append(results, r)
	}
	slices.SortFunc(results, func(a, b Result) int { return strings.Compare(a.Name, b.Name) })
	return results
}

// waitFor waits until something has made the file.
func waitFor(t *testing.T, file string) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if _, err := os.Stat(file); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("nothing made %s", file)
		}
	}
}

// testProject is a project whose cluster ci pins a release that is not in the cache, with the platform's files in a folder
// that FolderVar names, and stub tools.
type testProject struct{ root, bin, state string }

func newProject(t *testing.T) testProject {
	t.Helper()
	p := testProject{root: t.TempDir(), bin: t.TempDir(), state: t.TempDir()}
	source := t.TempDir()
	for file, text := range map[string]string{
		filepath.Join(p.root, "kubernetes/ci/ci.autark8s.yaml"): "kind: OCIRepository\nspec:\n  url: oci://registry.test/autark8s/kubernetes\n  ref:\n    tag: v1.2.3\n    digest: sha256:" + strings.Repeat("a", 64) +
			"\n  verify:\n    provider: cosign\n    matchOIDCIdentity:\n      - issuer: x\n        subject: y\n",
		filepath.Join(p.root, "kubernetes/ci/kustomization.yaml"): "",
		filepath.Join(source, "cluster/kustomization.yaml"):       "",
	} {
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", p.bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv(platform.FolderVar, source)
	p.program(t, "kustomize", "echo built\n")
	return p
}

func (p testProject) program(t *testing.T, name, script string) {
	t.Helper()
	tooltest.WriteProgram(t, filepath.Join(p.bin, name), "#!/bin/sh\n"+script)
}

// start starts the checks of an adopter's folder, each given as its name and the body of its function.
func (p testProject) start(t *testing.T, ctx context.Context, scripts map[string]string) *Run {
	t.Helper()
	opts := Options{Folders: []string{t.TempDir()}}
	for name, body := range scripts {
		if err := os.WriteFile(filepath.Join(opts.Folders[0], name+".sh"), []byte("check_"+name+"() {\n"+body+"\n}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		opts.Only = append(opts.Only, name)
	}
	run, err := Start(ctx, tool.Plain(p.root), release.GitHub{}, opts)
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func TestOnlyTheChecksThatReadTheTreesWaitForARelease(t *testing.T) {
	p := newProject(t)
	t.Setenv(platform.FolderVar, "")
	release := filepath.Join(p.state, "release")
	p.program(t, "cosign", "while [ ! -e "+release+" ]; do sleep 0.01; done\necho 'Error: Get \"https://registry.test/v2/\": dial tcp: connect: connection refused' >&2\nexit 1\n")
	helper := filepath.Join(p.state, "helper.sh")
	if err := os.WriteFile(helper, []byte("tree_of() { cluster_tree \"$1\"; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run := p.start(t, t.Context(), map[string]string{
		"plain":   "return 0",
		"fault":   "cluster_tree ci >/dev/null || echo 'a fault elsewhere'; return 1",
		"reads":   "cluster_tree ci >/dev/null || return 0",
		"sources": "source " + helper + "\ntree_of ci >/dev/null || return 0",
	})
	if first := <-run.Results; first.Name != "plain" || first.Verdict != Pass {
		t.Fatalf("while the release is awaited, the first result is %+v, want plain to pass", first)
	}
	if err := os.WriteFile(release, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	results := drain(run)
	if len(results) != 3 || results[0].Verdict != Fail || results[0].Output != "a fault elsewhere" {
		t.Fatalf("results %+v, want three, of which fault fails with its own output", results)
	}
	for _, r := range results[1:] {
		if r.Verdict != NotRun || len(r.Missing) != 1 || !strings.Contains(r.Missing[0], "release for ci could not be fetched") || !strings.Contains(r.Missing[0], "connection refused") {
			t.Errorf("%+v, want it not run because ci's release could not be fetched", r)
		}
	}
}

func TestARunWithoutAReaderFetchesAndBuildsNothing(t *testing.T) {
	p := newProject(t)
	t.Setenv(platform.FolderVar, "")
	used := filepath.Join(p.state, "used")
	for _, name := range []string{"cosign", "flux", "kustomize"} {
		p.program(t, name, "echo "+name+" >>"+used+"\n")
	}
	if results := drain(p.start(t, t.Context(), map[string]string{"plain": "return 0"})); len(results) != 1 || results[0].Verdict != Pass {
		t.Errorf("results %+v, want plain to pass", results)
	}
	if said, err := os.ReadFile(used); err == nil {
		t.Errorf("the run used %s", said)
	}
}

func TestAFolderThatDoesNotBuildHoldsUpOnlyTheChecksThatReadBuilds(t *testing.T) {
	p := newProject(t)
	p.program(t, "kustomize", "echo 'Error: no such resource' >&2\nexit 1\n")
	results := drain(p.start(t, t.Context(), map[string]string{
		"builds": `cluster_build "$(cluster_tree ci)/kubernetes/ci" >/dev/null 2>&1 || return 0`,
		"trees":  `[[ -d $(cluster_tree ci)/kubernetes/autark8s/cluster ]]`,
	}))
	want := []Result{
		{Name: "builds", Verdict: NotRun, Missing: []string{"kubernetes/ci does not build: Error: no such resource"}},
		{Name: "trees", Verdict: Pass},
	}
	if !reflect.DeepEqual(results, want) {
		t.Errorf("results %+v, want %+v", results, want)
	}
}

func TestAFolderThatBuildsWithAWarningIsBuiltAgainByTheCheck(t *testing.T) {
	p := newProject(t)
	p.program(t, "kustomize", "echo '# Warning: old field' >&2\necho built\n")
	results := drain(p.start(t, t.Context(), map[string]string{"ours": `cluster_build "$(cluster_tree ci)/kubernetes/ci"; return 1`}))
	if len(results) != 1 || !strings.Contains(results[0].Output, "old field") || !strings.Contains(results[0].Output, "built") {
		t.Errorf("results %+v, want the build and its warning", results)
	}
}

func TestACheckNotSeenAsAReaderFailsWhenItReadsTheTrees(t *testing.T) {
	for _, helper := range []string{"tree", "build", "builds"} {
		t.Run(helper, func(t *testing.T) {
			p := newProject(t)
			results := drain(p.start(t, t.Context(), map[string]string{"ours": `prefix=cluster; "${prefix}_` + helper + `" ci >/dev/null 2>&1 | cat; return 0`}))
			if len(results) != 1 || results[0].Verdict != Fail || !strings.Contains(results[0].Output, "was not prepared") {
				t.Errorf("results %+v, want a failure that says that nothing was prepared", results)
			}
		})
	}
}

func TestNoMoreChecksRunAtOnceThanThereArePlaces(t *testing.T) {
	procs := runtime.GOMAXPROCS(1)
	t.Cleanup(func() { runtime.GOMAXPROCS(procs) })
	p := newProject(t)
	active := filepath.Join(p.state, "active")
	if err := os.Mkdir(active, 0o755); err != nil {
		t.Fatal(err)
	}
	scripts := map[string]string{}
	for i := range 12 {
		// Each waits until four have run together, then a moment longer, and fails when a fifth is there.
		scripts[fmt.Sprintf("c%d", i)] = `local me=` + active + `/$RANDOM$RANDOM seen
  : >"$me"
  until [[ -e ` + p.state + `/four ]]; do
    seen=$(find ` + active + ` -type f | wc -l)
    ((seen < 4)) || : >` + p.state + `/four
  done
  sleep 0.05
  seen=$(find ` + active + ` -type f | wc -l)
  rm "$me"
  echo "$seen at once"
  ((seen <= 4))`
	}
	results := drain(p.start(t, t.Context(), scripts))
	for _, r := range results {
		if r.Verdict != Pass {
			t.Errorf("%s: %s, want at most 4", r.Name, r.Output)
		}
	}
	if len(results) != 12 {
		t.Errorf("%d results, want 12", len(results))
	}
}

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

	_, err := runAll(ctx, tool.Plain(t.TempDir()), Options{Folders: []string{checks}, Only: []string{"stubborn", "topology-schema"}})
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
	p := newProject(t)
	pidFile := filepath.Join(p.state, "pid")
	p.program(t, "kustomize", "trap '' TERM\nsleep 60 &\necho $! >"+pidFile+".new\nmv "+pidFile+".new "+pidFile+"\nwait\n")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	run := p.start(t, ctx, map[string]string{"ours": `cluster_build "$(cluster_tree ci)/kubernetes/ci"`})
	waitFor(t, pidFile)
	cancel()
	if results := drain(run); len(results) > 0 {
		t.Errorf("an interrupted check has the results %+v", results)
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
			results, err := runAll(t.Context(), tool.Plain(root), Options{Only: []string{"topology-schema"}})
			if err != nil || len(results) != 1 || (results[0].Verdict == Pass) == inGit || inGit && !strings.Contains(results[0].Output, "linked.yaml") || strings.Contains(results[0].Output, "private-marker") {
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
	results, err := runAll(t.Context(), tool.Plain(t.TempDir()), Options{Folders: []string{folder}, Only: []string{"ours"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Verdict != Fail || !strings.Contains(results[0].Output, `"bash": executable file not found`) {
		t.Errorf("results %+v, want a failure that names bash", results)
	}
}

func TestAFailedChecksOutputIsOnlyWhatItPrinted(t *testing.T) {
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, "ours.sh"), []byte("check_ours() { echo broken; return 3; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	results, err := runAll(t.Context(), tool.Plain(t.TempDir()), Options{Folders: []string{folder}, Only: []string{"ours"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Verdict != Fail || results[0].Output != "broken" {
		t.Errorf("results %+v, want a failure with the output %q", results, "broken")
	}
}
