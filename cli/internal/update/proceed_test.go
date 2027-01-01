// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/buildinfo"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/update/updatetest"
)

// stepOf is a step that is a function.
type stepOf func(env Env) ([]string, error)

func (s stepOf) Apply(env Env) ([]string, error) { return s(env) }

// answeredStep is one that waits for the person's answer.
type answeredStep struct{ stepOf }

func (s answeredStep) Continue(env Env) ([]string, error) { return s.Apply(env) }

// notes is a step that adds a line on the version and the release it comes from to the file.
func notes(t *testing.T, file string) stepOf {
	return func(env Env) ([]string, error) {
		text, err := (&pinSet{root: env.Root, files: map[string][]byte{}}).read(file)
		if err != nil {
			text = nil
		}
		updatetest.Write(t, env.Root, file, string(text)+env.From+" to "+env.Version+"\n")
		return []string{file}, nil
	}
}

// failsOnce is a step that fails the first time it runs.
func failsOnce(err error) stepOf {
	ran := false
	return func(Env) ([]string, error) {
		if !ran {
			ran = true
			return nil, err
		}
		return nil, nil
	}
}

// updating is an update from v0.1.0 to the last of the versions, about to take the first, in a repository with only the pins, whose tools are locked by a function.
func updating(t *testing.T, snapshots Snapshots, versions ...string) (Options, *state, *strings.Builder) {
	t.Helper()
	o, st, out := stoppedUpdate(t, map[string]string{miseFile: pinnedMise, ansibleFile: requirementsOf(release.CollectionURL("v0.1.0"))})
	st.Todo, st.Target, st.Pending = versions, versions[len(versions)-1], nil
	o.Snapshots, o.Apply = snapshots, true
	o.Run = func(dir, _ string, args ...string) error {
		if args[0] == "lock" {
			updatetest.Write(t, dir, lockFile, updatetest.Read(t, dir, miseFile))
		}
		return nil
	}
	return o, st, out
}

// commits are the subjects of the update's commits, the first one first.
func commits(t *testing.T, root string) []string {
	t.Helper()
	log := inGit(t, root, "log", "--reverse", "--format=%s", "work..HEAD")
	if log == "" {
		return nil
	}
	return strings.Split(log, "\n")
}

func TestEachVersionIsOneCommitWithItsOwnSteps(t *testing.T) {
	t.Parallel()
	o, st, out := updating(t, Snapshots{"v0.1.1": {Steps: []Step{notes(t, "a")}}, "v0.3.0": {Steps: []Step{notes(t, "a"), notes(t, "b")}}}, "v0.1.1", "v0.2.0", "v0.3.0")
	if err := o.proceed(st); err != nil {
		t.Fatal(err)
	}
	if got, want := commits(t, o.Root), []string{commitMessage("v0.1.1"), commitMessage("v0.2.0"), commitMessage("v0.3.0")}; !slices.Equal(got, want) {
		t.Errorf("the commits are %q, want %q", got, want)
	}
	for at, want := range map[string]string{"HEAD~2:a": "v0.1.0 to v0.1.1", "HEAD~1:a": "v0.1.0 to v0.1.1", "HEAD:a": "v0.1.0 to v0.1.1\nv0.2.0 to v0.3.0", "HEAD:b": "v0.2.0 to v0.3.0",
		"HEAD~1:" + lockFile: "[tools.autark8s]\nversion = \"v0.2.0\" # ours"} {
		if got := inGit(t, o.Root, "show", at); got != want {
			t.Errorf("%s is %q, want %q", at, got, want)
		}
	}
	if left := inGit(t, o.Root, "status", "--porcelain"); left != "" {
		t.Errorf("left uncommitted:\n%s", left)
	}
	if tag, err := readTarget(o.Root); tag != "" || err != nil {
		t.Errorf("an update to %q is still in progress, %v", tag, err)
	}
	if want := "release notes:\n  v0.1.1: " + release.PageURL("v0.1.1") + "\n  v0.2.0: " + release.PageURL("v0.2.0") + "\n  v0.3.0: " + release.PageURL("v0.3.0") + "\n"; !strings.HasSuffix(out.String(), want) {
		t.Errorf("printed\n%swant at its end\n%s", out.String(), want)
	}
}

