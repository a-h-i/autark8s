// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update_test

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"text/template"

	"github.com/a-h-i/autark8s/cli/internal/component"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/update"
)

const (
	requirementsFile = "ansible/requirements.yml"
	yqPatch          = "kubernetes/a/apps/lgtm/alertmanager-patch.yaml"
	forgejoPatch     = "kubernetes/b/apps/forgejo/image-patch.yaml"
	noCommit         = "0000000000000000000000000000000000000000"
	noDigest         = "sha256:0000000000000000000000000000000000000000000000000000000000000000"
)

var (
	pinnedCommit = regexp.MustCompile(`version: [0-9a-f]{40} # \S+`)
	yqImage      = regexp.MustCompile(`mikefarah/yq:[^@\s]+@sha256:[0-9a-f]+`)
)

// newStarters returns the two files the update raises as a new project of the release gets them.
func newStarters(t *testing.T, tag string) map[string]string {
	t.Helper()
	requirements, err := project.Requirements()
	if err != nil {
		t.Fatal(err)
	}
	yq, err := component.StarterFile("lgtm/alertmanager-patch.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return map[string]string{
		requirementsFile: replaceOnce(t, string(requirements), release.CollectionURL(""), release.CollectionURL(tag)),
		yqPatch:          string(yq),
	}
}

// older returns the two files with every version behind.
func older(t *testing.T, tag string) map[string]string {
	files := newStarters(t, tag)
	files[requirementsFile] = pinnedCommit.ReplaceAllString(files[requirementsFile], "version: "+noCommit+" # 0.0.1")
	files[yqPatch] = yqImage.ReplaceAllString(files[yqPatch], "mikefarah/yq:0.0.1@"+noDigest)
	return files
}

// versionsProject is a committed project at v0.2.0 with clusters a and b and the files.
func versionsProject(t *testing.T, files map[string]string) string {
	t.Helper()
	root := newProject(t, "v0.2.0", "a", "b")
	commitFiles(t, root, files)
	return root
}

func raiseTo(t *testing.T, root string, tags ...string) outcome {
	t.Helper()
	res, err := runUpdate(t, root, update.Options{Releases: releases(tags...), Snapshots: update.Registered(), Apply: true, To: tags[len(tags)-1]})
	if err != nil {
		t.Fatalf("%v\n%s", err, res.out)
	}
	return res
}

// legacyText is the file a project of v0.2.0 has, from its template in testdata.
func legacyText(t *testing.T, file string) string {
	t.Helper()
	tmpl, err := template.New(file).Delims("[[", "]]").ParseFiles(filepath.Join("testdata", file))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	data := map[string]string{"Release": "v0.2.0", "Repository": release.Repository, "Folder": "", "Collection": release.CollectionURL("v0.2.0")}
	if err := tmpl.Execute(&out, data); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// raiseTexts raises the files, over the mise.toml and requirements of a v0.2.0 project, and returns them and the lines that say what was left.
func raiseTexts(t *testing.T, files map[string]string) (map[string]string, []string) {
	t.Helper()
	texts := map[string]string{"mise.toml": legacyText(t, "legacy-mise.toml.tmpl"), requirementsFile: legacyText(t, "legacy-requirements.yml.tmpl")}
	maps.Copy(texts, files)
	var out bytes.Buffer
	raised, err := update.RaiseTexts(&out, t.TempDir(), texts)
	if err != nil {
		t.Fatal(err)
	}
	return raised, leftLines(out.String())
}

func assertTexts(t *testing.T, got, want map[string]string) {
	t.Helper()
	for file, content := range want {
		if got[file] != content {
			t.Errorf("%s:\n%s\nwant:\n%s", file, got[file], content)
		}
	}
}

func assertFiles(t *testing.T, root string, want map[string]string) {
	t.Helper()
	for file, content := range want {
		if got := read(t, root, file); got != content {
			t.Errorf("%s:\n%s\nwant:\n%s", file, got, content)
		}
	}
}

func leftLines(out string) []string {
	var lines []string
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "left ") {
			lines = append(lines, l)
		}
	}
	return lines
}

