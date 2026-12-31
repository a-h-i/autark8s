// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/buildinfo"
	"github.com/a-h-i/autark8s/cli/internal/update/updatetest"
)

// stoppedUpdate is a project whose update from the branch work to v0.2.0 is stopped with nothing changed yet.
func stoppedUpdate(t *testing.T, files map[string]string) (Options, *state, *strings.Builder) {
	t.Helper()
	root := repoOf(t, files)
	start, detached, branch, err := startBranch(root)
	if err != nil {
		t.Fatal(err)
	}
	st := &state{Start: start, Detached: detached, Branch: branch, StartedBy: "v0.1.0", From: "v0.1.0", Target: "v0.2.0", Todo: []string{"v0.2.0"}, Pending: &pending{Version: "v0.2.0"}}
	if err := st.save(root); err != nil {
		t.Fatal(err)
	}
	out := &strings.Builder{}
	return Options{Root: root, Out: out, Build: buildinfo.Parse("v0.2.0")}, st, out
}

const goOn = "go on:   mise exec autark8s@v0.1.0 -- autark8s update --continue\ngive up: mise exec autark8s@v0.1.0 -- autark8s update --abort\n"

func TestAbortBringsTheProjectBackAsItWas(t *testing.T) {
	t.Parallel()
	o, st, out := stoppedUpdate(t, map[string]string{"mise.toml": "a\n", "conflicted": "a\n", "asked": "a\n"})
	updatetest.Write(t, o.Root, "mine", "mine\n")
	st.Pending.UntrackedBefore = []string{"mine"}
	st.Pending.Changed = []string{"mise.toml", "made/new", "mine", "gone"}
	st.Pending.Named, st.Pending.Rechecked = []string{"conflicted"}, []string{"asked"}
	for _, file := range []string{"mise.toml", "conflicted", "asked", "made/new", "made since"} {
		updatetest.Write(t, o.Root, file, "b\n")
	}
	if err := o.abortState(st); err != nil {
		t.Fatal(err)
	}
	if head := inGit(t, o.Root, "symbolic-ref", "--short", "HEAD"); head != "work" || inGit(t, o.Root, "branch", "--list", st.Branch) != "" {
		t.Errorf("HEAD is %s, and the branches are %s", head, inGit(t, o.Root, "branch"))
	}
	if left := inGit(t, o.Root, "status", "--porcelain"); left != "?? \"made since\"\n?? mine" {
		t.Errorf("left:\n%s\nwant only the files the update did not make", left)
	}
	if tag, err := readTarget(o.Root); tag != "" || err != nil {
		t.Errorf("an update to %q is still in progress, %v", tag, err)
	}
	if want := "update aborted: back on work, branch deps/autark8s deleted\n"; out.String() != want {
		t.Errorf("printed %q, want %q", out.String(), want)
	}
}

func TestAbortRefusesToDiscardAChangeTheUpdateDidNotMake(t *testing.T) {
	t.Parallel()
	o, st, _ := stoppedUpdate(t, map[string]string{"mise.toml": "a\n", "notes.txt": "a\n"})
	st.Pending.Changed = []string{"mise.toml"}
	updatetest.Write(t, o.Root, "mise.toml", "b\n")
	updatetest.Write(t, o.Root, "notes.txt", "b\n")
	says(t, "a changed file", o.Root, o.abortState(st), "these tracked files differ from HEAD and no step of the stopped version changed them, so --abort would discard your changes; commit, stash or undo them first:\n  notes.txt")
	if text := updatetest.Read(t, o.Root, "notes.txt"); text != "b\n" || inGit(t, o.Root, "symbolic-ref", "--short", "HEAD") != st.Branch {
		t.Errorf("the refusal changed the project: %q", text)
	}
}

func TestAbortOfAnUpdateFromACommitGoesBackToItWithoutTheBranch(t *testing.T) {
	t.Parallel()
	o, st, _ := stoppedUpdate(t, nil)
	st.Start, st.Detached = inGit(t, o.Root, "rev-parse", "work"), true
	inGit(t, o.Root, "checkout", "-q", "work")
	inGit(t, o.Root, "branch", "-D", st.Branch)
	if err := o.abortState(st); err != nil {
		t.Fatal(err)
	}
	if head := inGit(t, o.Root, "rev-parse", "--abbrev-ref", "HEAD"); head != "HEAD" || inGit(t, o.Root, "rev-parse", "HEAD") != st.Start {
		t.Errorf("HEAD is %s, want the commit %s", head, st.Start)
	}
}