func TestAnUpdateEndsCleanlyBeforeAVersionTheProjectIsNotReadyFor(t *testing.T) {
	t.Parallel()
	unread := errors.New("cannot read the clusters")
	for name, c := range map[string]struct {
		snapshot Snapshot
		commits  int
		said     string
		err      error
	}{
		"deployed on its own": {Snapshot{DeployAlone: true}, 2, "v0.2.0 must be deployed on its own, so the update ends here, short of v0.3.0", nil},
		"a check says no":     {Snapshot{PreCheck: func(string) (string, error) { return "move the clusters: a", nil }}, 1, "move the clusters: a\nended cleanly at v0.1.1, short of v0.3.0: merge deps/autark8s,", nil},
		"a check fails":       {Snapshot{PreCheck: func(string) (string, error) { return "", unread }}, 1, "", unread},
	} {
		o, st, out := updating(t, Snapshots{"v0.2.0": c.snapshot}, "v0.1.1", "v0.2.0", "v0.3.0")
		if err := o.proceed(st); !errors.Is(err, c.err) {
			t.Errorf("%s: got %v", name, err)
		}
		if got := commits(t, o.Root); len(got) != c.commits || !strings.Contains(out.String(), c.said) {
			t.Errorf("%s: the commits are %q, printed\n%s", name, got, out.String())
		}
		if tag, err := readTarget(o.Root); (tag == "") != (c.err == nil) || err != nil {
			t.Errorf("%s: the update in progress is to %q, %v", name, tag, err)
		}
	}
}

// A stopped version runs its other steps too, waits uncommitted, and is committed once its files are fixed.
func TestAStoppedVersionIsCommittedOnceItsFilesAreFixed(t *testing.T) {
	t.Parallel()
	answer := ""
	conflicts := stepOf(func(env Env) ([]string, error) {
		updatetest.Write(t, env.Root, "merged", "<<<<<<< ours\n")
		return []string{"merged"}, &Stop{[]Unsettled{{File: "merged", Kind: Conflict}}}
	})
	asks := answeredStep{func(env Env) ([]string, error) {
		if answer == "" {
			return nil, &Stop{[]Unsettled{{File: "asked", Kind: Rechecked, Why: "answer it"}}}
		}
		updatetest.Write(t, env.Root, "asked", answer)
		return []string{"asked"}, nil
	}}
	o, st, _ := updating(t, Snapshots{"v0.2.0": {Steps: []Step{conflicts, asks, notes(t, "a")}}}, "v0.2.0", "v0.3.0")
	if err := o.proceed(st); !errors.Is(err, ErrStopped) || len(commits(t, o.Root)) > 0 || updatetest.Read(t, o.Root, "a") != "v0.1.0 to v0.2.0\n" {
		t.Fatalf("got %v, commits %q", err, commits(t, o.Root))
	}
	again := func() error {
		saved, err := loadState(o.Root)
		if err != nil {
			t.Fatal(err)
		}
		return o.continueState(saved)
	}
	says(t, "with the conflict", o.Root, again(), "fix these files first:\n  merged: still has conflict markers")
	updatetest.Write(t, o.Root, "merged", "ours\n")
	if err := again(); !errors.Is(err, ErrStopped) || len(commits(t, o.Root)) > 0 {
		t.Fatalf("without the answer: %v, commits %q", err, commits(t, o.Root))
	}
	answer = "yes\n"
	if err := again(); err != nil {
		t.Fatal(err)
	}
	if got, want := commits(t, o.Root), []string{commitMessage("v0.2.0"), commitMessage("v0.3.0")}; !slices.Equal(got, want) {
		t.Errorf("the commits are %q, want %q", got, want)
	}
	// Only the step that waited ran again.
	for file, want := range map[string]string{"merged": "ours", "asked": "yes", "a": "v0.1.0 to v0.2.0"} {
		if got := inGit(t, o.Root, "show", "HEAD~1:"+file); got != want {
			t.Errorf("%s was committed as %q, want %q", file, got, want)
		}
	}
}

func TestAFailedVersionRunsAgainFromItsFirstStep(t *testing.T) {
	t.Parallel()
	broken, ran := errors.New("disk full"), 0
	counts := stepOf(func(env Env) ([]string, error) {
		ran++
		updatetest.Write(t, env.Root, "new", fmt.Sprintf("run %d\n", ran))
		return []string{"new"}, nil
	})
	o, st, out := updating(t, Snapshots{"v0.2.0": {Steps: []Step{counts, failsOnce(broken)}}}, "v0.2.0")
	updatetest.Write(t, o.Root, "mine", "mine\n")
	if err := o.proceed(st); !errors.Is(err, broken) || !strings.HasSuffix(out.String(), "failed at v0.2.0 on branch deps/autark8s; go on or give up:\n"+goOn) {
		t.Fatalf("got %v, printed\n%s", err, out.String())
	}
	saved, err := loadState(o.Root)
	if err != nil || !slices.Contains(saved.Pending.Changed, "new") || !slices.Equal(saved.Pending.UntrackedBefore, []string{"mine"}) {
		t.Fatalf("the state holds %+v, %v", saved, err)
	}
	if err := o.continueState(saved); err != nil {
		t.Fatal(err)
	}
	if got := inGit(t, o.Root, "show", "--name-only", "--format=", "HEAD"); !strings.Contains(got, "\nnew") || strings.Contains(got, "mine") {
		t.Errorf("the commit holds\n%s", got)
	}
	if got := inGit(t, o.Root, "show", "HEAD:new"); got != "run 2" {
		t.Errorf("the first step's file was committed as %q, want what its second run wrote", got)
	}
}