func TestAnOlderVersionIsRaisedAndTheRestOfTheFileIsKept(t *testing.T) {
	t.Parallel()
	const own = "# The adopter's own comment.\n"
	files := older(t, "v0.2.0")
	want := newStarters(t, "v0.2.1")
	for f := range files {
		files[f], want[f] = files[f]+own, want[f]+own
	}
	root := versionsProject(t, files)

	res := raiseTo(t, root, "v0.2.0", "v0.2.1")

	assertFiles(t, root, want)
	if got := leftLines(res.out); got != nil {
		t.Errorf("left: %v", got)
	}
	if got := git(t, root, "status", "--porcelain", "--untracked-files=no"); got != "" {
		t.Errorf("not committed:\n%s", got)
	}

	next := newStarters(t, "v0.3.0")
	next[requirementsFile] += own
	next[yqPatch] = want[yqPatch]
	if got := leftLines(raiseTo(t, root, "v0.2.1", "v0.2.3", "v0.2.4", "v0.3.0").out); got != nil {
		t.Errorf("left on the next update: %v", got)
	}
	assertFiles(t, root, next)
}

func TestTheSameOrANewerVersionIsNeverChanged(t *testing.T) {
	t.Parallel()
	files := newStarters(t, "v0.2.0")
	newer := "version: " + noCommit + " # 999.0.0"
	files[requirementsFile] = strings.Replace(pinnedCommit.ReplaceAllString(files[requirementsFile], newer), newer, pinnedCommit.FindString(newStarters(t, "v0.2.0")[requirementsFile]), 1)
	files[yqPatch] = yqImage.ReplaceAllString(files[yqPatch], "mikefarah/yq:999.0.0@"+noDigest)
	sameTag := strings.Split(yqImage.FindString(newStarters(t, "v0.2.0")[yqPatch]), "@")[0] + "@" + noDigest
	files["kubernetes/b/apps/lgtm/alertmanager-patch.yaml"] = yqImage.ReplaceAllString(newStarters(t, "v0.2.0")[yqPatch], sameTag)

	raised, left := raiseTexts(t, files)

	assertTexts(t, raised, files)
	if left != nil {
		t.Errorf("left: %v", left)
	}
}

func TestWhatIsTheAdoptersOwnIsKeptAndNamed(t *testing.T) {
	t.Parallel()
	platform := "  - name: " + release.CollectionURL("v0.2.0") + "\n    type: url\n"
	requirements := "collections:\n" + platform +
		"  - name: ansible.posix\n    version: \">=1.0.0\"\n" +
		"  - name: community.general\n    version: 0.0.1\n    source: https://hub.example.com\n" +
		"  - name: community.crypto\n" +
		"  - name: community.libvirt\n    type: git\n    version: main\n"
	files := map[string]string{
		requirementsFile: requirements,
		yqPatch:          yqImage.ReplaceAllString(newStarters(t, "v0.2.0")[yqPatch], "registry.example.com/mikefarah/yq:0.0.1"),
	}

	raised, left := raiseTexts(t, files)

	assertTexts(t, raised, files)
	want := []string{
		"left ansible.posix in ansible/requirements.yml as it is: its version is not one exact version",
		"left community.general in ansible/requirements.yml as it is: it comes from another source",
		"left community.crypto in ansible/requirements.yml as it is: it has no version of its own to compare",
		"left community.libvirt in ansible/requirements.yml as it is: it comes from another source",
		taskLeft(allSix, ""),
		"left the image of render-configs in " + yqPatch + " as it is: \"registry.example.com/mikefarah/yq:0.0.1\" is not mikefarah/yq",
	}
	if got := strings.Join(left, "\n"); got != strings.Join(want, "\n") {
		t.Errorf("left:\n%s\nwant:\n%s", got, strings.Join(want, "\n"))
	}
}