func TestAnUpdateGoesOnOnlyFromWhereItStopped(t *testing.T) {
	t.Parallel()
	project := map[string]string{"mise.toml": "[tools.autark8s]\nversion = \"v0.1.0\"\n", "values.yaml": "a: 1\n"}
	for name, c := range map[string]struct {
		change func(o Options, st *state)
		want   string
	}{
		"another branch": {func(o Options, _ *state) { inGit(t, o.Root, "checkout", "-q", "work") },
			"HEAD is work, not the update's branch deps/autark8s; check it out first"},
		"a commit since": {func(o Options, _ *state) { inGit(t, o.Root, "commit", "-q", "--allow-empty", "-m", "mine") },
			"HEAD is <head>, not <start>, where the update stopped; undo the commits made since with `git reset --soft <start>`"},
		"a file still in conflict": {func(o Options, st *state) {
			updatetest.Write(t, o.Root, "values.yaml", "<<<<<<< ours\na: 1\n")
			st.Pending.Stopped, st.Pending.Named = true, []string{"values.yaml"}
		}, "fix these files first:\n  values.yaml: still has conflict markers"},
		"a pin on a folder": {func(o Options, _ *state) {
			updatetest.Write(t, o.Root, "mise.toml", "include = [\"../autark8s/autark8s-tools/mise.toml\"]\n")
		}, "the project pins a folder of the platform, not a release; it follows that checkout and cannot be updated:\n  mise.toml: include ../autark8s/autark8s-tools/mise.toml"},
		"an unstaged change of the person's": {func(o Options, st *state) {
			updatetest.Write(t, o.Root, "values.yaml", "a: 2\n")
			updatetest.Write(t, o.Root, "mise.toml", project["mise.toml"]+"# pinned\n")
			st.Pending.Changed = []string{"mise.toml"}
		}, "these tracked files have unstaged changes that no step of the update reported as its own; in <root>, stage each with `git add <file>` to commit it with the update, or set it aside with `git stash push -- <file>`, then run --continue again:\n  values.yaml"},
	} {
		o, st, _ := stoppedUpdate(t, project)
		start := inGit(t, o.Root, "rev-parse", "HEAD")
		c.change(o, st)
		want := strings.NewReplacer("<head>", inGit(t, o.Root, "rev-parse", "HEAD"), "<start>", start).Replace(c.want)
		says(t, name, o.Root, o.continueState(st), want)
	}
}

func TestAStagedChangeIsCommittedWithTheUpdate(t *testing.T) {
	t.Parallel()
	broken := errors.New("disk full")
	o, st, _ := updating(t, Snapshots{"v0.2.0": {Steps: []Step{failsOnce(broken)}}}, "v0.2.0")
	updatetest.Write(t, o.Root, "values.yaml", "a: 1\n")
	inGit(t, o.Root, "add", "values.yaml")
	inGit(t, o.Root, "commit", "-q", "-m", "values")
	if err := o.proceed(st); !errors.Is(err, broken) {
		t.Fatal(err)
	}
	updatetest.Write(t, o.Root, "values.yaml", "a: 2\n")
	inGit(t, o.Root, "add", "values.yaml")
	saved, err := loadState(o.Root)
	if err != nil {
		t.Fatal(err)
	}
	if err := o.continueState(saved); err != nil {
		t.Fatal(err)
	}
	if got := inGit(t, o.Root, "log", "-1", "--format=%s"); got != commitMessage("v0.2.0") {
		t.Errorf("the last commit is %q", got)
	}
	if got := inGit(t, o.Root, "show", "HEAD:values.yaml"); got != "a: 2" {
		t.Errorf("the update committed %q, want what was staged", got)
	}
}

func TestAStopSaysWhatToFixAndIsKept(t *testing.T) {
	t.Parallel()
	o, st, out := stoppedUpdate(t, nil)
	st.Taken = []string{"v0.1.1", "v0.1.2"}
	st.Pending.Named = []string{"fixed before"}
	stopped := []Unsettled{{File: "values.yaml", Kind: Conflict}, {File: "autark8s.yaml", Why: "set the ingest"}, {File: "own.sh", Kind: Rechecked, Why: "take it out"}, {File: "b.yaml", Kind: Conflict}}
	if err := o.stop(st, "v0.2.0", stopped); !errors.Is(err, ErrStopped) {
		t.Errorf("got %v", err)
	}
	want := "stopped at v0.2.0 on branch deps/autark8s; committed: v0.1.1, v0.1.2\nfix these files, then go on or give up:\n" +
		"  values.yaml: conflict\n  autark8s.yaml: set the ingest\n  own.sh: take it out\n  b.yaml: conflict\nhow to settle a conflict: " + runbookURL + "\n" + goOn
	if out.String() != want {
		t.Errorf("printed\n%swant\n%s", out.String(), want)
	}
	saved, err := loadState(o.Root)
	if err != nil {
		t.Fatal(err)
	}
	if p := saved.Pending; !p.Stopped || !slices.Equal(p.Named, []string{"values.yaml", "autark8s.yaml", "b.yaml"}) || !slices.Equal(p.Rechecked, []string{"own.sh"}) {
		t.Errorf("the state holds %+v", p)
	}
	if got, want := (&Stop{stopped[:2]}).Error(), "stopped: values.yaml: conflict; autark8s.yaml: set the ingest"; got != want {
		t.Errorf("the stop is %q, want %q", got, want)
	}
}