// A value raised before the target would meet the merges of the versions in between.
func TestTheVersionsOfTheCorePartsAreRaisedWithTheTargetAlone(t *testing.T) {
	t.Parallel()
	const behind = "0000000000000000000000000000000000000000"
	starter := func(tag string) string {
		text, err := project.Requirements(project.Platform{Release: tag})
		if err != nil {
			t.Fatal(err)
		}
		return string(text)
	}
	older := regexp.MustCompile(`version: [0-9a-f]{40} # \S+`).ReplaceAllString(starter("v0.1.0"), "version: "+behind+" # 0.0.1")
	o, st, _ := updating(t, Snapshots{"v0.1.1": {RaisesVersions: true}}, "v0.1.1", "v0.2.0")
	updatetest.Write(t, o.Root, ansibleFile, older)
	inGit(t, o.Root, "commit", "-q", "-a", "-m", "older")
	if err := o.proceed(st); err != nil {
		t.Fatal(err)
	}
	before, at := inGit(t, o.Root, "show", "HEAD~1:"+ansibleFile), inGit(t, o.Root, "show", "HEAD:"+ansibleFile)
	if strings.Count(before, behind) != strings.Count(older, behind) || !strings.Contains(before, behind) || at != strings.TrimSpace(starter("v0.2.0")) {
		t.Errorf("before the target:\n%s\nat it:\n%s", before, at)
	}
}

// releasesOf lists the releases, or fails without any.
type releasesOf []release.Release

func (r releasesOf) List() ([]release.Release, error) {
	if len(r) == 0 {
		return nil, errors.New("no network")
	}
	return r, nil
}

func TestARefusedUpdateChangesNothing(t *testing.T) {
	t.Parallel()
	all := signed{digests: map[string]string{release.PlatformArtifact + ":v0.2.0": "sha256:p", release.ModuleArtifact + ":v0.2.0": "sha256:m"}, tools: map[string]bool{"v0.2.0": true}}
	for name, c := range map[string]struct {
		change func(o *Options)
		want   string
	}{
		"a file of the person's where it writes": {func(o *Options) { updatetest.Write(t, o.Root, "AGENTS.md", "") },
			"git does not track these files, and they are where an update writes, so --abort could not bring them back; commit them, stash them with git stash -u, or move them out of the project first:\n  AGENTS.md"},
		"no list of releases":   {func(o *Options) { o.Releases = releasesOf{} }, "no network"},
		"a target it has not":   {func(o *Options) { o.To = "v0.9.0" }, "--to: GitHub lists no release v0.9.0"},
		"a release without one": {func(o *Options) { o.Snapshots = Snapshots{"v0.1.1": {}} }, "v0.1.1 is not listed on GitHub any more; it falls between v0.1.0 and v0.2.0"},
		"a check that says no": {func(o *Options) {
			o.Snapshots = Snapshots{"v0.2.0": {PreCheck: func(string) (string, error) { return "move the clusters: a", nil }}}
		}, "move the clusters: a"},
		"an unsigned release":   {func(o *Options) { o.Verify = signed{} }, "v0.2.0: autark8s-tools is not verified: no valid signature"},
		"another release's CLI": {func(o *Options) { o.Build, o.StartedBy = buildinfo.Parse("v0.1.1"), "v0.1.0" }, "started as the CLI of v0.2.0, but this is v0.1.1; a run does not start another"},
	} {
		root := repoOf(t, map[string]string{miseFile: pinnedMise, ansibleFile: requirementsOf(release.CollectionURL("v0.1.0"))})
		o := Options{Root: root, Out: &strings.Builder{}, Build: buildinfo.Parse("v0.2.0"), Releases: releasesOf(listing("v0.1.0", "v0.2.0")), Verify: all}
		c.change(&o)
		before := inGit(t, root, "status", "--porcelain")
		says(t, name, root, Run(o), c.want)
		if after := inGit(t, root, "status", "--porcelain"); after != before || inGit(t, root, "branch", "--format=%(refname:short)") != "work" {
			t.Errorf("%s: the project has the branches %s and the changes\n%s", name, inGit(t, root, "branch"), after)
		}
		if tag, err := readTarget(root); tag != "" || err != nil {
			t.Errorf("%s: an update to %q is in progress, %v", name, tag, err)
		}
	}
}