func TestAYQImageKeepsTheFormTheAdopterWroteItIn(t *testing.T) {
	t.Parallel()
	want := yqImage.FindString(newStarters(t, "v0.2.0")[yqPatch])
	tag, _, _ := strings.Cut(want, "@")
	fresh := newStarters(t, "v0.2.0")[yqPatch]
	root := versionsProject(t, map[string]string{
		yqPatch: yqImage.ReplaceAllString(fresh, "docker.io/mikefarah/yq:0.0.1@"+noDigest),
		"kubernetes/b/apps/lgtm/alertmanager-patch.yaml": yqImage.ReplaceAllString(fresh, "mikefarah/yq:0.0.1"),
	})

	raiseTo(t, root, "v0.2.0", "v0.2.1")

	assertFiles(t, root, map[string]string{
		yqPatch: yqImage.ReplaceAllString(fresh, "docker.io/"+want),
		"kubernetes/b/apps/lgtm/alertmanager-patch.yaml": yqImage.ReplaceAllString(fresh, tag),
	})
}

func TestAContainerTheAdopterAddedKeepsItsVersion(t *testing.T) {
	t.Parallel()
	const container = "        - name: own\n          image: mikefarah/yq:0.0.1\n"
	yq := older(t, "v0.2.0")[yqPatch]
	const workload = "\n    distributor:\n      initContainers:\n        - name: render-configs\n          image: mikefarah/yq:0.0.1"
	fresh := newStarters(t, "v0.2.1")
	const other = "---\napiVersion: helm.toolkit.fluxcd.io/v2\nkind: HelmRelease\nmetadata:\n  name: own\n  namespace: lgtm\nspec:\n  values:\n    alertmanager:\n      initContainers:\n        - name: render-configs\n          image: mikefarah/yq:0.0.1\n"
	added := func(patch string) string {
		patch = replaceOnce(t, patch, "      initContainers:\n", "      initContainers:\n"+container)
		return replaceOnce(t, patch, "\n    alertmanager:\n", workload+"\n    alertmanager:\n") + other
	}

	raised, left := raiseTexts(t, map[string]string{
		yqPatch: added(yq),
	})

	assertTexts(t, raised, map[string]string{
		yqPatch: added(fresh[yqPatch]),
	})
	if left != nil {
		t.Errorf("left: %v", left)
	}
}

// limitFiles makes this process's writes past size bytes fail part way.
func limitFiles(t *testing.T, size uint64) {
	t.Helper()
	var limit syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &limit); err != nil {
		t.Fatal(err)
	}
	signal.Ignore(syscall.SIGXFSZ)
	limit.Cur = size
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limit); err != nil {
		t.Fatal(err)
	}
}

// The update whose write fails runs in a process of its own, as the limit holds for every file a process writes.
func TestAWriteThatFailsLeavesTheAdoptersFileWhole(t *testing.T) {
	t.Parallel()
	o := update.Options{Releases: releases("v0.2.0", "v0.2.1"), Snapshots: update.Registered()}
	if root := os.Getenv("AUTARK8S_TEST_LIMIT_ROOT"); root != "" {
		limitFiles(t, 64<<10)
		_, err := runUpdate(t, root, o)
		t.Fatal(err)
	}
	for _, then := range []string{"continue", "abort"} {
		t.Run(then, func(t *testing.T) {
			filler := strings.Repeat("# The adopter's own comment.\n", 8000)
			patch := older(t, "v0.2.0")[yqPatch] + filler
			root := versionsProject(t, map[string]string{yqPatch: patch})

			cmd := exec.Command(os.Args[0], "-test.run=^TestAWriteThatFailsLeavesTheAdoptersFileWhole$")
			cmd.Env = append(os.Environ(), "AUTARK8S_TEST_LIMIT_ROOT="+root)
			if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "file too large") {
				t.Fatalf("error %v, want the write's\n%s", err, out)
			}
			assertFiles(t, root, map[string]string{yqPatch: patch})

			entry, want := update.Continue, newStarters(t, "v0.2.1")[yqPatch]+filler
			if then == "abort" {
				entry, want = update.Abort, patch
			}
			if res, err := runWith(t, root, o, entry); err != nil {
				t.Fatalf("%v\n%s", err, res.out)
			}
			assertFiles(t, root, map[string]string{yqPatch: want})
			if got := git(t, root, "status", "--porcelain"); got != "" {
				t.Errorf("changes left:\n%s", got)
			}
		})
	}
}