func TestAFailureKeepsWhatItsEarlierStepsStoppedOn(t *testing.T) {
	t.Parallel()
	cause := errors.New("no network")
	for name, c := range map[string]struct {
		stopped []Unsettled
		want    string
	}{
		"alone":        {nil, "failed at v0.2.0 on branch deps/autark8s; go on or give up:\n" + goOn},
		"after a stop": {[]Unsettled{{File: "autark8s.yaml", Why: "set it"}}, "failed at v0.2.0 on branch deps/autark8s; fix these files, then go on or give up:\n  autark8s.yaml: set it\n" + goOn},
	} {
		o, st, out := stoppedUpdate(t, nil)
		if err := o.failed(st, "v0.2.0", cause, c.stopped); !errors.Is(err, cause) || err.Error() != "v0.2.0: no network" {
			t.Errorf("%s: got %v", name, err)
		}
		if out.String() != c.want {
			t.Errorf("%s: printed\n%swant\n%s", name, out.String(), c.want)
		}
		if saved, err := loadState(o.Root); err != nil || saved.Pending.Stopped || len(saved.Pending.Named) != len(c.stopped) {
			t.Errorf("%s: the state holds %+v, %v", name, saved, err)
		}
	}
}

func TestAnotherUpdateIsRefusedWhileOneIsStopped(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		st   state
		want string
	}{
		"at a version":     {state{StartedBy: "v0.1.0", Pending: &pending{Version: "v0.2.0"}, Todo: []string{"v0.3.0"}}, "v0.2.0 on branch b; go on or give up before starting another:\n" + goOn},
		"between versions": {state{StartedBy: "dev", Todo: []string{"v0.3.0"}}, "v0.3.0 on branch b; go on or give up before starting another:\ngo on:   autark8s update --continue\ngive up: autark8s update --abort\n"},
	} {
		var out strings.Builder
		c.st.Branch = "b"
		if err := (Options{Out: &out}).refuseStopped(&c.st); !errors.Is(err, ErrStopped) {
			t.Errorf("%s: got %v", name, err)
		}
		if want := "an update is stopped at " + c.want; out.String() != want {
			t.Errorf("%s: printed\n%swant\n%s", name, out.String(), want)
		}
	}
}

func TestOnlyTheTargetsCLIReadsTheState(t *testing.T) {
	t.Parallel()
	o, _, _ := stoppedUpdate(t, nil)
	read := func(st *state) error {
		if st.Branch != "deps/autark8s" {
			t.Errorf("read %+v", st)
		}
		return nil
	}
	if err := o.inTargetsCLI("v0.2.0", nil, read); err != nil {
		t.Error(err)
	}
	says(t, "a target that is no release", o.Root, o.inTargetsCLI("latest", nil, read), "the stopped update's target: "+errorOf(parseVersion("latest")))
	path, err := stateFile(o.Root)
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct{ saved, want string }{
		"another build's":  {`{"Target":"v0.2.0","Branch":"b","Later":1}`, "\ngo on or give up with the CLI of v0.2.0: mise exec autark8s@v0.2.0 -- autark8s update --continue (or --abort)\nor check b by hand and remove " + filepath.Dir(path)},
		"what is no state": {`[`, "\nor check the update's branch by hand and remove " + filepath.Dir(path)},
	} {
		if err := os.WriteFile(path, []byte(c.saved), 0o600); err != nil {
			t.Fatal(err)
		}
		err := o.inTargetsCLI("v0.2.0", nil, read)
		if err == nil || !strings.HasPrefix(err.Error(), path+" was saved by another build of autark8s, and this one cannot read it: ") || !strings.HasSuffix(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %s", name, err, c.want)
		}
	}
	// The target file alone is what is left of an update whose end was interrupted.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := o.inTargetsCLI("v0.2.0", nil, read); !errors.Is(err, errNoUpdate) {
		t.Errorf("without a state: %v", err)
	}
	if tag, err := o.stoppedTarget(); tag != "" || !errors.Is(err, errNoUpdate) {
		t.Errorf("the target %q is left, %v", tag, err)
	}
}

func errorOf(_ any, err error) string { return err.Error() }