func TestAbortKeepsAnEditToAFileTheRaiseFailedToWrite(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root writes in read-only folders")
	}
	root := versionsProject(t, older(t, "v0.2.0"))
	o := update.Options{Releases: releases("v0.2.0", "v0.2.1"), Snapshots: update.Snapshots{"v0.2.1": {RaisesVersions: true, Steps: []update.Step{stepStops{}}}}}
	if res, err := runUpdate(t, root, o); !errors.Is(err, update.ErrStopped) {
		t.Fatalf("%v\n%s", err, res.out)
	}
	write(t, root, stopFile, "a: 1\n")
	edited := read(t, root, yqPatch) + "# Edited while stopped.\n"
	write(t, root, yqPatch, edited)
	folder := filepath.Dir(filepath.Join(root, yqPatch))
	if err := os.Chmod(folder, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(folder, 0o755) })
	if res, err := runWith(t, root, o, update.Continue); err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("error %v, want the write's\n%s", err, res.out)
	}
	if err := os.Chmod(folder, 0o755); err != nil {
		t.Fatal(err)
	}

	if _, err := runWith(t, root, o, update.Abort); err == nil || !strings.Contains(err.Error(), yqPatch) {
		t.Errorf("error %v, want a refusal that names %s", err, yqPatch)
	}
	assertFiles(t, root, map[string]string{yqPatch: edited})
}

func TestARaisedFileKeepsItsMode(t *testing.T) {
	t.Parallel()
	root := versionsProject(t, map[string]string{requirementsFile: older(t, "v0.2.0")[requirementsFile]})
	path := filepath.Join(root, requirementsFile)
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, root, "commit", "-qam", "an executable file")

	raiseTo(t, root, "v0.2.0", "v0.2.1")

	assertFiles(t, root, map[string]string{requirementsFile: newStarters(t, "v0.2.1")[requirementsFile]})
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Errorf("mode %v, want 0755", info.Mode())
	}
}

func TestASymbolicLinkIsKeptAndNamed(t *testing.T) {
	t.Parallel()
	patch := older(t, "v0.2.0")[yqPatch]
	root := versionsProject(t, map[string]string{"shared/alertmanager-patch.yaml": patch})
	link := filepath.Join(root, yqPatch)
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../../../shared/alertmanager-patch.yaml", link); err != nil {
		t.Fatal(err)
	}
	git(t, root, "add", "-A")
	git(t, root, "commit", "-qm", "a link")

	res := raiseTo(t, root, "v0.2.0", "v0.2.1")

	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link was replaced: %v, error %v", info, err)
	}
	assertFiles(t, root, map[string]string{"shared/alertmanager-patch.yaml": patch})
	if got, want := leftLines(res.out), "left the versions in "+yqPatch+" as it is: it is not a regular file"; len(got) != 1 || got[0] != want {
		t.Errorf("left %q, want %q", got, want)
	}
}

func TestAFileGitIgnoresIsNotRaised(t *testing.T) {
	t.Parallel()
	root := versionsProject(t, map[string]string{requirementsFile: older(t, "v0.2.0")[requirementsFile]})
	patch := older(t, "v0.2.0")[yqPatch]
	write(t, root, ".gitignore", read(t, root, ".gitignore")+yqPatch+"\n")
	git(t, root, "commit", "-qam", "ignore")
	write(t, root, yqPatch, patch)

	res := raiseTo(t, root, "v0.2.0", "v0.2.1")

	assertFiles(t, root, map[string]string{yqPatch: patch, requirementsFile: newStarters(t, "v0.2.1")[requirementsFile]})
	if got := git(t, root, "ls-files", "--", yqPatch); got != "" {
		t.Errorf("git tracks %s", got)
	}
	if got := leftLines(res.out); len(got) != 1 || !strings.Contains(got[0], yqPatch) || !strings.Contains(got[0], "git does not track it") {
		t.Errorf("left: %v", got)
	}
}

func TestOnlyTheTargetsCommitRaisesTheVersions(t *testing.T) {
	t.Parallel()
	root := versionsProject(t, older(t, "v0.2.0"))
	start := git(t, root, "rev-parse", "HEAD")

	raiseTo(t, root, "v0.2.0", "v0.2.1", "v0.2.3", "v0.2.4", "v0.3.0")

	if got := git(t, root, "log", "--format=%h %s", start+"..HEAD~1", "--", yqPatch); got != "" {
		t.Errorf("commits before the target's raised:\n%s", got)
	}
	want := newStarters(t, "v0.3.0")
	assertFiles(t, root, want)
}

func TestAReleaseCandidateTargetRaisesTheVersions(t *testing.T) {
	t.Parallel()
	root := versionsProject(t, older(t, "v0.2.0"))

	raiseTo(t, root, "v0.2.0", "v0.2.1-rc.1")

	assertFiles(t, root, newStarters(t, "v0.2.1-rc.1"))
}

func TestAStoppedTargetRaisesTheVersionsAtContinue(t *testing.T) {
	t.Parallel()
	root := versionsProject(t, older(t, "v0.2.0"))
	o := update.Options{Releases: releases("v0.2.0", "v0.2.1"), Snapshots: update.Snapshots{"v0.2.1": {RaisesVersions: true, Steps: []update.Step{stepStops{}}}}}
	if res, err := runUpdate(t, root, o); !errors.Is(err, update.ErrStopped) {
		t.Fatalf("%v\n%s", err, res.out)
	}
	assertFiles(t, root, map[string]string{yqPatch: older(t, "v0.2.0")[yqPatch]})
	write(t, root, stopFile, "a: 1\n")

	if res, err := runWith(t, root, o, update.Continue); err != nil {
		t.Fatalf("%v\n%s", err, res.out)
	}

	assertFiles(t, root, newStarters(t, "v0.2.1"))
	if got := git(t, root, "status", "--porcelain", "--untracked-files=no"); got != "" {
		t.Errorf("not committed:\n%s", got)
	}
}

func TestAbortAfterTheRaisedCommitFailsPutsTheVersionsBack(t *testing.T) {
	t.Parallel()
	files := older(t, "v0.2.0")
	for f := range files {
		files[f] += "# The adopter's own comment.\n"
	}
	root := versionsProject(t, files)
	start := git(t, root, "rev-parse", "HEAD")
	hook := filepath.Join(root, ".git", "hooks", "pre-commit")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	o := update.Options{Releases: releases("v0.2.0", "v0.2.1"), Snapshots: update.Registered()}
	if res, err := runUpdate(t, root, o); err == nil {
		t.Fatalf("the commit did not fail:\n%s", res.out)
	}
	for file, content := range newStarters(t, "v0.2.1") {
		if got := read(t, root, file); got != content+"# The adopter's own comment.\n" {
			t.Errorf("%s was not raised before the commit:\n%s", file, got)
		}
	}

	if res, err := runWith(t, root, o, update.Abort); err != nil {
		t.Fatalf("%v\n%s", err, res.out)
	}

	assertFiles(t, root, files)
	if got := git(t, root, "rev-parse", "HEAD"); got != start {
		t.Errorf("HEAD %s, want %s", got, start)
	}
}

func TestAnUpdateThatEndsAtAReleaseDeployedOnItsOwnRaisesTheVersionsOnTheNextRun(t *testing.T) {
	t.Parallel()
	files := older(t, "v0.2.0")
	root := versionsProject(t, files)
	o := update.Options{Releases: releases("v0.2.0", "v0.2.1", "v0.3.0"), Snapshots: update.Snapshots{"v0.2.1": {RaisesVersions: true, DeployAlone: true}}}

	if res, err := runUpdate(t, root, o); err != nil {
		t.Fatalf("%v\n%s", err, res.out)
	}
	assertFiles(t, root, map[string]string{yqPatch: files[yqPatch]})

	if res, err := runUpdate(t, root, o); err != nil {
		t.Fatalf("%v\n%s", err, res.out)
	}
	assertFiles(t, root, newStarters(t, "v0.3.0"))
}

func TestOlderProjectsLGTMFilesAreMergedBeforeTheirVersionsAreRaised(t *testing.T) {
	t.Parallel()
	const own = "      extraArgs:\n        alertmanager.tenants-exempt-from-config-validation-for-existing-config: a,hosts\n"
	patch, _ := lgtmMerges(t, "")
	for _, from := range []string{"v0.0.2", "v0.0.4"} {
		t.Run(from, func(t *testing.T) {
			base := patch.Bases["v0.0.1"]
			if from == "v0.0.4" {
				base = patch.Bases["v0.0.4"]
			}
			root := newProject(t, from, "a")
			addLGTM(t, root, "a")
			commitFiles(t, root, map[string]string{
				yqPatch: replaceOnce(t, base, "\n    alertmanager:\n", "\n    alertmanager:\n"+own),
				"kubernetes/a/configs/platform-monitoring/lgtm/hosts/host.yaml": hostAlertsMerge(t).Bases["v0.0.1"],
			})
			list := releases(from, "v0.0.3", "v0.0.4", "v0.1.0", "v0.2.0", "v0.2.1")
			if from == "v0.0.4" {
				list = releases(from, "v0.1.0", "v0.2.0", "v0.2.1")
			}

			res, err := runUpdate(t, root, update.Options{Releases: list, Snapshots: update.Registered(), Apply: true})
			if err != nil {
				t.Fatalf("%v\n%s", err, res.out)
			}

			want := replaceOnce(t, newStarters(t, "v0.2.1")[yqPatch], "\n    alertmanager:\n", "\n    alertmanager:\n"+own)
			if got := yqImage.FindString(read(t, root, yqPatch)); got != yqImage.FindString(want) {
				t.Errorf("yq image %q, want %q", got, yqImage.FindString(want))
			}
			if !strings.Contains(read(t, root, yqPatch), own) {
				t.Error("the adopter's edit is gone")
			}
		})
	}
}

func TestAStarterAppsVersionIsTheAdoptersAndIsKept(t *testing.T) {
	t.Parallel()
	fresh, err := component.StarterFile("forgejo/image-patch.yaml")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{forgejoPatch: regexp.MustCompile(`tag: (\d+)\.\d+\.\d+`).ReplaceAllString(string(fresh), "tag: ${1}.0.0")}
	root := versionsProject(t, files)

	raiseTo(t, root, "v0.2.0", "v0.2.1")

	assertFiles(t, root, files)
}

func TestAVersionWrittenAsAnAliasIsKeptAndNamed(t *testing.T) {
	t.Parallel()
	platform := "  - name: " + release.CollectionURL("v0.2.0") + "\n    type: url\n"
	requirements := "x-old: &old 0.0.1\ncollections:\n" + platform + "  - name: community.crypto\n    version: *old\n"
	patch := yqImage.ReplaceAllString(newStarters(t, "v0.2.0")[yqPatch], "*yq")
	patch = replaceOnce(t, patch, "\n    alertmanager:\n", "\n    alertmanager:\n      x-image: &yq mikefarah/yq:0.0.1\n")
	files := map[string]string{requirementsFile: requirements, yqPatch: patch}

	raised, left := raiseTexts(t, files)

	assertTexts(t, raised, files)
	want := []string{
		"left community.crypto in ansible/requirements.yml as it is: it is not written as a plain value",
		taskLeft(allSix, ""),
		"left the image of render-configs in " + yqPatch + " as it is: it is not written as a plain value",
	}
	if got := strings.Join(left, "\n"); got != strings.Join(want, "\n") {
		t.Errorf("left:\n%s\nwant:\n%s", got, strings.Join(want, "\n"))
	}
}
