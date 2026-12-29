// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update_test

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"text/template"

	"filippo.io/age"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd"
	"github.com/a-h-i/autark8s/cli/internal/buildinfo"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/update"
)

const (
	artifact = "oci://ghcr.io/a-h-i/autark8s/kubernetes"
	pinned   = "v0.0.2"
)

type fakeReleases []release.Release

func (f fakeReleases) List() ([]release.Release, error) { return f, nil }

func releases(tags ...string) fakeReleases {
	var out fakeReleases
	for _, tag := range tags {
		out = append(out, release.Release{Tag: tag, Prerelease: strings.Contains(tag, "-")})
	}
	return out
}

const tagCommit = "8e15c9257a233ac455883114ff6787857a4b5873"

// fakeDigests answers a digest made from the artifact and tag, and records what it was asked.
type fakeDigests struct{ asked []string }

func (f *fakeDigests) Digest(artifact, tag string, _ bool) (string, error) {
	f.asked = append(f.asked, artifact+":"+tag)
	return digestOf(tag), nil
}

// fakeVerifier verifies every version but those in refuse (the Kubernetes artifact), refuseModules, refuseCLI and
// refuseTools, whose value is what cosign said; it answers digestOf and moduleDigestOf, and the CLI of a version at
// cliOf. It records the versions whose tools it checked.
type fakeVerifier struct {
	refuse, refuseModules, refuseCLI, refuseTools map[string]string
	tools                                         *[]string
}

func (f fakeVerifier) Tools(version string) error {
	if f.tools != nil {
		*f.tools = append(*f.tools, version)
	}
	if said, ok := f.refuseTools[version]; ok {
		return errors.New(said)
	}
	return nil
}

func (f fakeVerifier) CLI(version string, run func(string) error) error {
	if said, ok := f.refuseCLI[version]; ok {
		return errors.New(said)
	}
	return run(cliOf(version))
}

func cliOf(version string) string { return "/cache/" + version + "/autark8s" }

func (f fakeVerifier) Artifact(artifact, version string) (string, error) {
	refuse, digest := f.refuse, digestOf(version)
	if artifact == release.ModuleArtifact {
		refuse, digest = f.refuseModules, moduleDigestOf(version)
	}
	if said, ok := refuse[version]; ok {
		return "", errors.New(said)
	}
	return digest, nil
}

// mirrorDigests answers digestOf for every artifact but mirror, which answers what it is given.
type mirrorDigests struct {
	mirror, digest string
	err            error
}

func (m mirrorDigests) Digest(artifact, tag string, _ bool) (string, error) {
	if artifact == m.mirror {
		return m.digest, m.err
	}
	return digestOf(tag), nil
}

func digestOf(tag string) string { return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(tag))) }

// moduleDigestOf is the digest of the release's modules, which differs from its Kubernetes artifact's.
func moduleDigestOf(tag string) string { return digestOf("tofu:" + tag) }

// calls records the commands Run was asked for.
type calls struct{ list []string }

func (c *calls) run(dir string, name string, args ...string) error {
	c.list = append(c.list, strings.Join(append([]string{name}, args...), " "))
	if name == "mise" && len(args) == 1 && args[0] == "lock" {
		path := filepath.Join(dir, "mise.lock")
		if info, err := os.Stat(path); os.IsNotExist(err) || err == nil && info.Size() == 0 {
			return os.WriteFile(path, []byte("# locked\n"), 0600)
		}
	}
	return nil
}

func autark8s(t *testing.T, args ...string) {
	t.Helper()
	command(t, "test", args...)
}
func command(t *testing.T, build string, args ...string) {
	t.Helper()
	var out bytes.Buffer
	c := cmd.NewWith(build, func(string) release.Verifier { return fakeVerifier{} })
	c.SetOut(&out)
	c.SetErr(&out)
	c.SetArgs(args)
	if err := c.Execute(); err != nil {
		t.Fatalf("autark8s %v: %v\n%s", args, err, out.String())
	}
}

func git(t *testing.T, root string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// testRepo is the repository newProject's project syncs from.
const testRepo = "ssh://git@github.com/example-org/example-project"

// addLGTM makes the cluster the project's ingest, and adds LGTM to it.
func addLGTM(t *testing.T, root, cluster string) {
	t.Helper()
	autark8s(t, "--project", root, "observability", "set", "--cluster", cluster, "--apply")
	autark8s(t, "--project", root, "cluster", "component", "add", cluster, "app:lgtm")
}

// newProject renders a project pinned to tools with a cluster for each name and commits the result. The first cluster's OCIRepository pins a digest; its modules are by tag.
func newProject(t *testing.T, tools string, clusters ...string) string {
	t.Helper()
	root := t.TempDir()
	projectTag := tools
	folder := ""
	if strings.Contains(tools, "/") {
		projectTag = pinned
		folder = tools
	}
	command(t, projectTag, "init", root)
	for path, file := range map[string]string{"mise.toml": "legacy-mise.toml.tmpl", "ansible/requirements.yml": "legacy-requirements.yml.tmpl"} {
		data := map[string]string{"Release": projectTag, "Repository": release.Repository, "Folder": folder, "Collection": release.CollectionURL(projectTag)}
		if folder != "" {
			data["Collection"] = filepath.Join(folder, "..", "dist", "autark8s-host-0.0.0.tar.gz")
		}
		tmpl := template.Must(template.New(file).Delims("[[", "]]").ParseFiles(filepath.Join("testdata", file)))
		var out bytes.Buffer
		if err := tmpl.Execute(&out, data); err != nil {
			t.Fatal(err)
		}
		write(t, root, path, out.String())
	}
	// A project of a release with the archive has no pins file.
	if err := os.RemoveAll(filepath.Join(root, ".mise")); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(root, "dashboards")); err != nil {
		t.Fatal(err)
	}
	write(t, root, "autark8s.yaml", read(t, root, "autark8s.yaml")+"repo:\n  url: "+testRepo+"\n")
	host := filepath.Join(root, "topology", "hosts", "host-1.yaml")
	if err := os.MkdirAll(filepath.Dir(host), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(host, []byte("name: host-1\naddress: 198.51.100.10\nstorage:\n  volume_groups:\n    vms: { on: a }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"sops", "talosctl"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " is not installed")
		}
	}
	admin, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	autark8s(t, "--project", root, "admin", "add", "ada", "--age", admin.Recipient().String())
	modules := "oci://ghcr.io/a-h-i/autark8s/tofu?tag=" + projectTag
	if strings.Contains(tools, "/") {
		modules = "../../../platform/tofu/modules"
	}
	for i, c := range clusters {
		k := []string{"--project", root, "cluster", "add", c, "--host", "host-1", "--api-hostname", "k8s." + c + ".infra.example.com", "--modules", modules, "--artifact", artifact, "--tag", projectTag}
		if i == 0 {
			k = append(k, "--digest", digestOf(projectTag), "--state-s3-bucket", "state", "--state-s3-region", "region-1", "--state-s3-endpoint", "https://s3.example.com")
		}
		autark8s(t, k...)
		main := "tofu/clusters/" + c + "/main.tf"
		write(t, root, main, strings.ReplaceAll(read(t, root, main), "?digest="+moduleDigestOf(projectTag), "?tag="+projectTag))
		if i > 0 {
			// Only the first cluster pins its platform release by digest.
			entry := "kubernetes/" + c + "/" + c + ".autark8s.yaml"
			write(t, root, entry, strings.Replace(read(t, root, entry), "    digest: "+digestOf(projectTag)+"\n", "", 1))
		}
	}
	git(t, root, "add", "-A")
	git(t, root, "commit", "-q", "-m", "init")
	return root
}

func TestUpdateFromV011AddsTheCompleteV020DashboardTree(t *testing.T) {
	t.Parallel()
	root := newProject(t, "v0.1.1", "a")
	if _, err := runUpdate(t, root, update.Options{
		Releases: releases("v0.1.1", "v0.2.0"), Snapshots: update.Registered(), Apply: true,
	}); err != nil {
		t.Fatal(err)
	}
	for _, step := range update.Registered()["v0.2.0"].Steps {
		if add, ok := step.(update.AddFile); ok && strings.HasPrefix(add.Path, "dashboards/") {
			if got := read(t, root, add.Path); got != add.Content {
				t.Errorf("%s does not match the shipped dashboard", add.Path)
			}
		}
	}
	for _, path := range []string{
		"dashboards/ci/_folder.json", "dashboards/ci/runners.json",
		"dashboards/clusters/_folder.json", "dashboards/clusters/capacity.json",
		"dashboards/hosts/_folder.json", "dashboards/hosts/capacity.json", "dashboards/hosts/disk-io.json",
	} {
		if _, err := os.Stat(filepath.Join(root, path)); err != nil {
			t.Errorf("update did not write %s: %v", path, err)
		}
	}
	if _, err := runUpdate(t, root, update.Options{
		Releases: releases("v0.2.0"), Snapshots: update.Registered(), Apply: true,
	}); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, root, file string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, file))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func write(t *testing.T, root, file, content string) {
	t.Helper()
	path := filepath.Join(root, file)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

type outcome struct {
	out   string
	calls *calls
	asked *fakeDigests
}

func runUpdate(t *testing.T, root string, o update.Options) (outcome, error) {
	t.Helper()
	return runWith(t, root, o, update.Run)
}

// runWith runs one of the entry points, Run, Continue or Abort, with what runUpdate fills in; the CLI is the target's unless o.Build names one.
func runWith(t *testing.T, root string, o update.Options, entry func(update.Options) error) (outcome, error) {
	t.Helper()
	if o.Build == (buildinfo.Build{}) {
		o.Build = buildinfo.Parse(targetOf(o))
	}
	return runAs(t, root, o, entry)
}

// runAs is runWith with o.Build as it is: a dev build when it is unset.
func runAs(t *testing.T, root string, o update.Options, entry func(update.Options) error) (outcome, error) {
	t.Helper()
	var out bytes.Buffer
	c, d := &calls{}, &fakeDigests{}
	o.Root, o.Out = root, &out
	if o.Run == nil {
		o.Run = c.run
	}
	if o.Digests == nil {
		o.Digests = d
	}
	if o.Verify == nil {
		o.Verify = fakeVerifier{}
	}
	if o.Handoff == nil {
		o.Handoff = func(string, []string, string, ...string) error {
			t.Error("the update was handed to another CLI")
			return nil
		}
	}
	if o.Confirm == nil {
		o.Confirm = answering(false)
	}
	if o.Snapshots == nil {
		o.Snapshots = update.Snapshots{}
	}
	err := entry(o)
	return outcome{out.String(), c, d}, err
}

// targetOf is the release an update with these options reaches: the CLI that is the target's.
func targetOf(o update.Options) string {
	if o.To != "" {
		return o.To
	}
	newest := ""
	listed, _ := o.Releases.List()
	for _, r := range listed {
		if !r.Prerelease && (newest == "" || slices.Compare(versionNums(r.Tag), versionNums(newest)) > 0) {
			newest = r.Tag
		}
	}
	return newest
}

func versionNums(tag string) []int {
	var out []int
	for _, p := range strings.Split(strings.TrimPrefix(tag, "v"), ".") {
		n, _ := strconv.Atoi(p)
		out = append(out, n)
	}
	return out
}

// bump is what a file holds once its pins name release instead of v0.0.2.
func bump(content, release string) string {
	content = strings.ReplaceAll(content, pinned, release)
	content = strings.ReplaceAll(content, "autark8s-host-"+strings.TrimPrefix(pinned, "v"), "autark8s-host-"+strings.TrimPrefix(release, "v"))
	return strings.ReplaceAll(content, digestOf(pinned), digestOf(release))
}

func TestUpdateLeavesOneCommitPerVersionEachChangingOnlyThePins(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a", "b")
	before := map[string]string{}
	pins := []string{
		"mise.toml", "ansible/requirements.yml",
		"tofu/clusters/a/main.tf", "tofu/clusters/b/main.tf",
		"kubernetes/a/a.autark8s.yaml", "kubernetes/b/b.autark8s.yaml",
	}
	for _, f := range pins {
		before[f] = read(t, root, f)
	}
	write(t, root, "mise.lock", "# locked\n")
	git(t, root, "add", "mise.lock")
	git(t, root, "commit", "-m", "lock tools")
	start := git(t, root, "rev-parse", "HEAD")

	res, err := runUpdate(t, root, update.Options{
		Releases: releases("v0.0.1", pinned, "v0.0.3", "v0.0.4-rc.1", "v0.0.4", "v0.1.0"), Apply: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	if got := git(t, root, "rev-parse", "--abbrev-ref", "HEAD"); got != "deps/autark8s" {
		t.Errorf("on branch %q, want deps/autark8s", got)
	}
	log := git(t, root, "log", "--format=%s", start+"..HEAD")
	want := "chore(deps): update autark8s to v0.1.0\nchore(deps): update autark8s to v0.0.4\nchore(deps): update autark8s to v0.0.3"
	if log != want {
		t.Errorf("commits:\n%s\nwant:\n%s", log, want)
	}
	for _, v := range []string{"v0.0.3", "v0.0.4", "v0.1.0"} {
		sha := git(t, root, "log", "-1", "--format=%H", "--grep", v+"$", start+"..HEAD")
		files := strings.Fields(git(t, root, "diff-tree", "--no-commit-id", "--name-only", "-r", sha))
		if !slices.Equal(files, slices.Sorted(slices.Values(pins))) {
			t.Errorf("%s changed %v, want only the pins %v", v, files, pins)
		}
	}
	for _, f := range pins {
		if got, want := read(t, root, f), bump(before[f], "v0.1.0"); got != want {
			t.Errorf("%s:\n%s\nwant it as it was with only the pins moved:\n%s", f, got, want)
		}
	}
	if n := strings.Count(strings.Join(res.calls.list, "\n"), "mise lock"); n != 3 {
		t.Errorf("mise lock ran %d times, want once per version: %v", n, res.calls.list)
	}
	if got := res.calls.list[len(res.calls.list)-2:]; !slices.Equal(got, []string{"mise install", "mise run ansible-deps"}) {
		t.Errorf("the last commands were %v", got)
	}
	for _, v := range []string{"v0.0.3", "v0.0.4", "v0.1.0"} {
		if !strings.Contains(res.out, "https://github.com/a-h-i/autark8s/releases/tag/"+v) {
			t.Errorf("no release notes link for %s in %q", v, res.out)
		}
	}
	if strings.Contains(res.out, "rc.1") {
		t.Errorf("a release candidate was taken: %q", res.out)
	}
}

func TestASecondRunMakesTheNextFreeBranch(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	base := git(t, root, "rev-parse", "--abbrev-ref", "HEAD")
	for _, want := range []string{"deps/autark8s", "deps/autark8s-1", "deps/autark8s-2"} {
		if _, err := runUpdate(t, root, update.Options{Releases: releases(pinned, "v0.0.3"), Apply: true}); err != nil {
			t.Fatal(err)
		}
		if got := git(t, root, "rev-parse", "--abbrev-ref", "HEAD"); got != want {
			t.Fatalf("on branch %q, want %q", got, want)
		}
		git(t, root, "checkout", "-q", base)
	}
}

func TestAReleaseCandidateIsTakenOnlyAsTheTarget(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	list := releases(pinned, "v0.0.3", "v0.1.0-rc.1", "v0.1.0-rc.2")
	if _, err := runUpdate(t, root, update.Options{Releases: list, To: "v0.1.0-rc.2", Apply: true}); err != nil {
		t.Fatal(err)
	}
	if got := git(t, root, "log", "--format=%s", "-2"); got != "chore(deps): update autark8s to v0.1.0-rc.2\nchore(deps): update autark8s to v0.0.3" {
		t.Errorf("commits:\n%s", got)
	}
	if got := read(t, root, "mise.toml"); !strings.Contains(got, `version = "v0.1.0-rc.2"`) {
		t.Errorf("mise.toml does not pin the candidate:\n%s", got)
	}
}

func TestWithoutTargetTheNewestFullReleaseIsTheTarget(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	res, err := runUpdate(t, root, update.Options{Releases: releases(pinned, "v0.0.3", "v0.1.0-rc.1"), Apply: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(t, root, "mise.toml"), `version = "v0.0.3"`) {
		t.Errorf("not moved to v0.0.3: %s", res.out)
	}
}

func TestAnUpdateNeverMovesToAnOlderRelease(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ pin, to, says, refuses string }{
		"named":                              {"v0.0.3", pinned, "", "--to: " + pinned + " is older than the pinned v0.0.3; update only moves forward"},
		"the newest full one of a candidate": {"v0.1.0-rc.1", "", "already on v0.1.0-rc.1\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := newProject(t, tc.pin, "a")
			start := git(t, root, "rev-parse", "HEAD")
			res, err := runUpdate(t, root, update.Options{Releases: releases(pinned, "v0.0.3", "v0.1.0-rc.1"), To: tc.to, Apply: true})
			if tc.refuses == "" && err != nil || tc.refuses != "" && (err == nil || err.Error() != tc.refuses) {
				t.Errorf("error %v, want %q", err, tc.refuses)
			}
			if res.out != tc.says {
				t.Errorf("said %q, want %q", res.out, tc.says)
			}
			unchanged(t, root, start)
		})
	}
}

func TestAReleaseGitHubNoLongerListsStopsTheUpdateBeforeAnyChange(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	start := git(t, root, "rev-parse", "HEAD")
	snapshots := update.Snapshots{"v0.0.4": update.Pseudo()}
	_, err := runUpdate(t, root, update.Options{Releases: releases(pinned, "v0.0.3", "v0.1.0"), Snapshots: snapshots, Apply: true})
	if err == nil || !strings.Contains(err.Error(), "v0.0.4 is not listed on GitHub any more; it falls between v0.0.3 and v0.1.0") {
		t.Fatalf("error: %v", err)
	}
	if git(t, root, "rev-parse", "HEAD") != start || git(t, root, "branch", "--list", "deps/*") != "" {
		t.Error("the update changed the repository")
	}
}

func TestPinsNamingDifferentReleasesAreRefusedAndEachIsListed(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a", "b")
	f := "kubernetes/b/b.autark8s.yaml"
	write(t, root, f, strings.Replace(read(t, root, f), "tag: "+pinned, "tag: v0.0.3", 1))
	git(t, root, "commit", "-qam", "b is ahead")
	_, err := runUpdate(t, root, update.Options{Releases: releases(pinned, "v0.0.3", "v0.1.0"), Apply: true})
	if err == nil {
		t.Fatal("update went on")
	}
	for _, want := range []string{"kubernetes/b/b.autark8s.yaml: OCIRepository spec.ref.tag: v0.0.3", "kubernetes/a/a.autark8s.yaml: OCIRepository spec.ref.tag: v0.0.2", "mise.toml: include: v0.0.2"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not list %q", err, want)
		}
	}
	if git(t, root, "branch", "--list", "deps/*") != "" {
		t.Error("a branch was made")
	}
}

func TestAProjectThatPinsAFolderIsRefused(t *testing.T) {
	t.Parallel()
	root := newProject(t, "../platform/autark8s-tools", "a")
	_, err := runUpdate(t, root, update.Options{Releases: releases("v0.0.3"), Apply: true})
	if err == nil || !strings.Contains(err.Error(), "pins a folder") || !strings.Contains(err.Error(), "tofu/clusters/a/main.tf") {
		t.Errorf("error: %v", err)
	}
}

func TestUncommittedChangesToTrackedFilesAreRefusedButUntrackedFilesAreNot(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	write(t, root, "notes.txt", "untracked")
	if _, err := runUpdate(t, root, update.Options{Releases: releases(pinned, "v0.0.3"), Apply: true}); err != nil {
		t.Fatalf("an untracked file stopped the update: %v", err)
	}
	git(t, root, "checkout", "-q", "-")
	write(t, root, "autark8s.yaml", read(t, root, "autark8s.yaml")+"# edit\n")
	_, err := runUpdate(t, root, update.Options{Releases: releases(pinned, "v0.0.3"), Apply: true})
	if err == nil || !strings.Contains(err.Error(), "autark8s.yaml") {
		t.Errorf("error: %v", err)
	}
}

func TestUpdateKeepsWhatElseTheClusterFileHoldsAndTheMirrorItNames(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	autark8s(t, "--project", root, "cluster", "component", "add", "a", "infra:image-automation")
	f := "kubernetes/a/a.autark8s.yaml"
	mirror := "oci://registry.example.com/mirror/kubernetes"
	write(t, root, f, strings.Replace(read(t, root, f), artifact, mirror, 1))
	git(t, root, "add", "-A")
	git(t, root, "commit", "-qm", "mirror and component")
	before := read(t, root, f)
	if !strings.Contains(before, "image-automation") {
		t.Fatalf("the component is not in the file:\n%s", before)
	}

	res, err := runUpdate(t, root, update.Options{Releases: releases(pinned, "v0.0.3"), Apply: true})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := read(t, root, f), bump(before, "v0.0.3"); got != want {
		t.Errorf("the file:\n%s\nwant:\n%s", got, want)
	}
	if !slices.Contains(res.asked.asked, mirror+":v0.0.3") {
		t.Errorf("the digest was not read from the mirror: %v", res.asked.asked)
	}
}

func TestAFormattedMiseTomlKeepsItsCommentsAndLayout(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	write(t, root, "mise.toml", `# my tools
# The tools the autark8s scripts run, as release v0.0.2 pins them.
include = [
	"git::https://github.com/a-h-i/autark8s.git//autark8s-tools/mise.toml?ref=v0.0.2", # the scripts
]

[tool_alias]
autark8s = "github:a-h-i/autark8s"
autark8s-tools = "github:a-h-i/autark8s"

[tools.autark8s]
version = 'v0.0.2'
matching_regex = "^autark8s-[0-9]"

[tools]
autark8s-tools = { version = "v0.0.2", matching_regex = "^autark8s-tools-" }
prettier = "3.10.2"
`)
	git(t, root, "commit", "-qam", "format")
	if _, err := runUpdate(t, root, update.Options{Releases: releases(pinned, "v0.0.3"), Apply: true}); err != nil {
		t.Fatal(err)
	}
	if got, want := read(t, root, "mise.toml"), strings.ReplaceAll(`# my tools
# The tools the autark8s scripts run, as release v0.0.2 pins them.
include = [
	"git::https://github.com/a-h-i/autark8s.git//autark8s-tools/mise.toml?ref=v0.0.2", # the scripts
]

[tool_alias]
autark8s = "github:a-h-i/autark8s"
autark8s-tools = "github:a-h-i/autark8s"

[tools.autark8s]
version = 'v0.0.2'
matching_regex = "^autark8s-[0-9]"

[tools]
autark8s-tools = { version = "v0.0.2", matching_regex = "^autark8s-tools-" }
prettier = "3.10.2"
`, "v0.0.2", "v0.0.3"); got != want {
		t.Errorf("mise.toml:\n%s\nwant:\n%s", got, want)
	}
}

// stepWrites is a step that writes a file.
type stepWrites struct{ file string }

func (s stepWrites) Apply(env update.Env) ([]string, error) {
	return []string{s.file}, os.WriteFile(filepath.Join(env.Root, s.file), []byte(env.Version), 0o644)
}

func TestAVersionWithItsOwnSnapshotRunsItsStepsInOneCommit(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	snapshots := update.Snapshots{"v0.0.3": {Steps: []update.Step{stepWrites{"added.txt"}}}}
	if _, err := runUpdate(t, root, update.Options{Releases: releases(pinned, "v0.0.3", "v0.0.4"), Snapshots: snapshots, Apply: true}); err != nil {
		t.Fatal(err)
	}
	files := git(t, root, "log", "--name-only", "--format=%s", "-3")
	if !strings.Contains(files, "chore(deps): update autark8s to v0.0.3\n\nadded.txt\nansible/requirements.yml") {
		t.Errorf("v0.0.3's commit does not hold the step's file with the pins:\n%s", files)
	}
	if strings.Count(files, "added.txt") != 1 {
		t.Errorf("v0.0.4, which has the pseudo snapshot, changed it too:\n%s", files)
	}
}

func TestTheDependenciesAreInstalledOnlyWhenTheAnswerIsYes(t *testing.T) {
	t.Parallel()
	for _, installs := range []bool{true, false} {
		root := newProject(t, pinned, "a")
		res, err := runUpdate(t, root, update.Options{Releases: releases(pinned, "v0.0.3"), Confirm: answering(installs)})
		if err != nil {
			t.Fatal(err)
		}
		ran := slices.Contains(res.calls.list, "mise install") && slices.Contains(res.calls.list, "mise run ansible-deps")
		if ran != installs {
			t.Errorf("answer %v: installed %v (%v)", installs, ran, res.calls.list)
		}
		printed := strings.Contains(res.out, "  mise install\n") && strings.Contains(res.out, "  mise run ansible-deps\n")
		if printed == installs {
			t.Errorf("answer %v: both commands printed = %v:\n%s", installs, printed, res.out)
		}
	}
}

// answering is the person's answer to every question.
func answering(yes bool) func(string) (bool, error) {
	return func(string) (bool, error) { return yes, nil }
}

func comments(content string) []string {
	var out []string
	for _, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			out = append(out, line)
		}
	}
	return out
}

func TestTheReleaseInMiseTomlsHeaderCommentMovesAndNoOtherCommentChanges(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	before := comments(read(t, root, "mise.toml"))
	if _, err := runUpdate(t, root, update.Options{Releases: releases(pinned, "v0.0.3"), Apply: true}); err != nil {
		t.Fatal(err)
	}
	after := comments(read(t, root, "mise.toml"))
	if len(before) != len(after) {
		t.Fatalf("comments before %d, after %d", len(before), len(after))
	}
	moved := 0
	for i := range before {
		if before[i] == after[i] {
			continue
		}
		moved++
		if want := "# The tools the autark8s scripts run, as release v0.0.3 pins them. A pin in [tools] below wins."; after[i] != want {
			t.Errorf("the comment became %q, want %q", after[i], want)
		}
	}
	if moved != 1 {
		t.Errorf("%d comments changed, want 1", moved)
	}
}

func TestAnInsecureClusterHasItsDigestReadOverPlainHTTP(t *testing.T) {
	t.Parallel()
	registry := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodHead || r.URL.Path != "/v2/mirror/kubernetes/manifests/v0.0.3" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Docker-Content-Digest", digestOf("v0.0.3"))
	}))
	defer registry.Close()
	local := "oci://" + strings.TrimPrefix(registry.URL, "http://") + "/mirror/kubernetes"

	root := newProject(t, pinned, "a")
	f := "kubernetes/a/a.autark8s.yaml"
	write(t, root, f, strings.Replace(read(t, root, f), "  url: "+artifact+"\n", "  url: "+local+"\n  insecure: true\n", 1))
	git(t, root, "commit", "-qam", "a local registry")
	before := read(t, root, f)
	if !strings.Contains(before, "insecure: true") || !strings.Contains(before, local) {
		t.Fatalf("the fixture is not insecure:\n%s", before)
	}

	if _, err := runUpdate(t, root, update.Options{Releases: releases(pinned, "v0.0.3"), Digests: release.Registry{}, Apply: true}); err != nil {
		t.Fatal(err)
	}
	if got, want := read(t, root, f), bump(before, "v0.0.3"); got != want {
		t.Errorf("the file:\n%s\nwant:\n%s", got, want)
	}
}

func TestAnUpdateEndsAtTheFirstVersionThatMustBeDeployedOnItsOwn(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	base := git(t, root, "rev-parse", "--abbrev-ref", "HEAD")
	list := releases(pinned, "v0.0.3", "v0.0.4", "v0.0.5", "v0.1.0")
	snapshots := update.Snapshots{
		"v0.0.4": {DeployAlone: true},
		"v0.0.5": {DeployAlone: true},
	}
	res, err := runUpdate(t, root, update.Options{Releases: list, Snapshots: snapshots, Confirm: answering(false)})
	if err != nil {
		t.Fatal(err)
	}
	if got := git(t, root, "log", "--format=%s", "-3"); got != "chore(deps): update autark8s to v0.0.4\nchore(deps): update autark8s to v0.0.3\ninit" {
		t.Errorf("commits:\n%s", got)
	}
	if !strings.Contains(read(t, root, "mise.toml"), `version = "v0.0.4"`) {
		t.Error("the pins are not on v0.0.4")
	}
	for _, want := range []string{"v0.0.4 must be deployed on its own", "short of v0.1.0", "merge deps/autark8s", "run update again"} {
		if !strings.Contains(res.out, want) {
			t.Errorf("the output does not say %q:\n%s", want, res.out)
		}
	}
	if !strings.Contains(res.out, "  mise install\n") || !strings.Contains(res.out, "releases/tag/v0.0.3") || !strings.Contains(res.out, "releases/tag/v0.0.4") || strings.Contains(res.out, "releases/tag/v0.0.5") {
		t.Errorf("the end of the run is not the usual one, for the versions taken:\n%s", res.out)
	}

	// The branch is merged: the next run starts from v0.0.4 and stops at the next marked version.
	git(t, root, "checkout", "-q", base)
	git(t, root, "merge", "-q", "--ff-only", "deps/autark8s")
	if _, err := runUpdate(t, root, update.Options{Releases: list, Snapshots: snapshots, Apply: true}); err != nil {
		t.Fatal(err)
	}
	if got := git(t, root, "log", "--format=%s", "-1"); got != "chore(deps): update autark8s to v0.0.5" {
		t.Errorf("the second run ended with %q", got)
	}
	git(t, root, "checkout", "-q", base)
	git(t, root, "merge", "-q", "--ff-only", "deps/autark8s-1")
	if _, err := runUpdate(t, root, update.Options{Releases: list, Snapshots: snapshots, Apply: true}); err != nil {
		t.Fatal(err)
	}
	if got := git(t, root, "log", "--format=%s", "-1"); got != "chore(deps): update autark8s to v0.1.0" {
		t.Errorf("the third run ended with %q", got)
	}
}

func TestAMarkedVersionThatIsTheTargetEndsTheUpdateAsAnyOther(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	snapshots := update.Snapshots{"v0.0.4": {DeployAlone: true}}
	res, err := runUpdate(t, root, update.Options{Releases: releases(pinned, "v0.0.3", "v0.0.4"), Snapshots: snapshots, Apply: true})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.out, "deployed on its own") {
		t.Errorf("the target said it must be deployed on its own:\n%s", res.out)
	}
	if got := git(t, root, "log", "--format=%s", "-2"); got != "chore(deps): update autark8s to v0.0.4\nchore(deps): update autark8s to v0.0.3" {
		t.Errorf("commits:\n%s", got)
	}
}

func TestTheUpdateToV004RenamesLockMemoryInEveryHostFileAndKeepsItsValueAndComments(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	locked := "# the first host\nname: host-1\nreserve_mib: 8192\nlock_memory: true # was locked\nstorage:\n  volume_groups:\n    vms: { on: a }\n"
	write(t, root, "topology/hosts/host-1.yaml", locked)
	write(t, root, "topology/hosts/host-2.yaml", "name: host-2\nlock_memory: false\n")
	write(t, root, "topology/hosts/host-3.yaml", "name: host-3\n")
	git(t, root, "add", "-A")
	git(t, root, "commit", "-q", "-m", "hosts")
	if _, err := runUpdate(t, root, update.Options{Releases: releases(pinned, "v0.0.3", "v0.0.4", "v0.1.0"), Snapshots: update.Registered(), Apply: true}); err != nil {
		t.Fatal(err)
	}
	if got, want := read(t, root, "topology/hosts/host-1.yaml"), strings.Replace(locked, "lock_memory", "preallocate_memory", 1); got != want {
		t.Errorf("host-1.yaml:\n%s\nwant:\n%s", got, want)
	}
	if got := read(t, root, "topology/hosts/host-2.yaml"); got != "name: host-2\npreallocate_memory: false\n" {
		t.Errorf("host-2.yaml, which did not lock, must not preallocate:\n%s", got)
	}
	files := git(t, root, "log", "--name-only", "--format=%s", "-1")
	if !strings.Contains(files, "update autark8s to v0.1.0") || !strings.Contains(files, "topology/hosts/host-1.yaml") ||
		!strings.Contains(files, "topology/hosts/host-2.yaml") || strings.Contains(files, "host-3.yaml") {
		t.Errorf("v0.1.0's commit must hold the two renamed host files and not the third:\n%s", files)
	}
}

func TestAHostFileWithBothSettingsStopsTheUpdate(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	write(t, root, "topology/hosts/host-1.yaml", "name: host-1\nlock_memory: true\npreallocate_memory: false\n")
	git(t, root, "add", "-A")
	git(t, root, "commit", "-q", "-m", "hosts")
	_, err := runUpdate(t, root, update.Options{Releases: releases(pinned, "v0.0.3", "v0.0.4", "v0.1.0"), Snapshots: update.Registered(), Apply: true})
	if err == nil || !strings.Contains(err.Error(), "topology/hosts/host-1.yaml has both lock_memory and preallocate_memory") {
		t.Errorf("want a refusal naming the file and both settings, got %v", err)
	}
}

// handoff records what the CLI hands to mise and answers with exit.
type handoff struct {
	dir  string
	env  []string
	cmd  string
	args []string
	exit error
}

func (h *handoff) run(dir string, env []string, name string, args ...string) error {
	h.dir, h.env, h.cmd, h.args = dir, env, name, args
	return h.exit
}

func TestACLIThatIsNotTheTargetsRunsTheTargetsFromTheProjectAndReturnsItsExit(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	start := git(t, root, "rev-parse", "HEAD")
	h := &handoff{exit: errors.New("exit status 3")}
	_, err := runUpdate(t, root, update.Options{
		Releases: releases(pinned, "v0.0.3", "v0.1.0"), To: "v0.1.0", Apply: true, Build: buildinfo.Parse("0.0.2"), Handoff: h.run,
	})
	if err != h.exit {
		t.Errorf("error %v, want the target's exit %v", err, h.exit)
	}
	if h.cmd != cliOf("v0.1.0") || strings.Join(h.args, " ") != "update --to v0.1.0 --yes" {
		t.Errorf("ran %s %v", h.cmd, h.args)
	}
	if h.dir != root {
		t.Errorf("ran in %s, want the project %s", h.dir, root)
	}
	if !slices.Contains(h.env, update.TargetRunEnv+"=v0.0.2") {
		t.Errorf("the run is not marked as the target's: %v", h.env)
	}
	if git(t, root, "rev-parse", "HEAD") != start || git(t, root, "branch", "--list", "deps/*") != "" {
		t.Error("the older CLI changed the repository")
	}
}

func TestTheHandedOffRunIsAlwaysGivenTheTargetAndYesOnlyWhenAsked(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	h := &handoff{}
	if _, err := runUpdate(t, root, update.Options{Releases: releases(pinned, "v0.0.3"), Build: buildinfo.Parse("0.0.2"), Handoff: h.run}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(h.args, " "); got != "update --to v0.0.3" {
		t.Errorf("ran %s %s", h.cmd, got)
	}
}

func TestAMarkedRunThatIsNotTheTargetsFailsInsteadOfStartingAnother(t *testing.T) {
	t.Parallel()
	for stamp, running := range map[string]string{"0.0.2": "this is v0.0.2", "dev": "this is dev"} {
		root := newProject(t, pinned, "a")
		start := git(t, root, "rev-parse", "HEAD")
		h := &handoff{}
		_, err := runAs(t, root, update.Options{
			Releases: releases(pinned, "v0.1.0"), Build: buildinfo.Parse(stamp), StartedBy: "v0.0.1", Handoff: h.run,
		}, update.Run)
		if err == nil || !strings.Contains(err.Error(), "the CLI of v0.1.0") || !strings.Contains(err.Error(), running) {
			t.Errorf("%s: error %v, want one naming both versions", stamp, err)
		}
		if h.cmd != "" || git(t, root, "rev-parse", "HEAD") != start {
			t.Errorf("%s: the run went on", stamp)
		}
	}
}

func TestARunStartedWithTheMarkerSetIsTheTargetsAndStartsNoOther(t *testing.T) {
	root := newProject(t, pinned, "a")
	t.Setenv(update.TargetRunEnv, pinned)
	h := &handoff{}
	o := update.Defaults(root, buildinfo.Parse("0.0.3"), nil)
	o.Releases, o.Handoff = releases(pinned, "v0.1.0"), h.run
	_, err := runAs(t, root, o, update.Run)
	if err == nil || !strings.Contains(err.Error(), "started as the CLI of v0.1.0, but this is v0.0.3") || h.cmd != "" {
		t.Errorf("error %v, ran %q", err, h.cmd)
	}
}

func TestTheTargetsCLIRunsTheUpdateItselfEvenWhenMarked(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	h := &handoff{}
	if _, err := runUpdate(t, root, update.Options{
		Releases: releases(pinned, "v0.0.3"), Build: buildinfo.Parse("0.0.3"), StartedBy: pinned, Apply: true, Handoff: h.run,
	}); err != nil {
		t.Fatal(err)
	}
	if h.cmd != "" {
		t.Error("the target's CLI started another")
	}
	if git(t, root, "log", "-1", "--format=%s") != "chore(deps): update autark8s to v0.0.3" {
		t.Error("the update was not made")
	}
}

func TestACLIStampedWithoutTheVMatchesATargetWithIt(t *testing.T) {
	t.Parallel()
	for _, startedBy := range []string{"", pinned} {
		root := newProject(t, pinned, "a")
		h := &handoff{}
		if _, err := runUpdate(t, root, update.Options{
			Releases: releases(pinned, "v0.0.4"), Build: buildinfo.Parse("0.0.4"), StartedBy: startedBy, Apply: true, Handoff: h.run,
		}); err != nil {
			t.Fatalf("started by %q: %v", startedBy, err)
		}
		if h.cmd != "" || git(t, root, "log", "-1", "--format=%s") != "chore(deps): update autark8s to v0.0.4" {
			t.Errorf("started by %q: the update was not made by this CLI", startedBy)
		}
	}
}

// withoutGitleaks makes the project what v0.0.2 rendered: no .gitleaks.toml.
func withoutGitleaks(t *testing.T, root string) {
	t.Helper()
	git(t, root, "rm", "-q", ".gitleaks.toml")
	git(t, root, "commit", "-q", "-m", "remove .gitleaks.toml")
}

func TestAProjectWithoutGitleaksGetsItInV003sCommitAndTheCheckPasses(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	withoutGitleaks(t, root)
	start := git(t, root, "rev-parse", "HEAD")

	if _, err := runUpdate(t, root, update.Options{
		Releases: releases(pinned, "v0.0.3"), Snapshots: update.Registered(), Apply: true,
	}); err != nil {
		t.Fatal(err)
	}

	files := strings.Fields(git(t, root, "diff-tree", "--no-commit-id", "--name-only", "-r", "HEAD"))
	if !slices.Contains(files, ".gitleaks.toml") || git(t, root, "rev-list", "--count", start+"..HEAD") != "1" {
		t.Errorf("v0.0.3's one commit changed %v", files)
	}
	if !strings.Contains(read(t, root, ".gitleaks.toml"), "useDefault = true") {
		t.Errorf(".gitleaks.toml:\n%s", read(t, root, ".gitleaks.toml"))
	}
	gitleaks, err := exec.LookPath("gitleaks")
	if err != nil {
		t.Skip("gitleaks is not installed")
	}
	check := exec.Command(gitleaks, "dir", ".", "--config", ".gitleaks.toml", "--no-banner", "--log-level", "error")
	check.Dir = root
	if out, err := check.CombinedOutput(); err != nil {
		t.Errorf("gitleaks: %v\n%s", err, out)
	}
}

func TestAProjectThatHasGitleaksKeepsItAsItIs(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	own := "title = \"mine\"\n"
	if err := os.WriteFile(filepath.Join(root, ".gitleaks.toml"), []byte(own), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, root, "commit", "-q", "-am", "own gitleaks config")

	if _, err := runUpdate(t, root, update.Options{
		Releases: releases(pinned, "v0.0.3"), Snapshots: update.Registered(), Apply: true,
	}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, root, ".gitleaks.toml"); got != own {
		t.Errorf(".gitleaks.toml changed:\n%s", got)
	}
}

var verifyLines = regexp.MustCompile(`(?m)^  # Flux takes the release only.*\n  verify:\n(?:    .*\n)+`)

// beforeTheSignatureCheck makes the cluster's file what a release without the check wrote.
func beforeTheSignatureCheck(t *testing.T, root, cluster string) (with, without string) {
	t.Helper()
	f := "kubernetes/" + cluster + "/" + cluster + ".autark8s.yaml"
	with = read(t, root, f)
	without = verifyLines.ReplaceAllString(with, "")
	if without == with {
		t.Fatalf("%s has no verify block:\n%s", f, with)
	}
	write(t, root, f, without)
	return with, without
}

func TestTheSignatureCheckIsWrittenInV004sCommitWhereItIsMissing(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a", "b", "mirrored", "checked")
	autark8s(t, "--project", root, "cluster", "component", "add", "a", "infra:image-automation")
	file := func(c string) string { return "kubernetes/" + c + "/" + c + ".autark8s.yaml" }
	wantA, _ := beforeTheSignatureCheck(t, root, "a")
	wantB, _ := beforeTheSignatureCheck(t, root, "b")
	_, mirrored := beforeTheSignatureCheck(t, root, "mirrored")
	mirror := "oci://registry.example.com/mirror/kubernetes"
	mirrored = strings.Replace(mirrored, artifact, mirror, 1)
	write(t, root, file("mirrored"), mirrored)
	checked := strings.Replace(read(t, root, file("checked")), "provider: cosign", "provider: cosign # kept", 1)
	write(t, root, file("checked"), checked)
	git(t, root, "add", "-A")
	git(t, root, "commit", "-qm", "clusters made before the check")
	if !strings.Contains(wantA, "image-automation") {
		t.Fatalf("the component is not in the file:\n%s", wantA)
	}

	if _, err := runUpdate(t, root, update.Options{
		Releases: releases(pinned, "v0.0.3", "v0.0.4", "v0.1.0"), Snapshots: update.Registered(), Apply: true,
	}); err != nil {
		t.Fatal(err)
	}

	if got := git(t, root, "log", "-1", "--format=%s"); got != "chore(deps): update autark8s to v0.1.0" {
		t.Errorf("commit %q", got)
	}
	changed := strings.Fields(git(t, root, "diff-tree", "--no-commit-id", "--name-only", "-r", "HEAD"))
	for _, c := range []string{"a", "b"} {
		if !slices.Contains(changed, file(c)) {
			t.Errorf("v0.1.0's commit does not change %s: %v", file(c), changed)
		}
	}
	// What init and add write for the cluster, apart from the pins.
	for c, want := range map[string]string{"a": wantA, "b": wantB} {
		if got := read(t, root, file(c)); got != bump(want, "v0.1.0") {
			t.Errorf("%s:\n%s\nwant:\n%s", c, got, bump(want, "v0.1.0"))
		}
	}
	if got := read(t, root, file("mirrored")); got != bump(mirrored, "v0.1.0") {
		t.Errorf("the mirror's file:\n%s", got)
	}
	if got := read(t, root, file("checked")); got != bump(checked, "v0.1.0") {
		t.Errorf("the cluster that had a check:\n%s", got)
	}
}

// unchanged fails unless the project is still at start, on its branch, with no deps/ branch and no file changed.
func unchanged(t *testing.T, root, start string) {
	t.Helper()
	if git(t, root, "rev-parse", "HEAD") != start || git(t, root, "branch", "--list", "deps/*") != "" || git(t, root, "status", "--porcelain") != "" {
		t.Errorf("the project changed:\n%s\n%s", git(t, root, "branch", "-a"), git(t, root, "status", "--porcelain"))
	}
}

func TestAnArtifactWhoseSignatureFailsStopsTheUpdateBeforeAnyChange(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	start := git(t, root, "rev-parse", "HEAD")
	_, err := runUpdate(t, root, update.Options{
		Releases: releases(pinned, "v0.0.3", "v0.0.4"), Apply: true,
		Verify: fakeVerifier{refuse: map[string]string{"v0.0.4": "no matching signatures"}},
	})
	if err == nil || !strings.Contains(err.Error(), "v0.0.4") || !strings.Contains(err.Error(), "no matching signatures") {
		t.Errorf("error %v, want one naming v0.0.4 and what cosign said", err)
	}
	unchanged(t, root, start)
}

// onMirror moves the project's first cluster, which pins a digest, to mirror, and commits it.
func onMirror(t *testing.T, root, mirror string) {
	t.Helper()
	f := "kubernetes/a/a.autark8s.yaml"
	write(t, root, f, strings.Replace(read(t, root, f), artifact, mirror, 1))
	git(t, root, "commit", "-qam", "a mirror")
}

func TestAMirrorWhoseDigestDiffersOrCannotBeReadStopsTheUpdateBeforeAnyChange(t *testing.T) {
	t.Parallel()
	mirror := "oci://registry.example.com/mirror/kubernetes"
	for name, d := range map[string]mirrorDigests{
		"differs":    {mirror: mirror, digest: digestOf("another")},
		"unreadable": {mirror: mirror, err: errors.New("connection refused")},
	} {
		root := newProject(t, pinned, "a", "b")
		onMirror(t, root, mirror)
		start := git(t, root, "rev-parse", "HEAD")
		_, err := runUpdate(t, root, update.Options{Releases: releases(pinned, "v0.0.3"), Digests: d, Apply: true})
		if err == nil || !strings.Contains(err.Error(), "v0.0.3") || !strings.Contains(err.Error(), "kubernetes/a/a.autark8s.yaml") {
			t.Errorf("%s: error %v, want one naming v0.0.3 and the cluster's file", name, err)
		}
		unchanged(t, root, start)
	}
}

func TestAMirrorWhoseDigestMatchesIsWrittenAndWarnedAboutAtTheStartAndTheEnd(t *testing.T) {
	t.Parallel()
	mirror := "oci://registry.example.com/mirror/kubernetes"
	root := newProject(t, pinned, "a", "b")
	onMirror(t, root, mirror)
	f := "kubernetes/a/a.autark8s.yaml"
	before := read(t, root, f)

	res, err := runUpdate(t, root, update.Options{
		Releases: releases(pinned, "v0.0.3"), Digests: mirrorDigests{mirror: mirror, digest: digestOf("v0.0.3")}, Apply: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := read(t, root, f), bump(before, "v0.0.3"); got != want {
		t.Errorf("the file:\n%s\nwant:\n%s", got, want)
	}
	warning := "warning: cluster a takes the platform from " + mirror
	first, last := strings.Index(res.out, warning), strings.LastIndex(res.out, warning)
	if first < 0 || first > strings.Index(res.out, "updating ") || last < strings.Index(res.out, "release notes:") {
		t.Errorf("want the warning before the update and after the notes:\n%s", res.out)
	}
	if strings.Contains(res.out, "cluster b ") {
		t.Errorf("a cluster on ghcr.io was warned about:\n%s", res.out)
	}
}

func TestATargetCLIWhoseAttestationFailsIsNotRun(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	start := git(t, root, "rev-parse", "HEAD")
	h := &handoff{}
	_, err := runUpdate(t, root, update.Options{
		Releases: releases(pinned, "v0.0.3"), Build: buildinfo.Parse("0.0.2"), Apply: true, Handoff: h.run,
		Verify: fakeVerifier{refuseCLI: map[string]string{"v0.0.3": "GitHub holds no attestation of it"}},
	})
	if err == nil || !strings.Contains(err.Error(), "v0.0.3") || !strings.Contains(err.Error(), "no attestation") {
		t.Errorf("error %v, want one naming v0.0.3 and what failed", err)
	}
	if h.cmd != "" {
		t.Errorf("ran %s", h.cmd)
	}
	unchanged(t, root, start)
}

// onMirrorWithoutDigest moves the project's second cluster, which pins no digest, to mirror, and commits it.
func onMirrorWithoutDigest(t *testing.T, root, mirror string) string {
	t.Helper()
	f := "kubernetes/b/b.autark8s.yaml"
	before := read(t, root, f)
	if strings.Contains(before, "digest:") {
		t.Fatalf("the fixture pins a digest:\n%s", before)
	}
	write(t, root, f, strings.Replace(before, artifact, mirror, 1))
	git(t, root, "commit", "-qam", "a mirror without a digest")
	return f
}

func TestAMirrorWithoutADigestWhoseTagNamesAnotherDigestStopsTheUpdateBeforeAnyChange(t *testing.T) {
	t.Parallel()
	mirror := "oci://registry.example.com/mirror/kubernetes"
	for name, d := range map[string]mirrorDigests{
		"differs":    {mirror: mirror, digest: digestOf("another")},
		"unreadable": {mirror: mirror, err: errors.New("connection refused")},
	} {
		root := newProject(t, pinned, "a", "b")
		f := onMirrorWithoutDigest(t, root, mirror)
		start := git(t, root, "rev-parse", "HEAD")
		_, err := runUpdate(t, root, update.Options{Releases: releases(pinned, "v0.0.3"), Digests: d, Apply: true})
		if err == nil || !strings.Contains(err.Error(), "v0.0.3") || !strings.Contains(err.Error(), f) {
			t.Errorf("%s: error %v, want one naming v0.0.3 and the cluster's file", name, err)
		}
		unchanged(t, root, start)
	}
}

func TestAMirrorWithoutADigestWhoseTagMatchesIsWarnedAboutAndGetsNoDigest(t *testing.T) {
	t.Parallel()
	mirror := "oci://registry.example.com/mirror/kubernetes"
	root := newProject(t, pinned, "a", "b")
	f := onMirrorWithoutDigest(t, root, mirror)
	before := read(t, root, f)

	res, err := runUpdate(t, root, update.Options{
		Releases: releases(pinned, "v0.0.3"), Digests: mirrorDigests{mirror: mirror, digest: digestOf("v0.0.3")}, Apply: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := read(t, root, f), bump(before, "v0.0.3"); got != want || strings.Contains(got, "digest:") {
		t.Errorf("the file:\n%s\nwant:\n%s", got, want)
	}
	if !strings.Contains(res.out, "warning: cluster b takes the platform from "+mirror) {
		t.Errorf("no warning about cluster b:\n%s", res.out)
	}
}

// releaseAgeLines is what init writes into mise.toml's [settings] to exempt the release's tools from mise's minimum release age.
const releaseAgeLines = "# A new release of autark8s installs without mise's minimum release age; `autark8s update` verifies its attestation itself.\n" +
	"minimum_release_age_excludes = [\"autark8s\", \"autark8s-tools\"]\n"

func TestAProjectMadeBeforeTheReleaseAgeExcludesGetsThemInV004sCommitAsInitWritesThem(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	want := read(t, root, "mise.toml")
	if !strings.Contains(want, releaseAgeLines) {
		t.Fatalf("init does not write the excludes:\n%s", want)
	}
	write(t, root, "mise.toml", strings.Replace(want, releaseAgeLines, "", 1))
	git(t, root, "commit", "-qam", "mise.toml as v0.0.2 wrote it")

	if _, err := runUpdate(t, root, update.Options{
		Releases: releases(pinned, "v0.0.3", "v0.0.4", "v0.1.0"), Snapshots: update.Registered(), Apply: true,
	}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, root, "mise.toml"); got != bump(want, "v0.1.0") {
		t.Errorf("mise.toml:\n%s\nwant:\n%s", got, bump(want, "v0.1.0"))
	}
	changed := strings.Fields(git(t, root, "diff-tree", "--no-commit-id", "--name-only", "-r", "HEAD"))
	if !slices.Contains(changed, "mise.toml") {
		t.Errorf("v0.1.0's commit does not change mise.toml: %v", changed)
	}
}

func TestAProjectThatListsTheReleaseAgeExcludesKeepsThemAsTheyAre(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	mine := "minimum_release_age_excludes = [\"autark8s\", \"jq\"] # mine\n"
	write(t, root, "mise.toml", strings.Replace(read(t, root, "mise.toml"), releaseAgeLines, mine, 1))
	git(t, root, "commit", "-qam", "my own excludes")
	before := read(t, root, "mise.toml")

	if _, err := runUpdate(t, root, update.Options{
		Releases: releases(pinned, "v0.0.3", "v0.0.4", "v0.1.0"), Snapshots: update.Registered(), Apply: true,
	}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, root, "mise.toml"); got != bump(before, "v0.1.0") {
		t.Errorf("mise.toml:\n%s\nwant:\n%s", got, bump(before, "v0.1.0"))
	}
}

func TestAToolsArchiveWhoseAttestationFailsStopsTheUpdateBeforeAnyChange(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	start := git(t, root, "rev-parse", "HEAD")
	_, err := runUpdate(t, root, update.Options{
		Releases: releases(pinned, "v0.0.3"), Apply: true,
		Verify: fakeVerifier{refuseTools: map[string]string{"v0.0.3": "no matching CertificateIdentity"}},
	})
	if err == nil || !strings.Contains(err.Error(), "v0.0.3") || !strings.Contains(err.Error(), "no matching CertificateIdentity") {
		t.Errorf("error %v, want one naming v0.0.3 and what cosign said", err)
	}
	unchanged(t, root, start)
}

func TestTheToolsVerifiedAreThoseOfTheVersionTheUpdateEndsOn(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	var checked []string
	if _, err := runUpdate(t, root, update.Options{
		Releases: releases(pinned, "v0.0.3", "v0.0.4"), Apply: true,
		Snapshots: update.Snapshots{"v0.0.3": {DeployAlone: true}},
		Verify:    fakeVerifier{tools: &checked},
	}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(checked, []string{"v0.0.3"}) {
		t.Errorf("checked the tools of %v, want v0.0.3's, where the update ends", checked)
	}
}

func TestAPatchOfAnOlderLineIsTheTargetWhenNamed(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	list := releases(pinned, "v0.1.0", "v0.1.1", "v0.2.0")

	res, err := runUpdate(t, root, update.Options{Releases: list, To: "v0.1.1", Apply: true})
	if err != nil {
		t.Fatalf("%v\n%s", err, res.out)
	}

	if got := git(t, root, "log", "--format=%s", "-3"); got != "chore(deps): update autark8s to v0.1.1\nchore(deps): update autark8s to v0.1.0\ninit" {
		t.Errorf("commits:\n%s", got)
	}
}

func TestReleasesAreTakenInVersionOrderHoweverGitHubListsThem(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	start := git(t, root, "rev-parse", "HEAD")

	res, err := runUpdate(t, root, update.Options{Releases: releases("v0.2.0", "v0.0.4", "v0.1.0", "v0.0.3", pinned), Apply: true})
	if err != nil {
		t.Fatalf("%v\n%s", err, res.out)
	}

	want := "chore(deps): update autark8s to v0.2.0\nchore(deps): update autark8s to v0.1.0\nchore(deps): update autark8s to v0.0.4\nchore(deps): update autark8s to v0.0.3"
	if got := subjects(t, root, start); got != want {
		t.Errorf("commits, newest first:\n%s\nwant:\n%s", got, want)
	}
}

func TestTheUpdateToV020RewritesTheSecretsRuleOfAV010ProjectsAgentsFile(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	rule := "- **Secrets:** never print a secret or read it into the conversation; to use one, pipe the command's output into the command that needs it"
	v010 := "- **Secrets:** never generate, write, decrypt, print or read the value of a secret: not from a `*.sops.yaml`, not from a cluster (`kubectl get secret -o yaml`), not from disk (`~/.ssh/`)."
	agents := read(t, root, "AGENTS.md")
	line := agents[strings.Index(agents, rule):]
	line = line[:strings.Index(line, "\n")]
	write(t, root, "AGENTS.md", strings.Replace(agents, line, v010, 1)+"\nour own notes\n")
	git(t, root, "commit", "-q", "-am", "a v0.1.0 project")
	if _, err := runUpdate(t, root, update.Options{Releases: releases(pinned, "v0.2.0"), Snapshots: update.Snapshots{"v0.2.0": update.Registered()["v0.2.0"]}, Apply: true}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, root, "AGENTS.md"); got != agents+"\nour own notes\n" {
		t.Errorf("AGENTS.md is not the starter's with our notes:\n%s", got)
	}
}

func TestTheUpdateToV020RewritesTheVolumeRuleAndNamesAnEditedOne(t *testing.T) {
	t.Parallel()
	const v010 = "**Never remove a `prevent_destroy`** to get an apply through."
	const v020 = "**Never apply a plan that deletes a volume** the person hasn't confirmed."
	for name, c := range map[string]struct {
		rule, want string
		named      bool
	}{
		"as v0.1.0 wrote it": {v010, v020, false},
		"edited by hand":     {"**Never, ever remove a `prevent_destroy`.**", "**Never, ever remove a `prevent_destroy`.**", true},
		"removed by hand":    {"**Be careful.**", "**Be careful.**", false},
		"as v0.1.0 wrote it, with a mention of our own": {v010 + " Our database has `prevent_destroy` too.", v020 + " Our database has `prevent_destroy` too.", false},
	} {
		t.Run(name, func(t *testing.T) {
			root := newProject(t, pinned, "a")
			agents := read(t, root, "AGENTS.md")
			if strings.Count(agents, v020) != 1 {
				t.Fatalf("the starter's rule changed:\n%s", agents)
			}
			write(t, root, "AGENTS.md", strings.Replace(agents, v020, c.rule, 1))
			git(t, root, "commit", "-q", "-am", "a v0.1.0 project")
			out := toV020(t, root)
			if got := read(t, root, "AGENTS.md"); got != strings.Replace(agents, v020, c.want, 1) {
				t.Errorf("AGENTS.md:\n%s", got)
			}
			if named := strings.Contains(out, "left the `prevent_destroy` rule in AGENTS.md as it is"); named != c.named {
				t.Errorf("named: %v, want %v:\n%s", named, c.named, out)
			}
			var again bytes.Buffer
			if files, err := (update.VolumeRule{}).Apply(update.Env{Root: root, Out: &again}); err != nil || len(files) > 0 || (again.Len() > 0) != c.named {
				t.Errorf("a second run changed %v, %v, said %q", files, err, again.String())
			}
		})
	}
}

func TestTheUpdateToV020RenamesTheCommandsAV010ProjectCarriesAndTheNextRunChangesNothing(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	old := strings.NewReplacer("admin check --ssh", "admin check:ssh", "admin check --age", "admin check:age").Replace(read(t, root, "mise.toml"))
	if !strings.Contains(old, "admin check:ssh") {
		t.Fatal("the starter has no admin check task to make a v0.1.0 one from")
	}
	write(t, root, "mise.toml", old)
	header := "# state: the S3-compatible bucket that holds every cluster's OpenTofu state; `autark8s state set` sets it.\n# admins.<name>.ssh_key: a key; `autark8s admin add:ssh` sets it.\n# admins.<name>.age_key: a recipient; `autark8s admin add:age` sets it.\n# clusters.<name>.age_key: `autark8s cluster add:age` sets it.\n"
	write(t, root, "autark8s.yaml", header+"dns: {}\nstate:\n  bucket: example-tofu-state # ours\n  region: region-1\n  endpoint: https://s3.region-1.example.com\n")
	git(t, root, "add", "-A")
	git(t, root, "commit", "-q", "-m", "a v0.1.0 project")
	if _, err := runUpdate(t, root, update.Options{Releases: releases(pinned, "v0.2.0"), Snapshots: update.Snapshots{"v0.2.0": update.Registered()["v0.2.0"]}, Apply: true}); err != nil {
		t.Fatal(err)
	}
	mise, yaml := read(t, root, "mise.toml"), read(t, root, "autark8s.yaml")
	for _, want := range []string{"run = \"autark8s admin check --ssh\"", "run = \"autark8s admin check --age\"", "(autark8s admin check --ssh)"} {
		if !strings.Contains(mise, want) {
			t.Errorf("mise.toml lacks %s:\n%s", want, mise)
		}
	}
	for _, want := range []string{"`autark8s admin add --ssh` sets it", "`autark8s admin add --age` sets it", "`autark8s cluster add` sets it",
		"# state.default.s3: the S3-compatible bucket a new cluster keeps its OpenTofu state in",
		"state:\n  default:\n    s3:\n      bucket: example-tofu-state # ours\n      region: region-1\n      endpoint: https://s3.region-1.example.com\n"} {
		if !strings.Contains(yaml, want) {
			t.Errorf("autark8s.yaml lacks %s:\n%s", want, yaml)
		}
	}
	for _, old := range []string{"admin check:ssh", "admin check:age", "admin add:ssh", "admin add:age", "cluster add:age", "state set"} {
		if strings.Contains(mise+yaml, old) {
			t.Errorf("the old name %s is left", old)
		}
	}
	steps := update.Registered()["v0.2.0"].Steps
	for _, s := range steps {
		if files, err := s.Apply(update.Env{Root: root, From: "v0.2.0", Version: "v0.2.0"}); err != nil || len(files) > 0 {
			t.Errorf("a second run changed %v, %v", files, err)
		}
	}
}

func TestTheUpdateToV020NamesTheSecretCommandsInTheFilesAV010ProjectHolds(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	toV010 := strings.NewReplacer("`autark8s secret sync`", "`autark8s sops render`", "`autark8s secret new`", "`autark8s-secret-skeleton`")
	starters := map[string]string{}
	for _, file := range []string{"autark8s.yaml", ".sops.yaml", "AGENTS.md"} {
		starters[file] = read(t, root, file)
		if old := toV010.Replace(starters[file]); old == starters[file] {
			t.Fatalf("the starter %s names no secret command", file)
		} else {
			write(t, root, file, old)
		}
	}
	git(t, root, "commit", "-q", "-am", "a v0.1.0 project")
	if _, err := runUpdate(t, root, update.Options{Releases: releases(pinned, "v0.2.0"), Snapshots: update.Snapshots{"v0.2.0": update.Registered()["v0.2.0"]}, Apply: true}); err != nil {
		t.Fatal(err)
	}
	for file, want := range starters {
		if got := read(t, root, file); got != want {
			t.Errorf("%s is not the starter's:\n%s", file, got)
		}
	}
}

func TestTheUpdateToV020NamesTheCheckCommandsInTheFilesAV010ProjectHolds(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	toV010 := strings.NewReplacer("(autark8s check)", "(autark8s-check)", `run = "autark8s check"`, `run = "autark8s-check"`,
		"`autark8s host capacity`", "`autark8s-host-capacity`", "`autark8s doctor`", "`autark8s-doctor`", "autark8s check caches", "autark8s-check caches")
	starters := map[string]string{}
	for _, file := range []string{"mise.toml", "AGENTS.md", ".gitignore"} {
		starters[file] = read(t, root, file)
		if old := toV010.Replace(starters[file]); old == starters[file] {
			t.Fatalf("the starter %s names no check command", file)
		} else {
			write(t, root, file, old)
		}
	}
	git(t, root, "commit", "-q", "-am", "a v0.1.0 project")
	if _, err := runUpdate(t, root, update.Options{Releases: releases(pinned, "v0.2.0"), Snapshots: update.Snapshots{"v0.2.0": update.Registered()["v0.2.0"]}, Apply: true}); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"AGENTS.md", ".gitignore"} {
		if got := read(t, root, file); got != starters[file] {
			t.Errorf("%s is not the starter's:\n%s", file, got)
		}
	}
	mise := read(t, root, "mise.toml")
	if !strings.Contains(mise, "description = \"Run the static checks (autark8s check)\"\nrun = \"autark8s check\"\n") || strings.Contains(mise, "autark8s-check\"\n") {
		t.Errorf("mise.toml:\n%s", mise)
	}
}

func TestTheUpdateToV020MakesGitleaksScanTheSopsCreationRulesFile(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	config := read(t, root, ".gitleaks.toml")
	old := strings.NewReplacer(
		"SOPS-encrypted files.", "SOPS files.",
		`paths = ['''[^/]\.sops\.ya?ml$''']`, `paths = ['''\.sops\.ya?ml$''']`,
		"AGE-SECRET-KEY- or AGE-SECRET-KEY-PQ-.", "AGE-SECRET-KEY-.",
		"\n\n# gitleaks' age-secret-key rule matches only classic keys; age also writes post-quantum ones.\n[[rules]]\nid = \"age-secret-key-pq\"\ndescription = \"A post-quantum age private key, which starts with AGE-SECRET-KEY-PQ-.\"\nregex = '''AGE-SECRET-KEY-PQ-1[0-9A-Z]{58}'''\n", "\n",
	).Replace(config)
	if old == config || !strings.Contains(old, `paths = ['''\.sops\.ya?ml$''']`) {
		t.Fatalf("the starter's SOPS allowlist changed:\n%s", config)
	}
	write(t, root, ".gitleaks.toml", old)
	git(t, root, "commit", "-q", "-am", "a v0.1.0 project")
	toV020(t, root)
	if got := read(t, root, ".gitleaks.toml"); got != config {
		t.Errorf(".gitleaks.toml is not the starter's:\n%s", got)
	}
	for _, s := range update.Registered()["v0.2.0"].Steps {
		if files, err := s.Apply(update.Env{Root: root, From: "v0.1.1", Version: "v0.2.0"}); err != nil || len(files) > 0 {
			t.Errorf("a second run changed %v, %v", files, err)
		}
	}
}

func TestArchiveVerificationFollowsDeployAloneEndpoint(t *testing.T) {
	t.Parallel()
	for _, endpoint := range []string{"v0.1.2", "v0.2.0"} {
		t.Run(endpoint, func(t *testing.T) {
			root := newProject(t, "v0.1.1")
			var checked []string
			snapshots := update.Snapshots{"v0.2.0": {EmbeddedTools: true}}
			alone := snapshots[endpoint]
			alone.DeployAlone = true
			snapshots[endpoint] = alone
			res, err := runUpdate(t, root, update.Options{
				Releases:  releases("v0.1.1", "v0.1.2", "v0.2.0-rc.1", "v0.2.0-rc.2", "v0.2.0", "v0.2.1"),
				Snapshots: snapshots,
				Verify:    fakeVerifier{tools: &checked},
			})
			if err != nil {
				t.Fatal(err)
			}
			var want []string
			if endpoint == "v0.1.2" {
				want = []string{endpoint}
			}
			if !slices.Equal(checked, want) || !strings.Contains(res.out, endpoint+" must be deployed on its own") {
				t.Fatalf("checked %v, output %s", checked, res.out)
			}
			if got := git(t, root, "log", "-1", "--format=%s"); got != "chore(deps): update autark8s to "+endpoint {
				t.Error(got)
			}
			if strings.Contains(git(t, root, "log", "--format=%s"), "-rc.") {
				t.Error("applied an intermediate candidate")
			}
		})
	}
}

func TestArchiveMigrationPreservesAdjacentExemptions(t *testing.T) {
	t.Parallel()
	root := newProject(t, "v0.1.1")
	text := strings.Replace(read(t, root, "mise.toml"), `["autark8s", "autark8s-tools"]`, `["autark8s", "autark8s-tools", "autark8s-tools"]`, 1)
	write(t, root, "mise.toml", text)
	git(t, root, "commit", "-qam", "exemptions")
	if _, err := runUpdate(t, root, update.Options{Releases: releases("v0.1.1", "v0.2.0"), Snapshots: update.Registered()}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, root, "mise.toml"); !strings.Contains(got, `minimum_release_age_excludes = ["autark8s"]`+"\n") {
		t.Fatal(got)
	}
}

// lockInputs returns a runner that keeps mise.toml as each `mise lock` reads it.
func lockInputs(t *testing.T, root string, inputs *[]string) update.Runner {
	return func(_, name string, args ...string) error {
		if name == "mise" && slices.Equal(args, []string{"lock"}) {
			*inputs = append(*inputs, read(t, root, "mise.toml"))
			write(t, root, "mise.lock", fmt.Sprintf("lock %d\n", len(*inputs)))
		}
		return nil
	}
}

func TestTheSnapshotThatEmbedsTheToolsDecidesTheLayoutOfEachRelease(t *testing.T) {
	t.Parallel()
	root := newProject(t, "v0.1.1")
	var inputs, checked []string
	_, err := runUpdate(t, root, update.Options{
		Releases:  releases("v0.1.1", "v0.1.2", "v0.2.0", "v0.3.0", "v0.3.1"),
		Snapshots: update.Snapshots{"v0.3.0": {EmbeddedTools: true}},
		Verify:    fakeVerifier{tools: &checked},
		Run:       lockInputs(t, root, &inputs),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(checked) > 0 {
		t.Errorf("checked the archive of %v", checked)
	}
	if len(inputs) != 4 {
		t.Fatalf("locked %d times, want 4", len(inputs))
	}
	for i, tag := range []string{"v0.1.2", "v0.2.0"} {
		if in := inputs[i]; !strings.Contains(in, "autark8s-tools/mise.toml?ref="+tag) || !strings.Contains(in, "[tools.autark8s-tools]") || strings.Contains(in, pinsInclude) {
			t.Errorf("%s does not lock the archive's layout:\n%s", tag, in)
		}
	}
	for i, tag := range []string{"v0.3.0", "v0.3.1"} {
		if in := inputs[i+2]; !strings.Contains(in, pinsInclude) || strings.Contains(in, "autark8s-tools") || !strings.Contains(in, `version = "`+tag+`"`) {
			t.Errorf("%s does not lock the CLI's pins file:\n%s", tag, in)
		}
	}
}

func TestAPatchAfterTheMoveRemovesAnArchivePinAddedAgainAndKeepsNewComments(t *testing.T) {
	t.Parallel()
	root := newProject(t, "v0.1.1")
	updateWith := func(releases fakeReleases) string {
		t.Helper()
		var inputs, checked []string
		_, err := runUpdate(t, root, update.Options{Releases: releases, Snapshots: update.Registered(), Verify: fakeVerifier{tools: &checked}, Run: lockInputs(t, root, &inputs)})
		if err != nil {
			t.Fatal(err)
		}
		if len(inputs) != 1 || len(checked) > 0 {
			t.Fatalf("locked %d times and checked the archive of %v", len(inputs), checked)
		}
		return inputs[0]
	}
	updateWith(releases("v0.1.1", "v0.2.0"))

	const note = "# Our autark8s scripts pin their tools here."
	write(t, root, "mise.toml", strings.Replace(read(t, root, "mise.toml"), "[tools.autark8s]", note+"\n[tools.autark8s]", 1))
	git(t, root, "commit", "-qam", "a new comment")
	if got := updateWith(releases("v0.2.0", "v0.2.1")); !strings.Contains(got, note+"\n[tools.autark8s]") {
		t.Errorf("v0.2.1 removed a comment written after the move:\n%s", got)
	}

	write(t, root, "mise.toml", strings.Replace(read(t, root, "mise.toml"), "[tools]\n", "[tools]\nautark8s-tools = \"v0.2.1\"\n", 1))
	git(t, root, "commit", "-qam", "the archive again")
	if got := updateWith(releases("v0.2.1", "v0.2.2")); strings.Contains(got, "autark8s-tools") {
		t.Errorf("v0.2.2 locks the retired archive:\n%s", got)
	}
}

func TestTheMoveToEmbeddedToolsRemovesTheArchivesCommentsHoweverTheyAreWritten(t *testing.T) {
	t.Parallel()
	const tools, alias, pins = "[tools.autark8s-tools]\n", "[tool_alias]\n", "[tools.autark8s]\n"
	starter := map[string]string{
		"include": "# The tools the autark8s scripts run, as release v0.1.1 pins them. A pin in [tools] below wins.\n",
		alias:     "# The autark8s CLI and the autark8s scripts and checks: two archives of one release.\n",
		pins:      "# Keep both on the release the include above names.\n",
	}
	for name, c := range map[string]struct {
		above, comment string
		// kept is what remains of comment, whole lines.
		kept string
	}{
		"as init wrote them":            {},
		"a wrapped header":              {above: "include", comment: "# The tools the autark8s scripts\n# run, as release v0.1.1 pins\n# them. A pin in [tools] below\n# wins.\n"},
		"an edited header":              {above: "include", comment: "# Tools for the autark8s scripts and checks, as release v0.1.1 pins them\n"},
		"a wrapped alias comment":       {above: alias, comment: "# The autark8s\n# CLI and the autark8s scripts and checks:\n# two archives of one release.\n"},
		"an edited alias comment":       {above: alias, comment: "#The CLI and the scripts ship as separate archives\n"},
		"a blank line below":            {above: alias, comment: "# The CLI and the scripts are two archives.\n\n", kept: "\n"},
		"an edited pin comment":         {above: pins, comment: "# keep both of these at the version\n# of the include\n"},
		"a note on the line above":      {above: pins, comment: "# ask Mona before a bump\n# Keep both on the release the include above names.\n", kept: "# ask Mona before a bump\n"},
		"a note on the line below":      {above: pins, comment: "# Keep both on the release the include above names\n# ask Mona\n", kept: "# ask Mona\n"},
		"a comment on a removed line":   {above: tools, comment: tools + "bin = \"x\" # our mirror\n"},
		"kept: rollback":                {above: pins, comment: "# Keep both versions for rollback.\n", kept: "# Keep both versions for rollback.\n"},
		"kept: rollback, wrapped":       {above: pins, comment: "# Keep both versions of the release\n# until the include moves.\n", kept: "# Keep both versions of the release\n# until the include moves.\n"},
		"kept: a note in the same line": {above: pins, comment: "# Keep both on the release the include above names. Ask Mona before a bump.\n", kept: "# Keep both on the release the include above names. Ask Mona before a bump.\n"},
		"kept: the archive's name":      {above: pins, comment: "# Do not add autark8s-tools again.\n", kept: "# Do not add autark8s-tools again.\n"},
		"kept: the project's scripts":   {above: pins, comment: "# Our autark8s scripts pin their tools here.\n", kept: "# Our autark8s scripts pin their tools here.\n"},
		"kept: the project's archives":  {above: alias, comment: "# The autark8s CLI comes from our release archives.\n", kept: "# The autark8s CLI comes from our release archives.\n"},
		"kept: aliases":                 {above: alias, comment: "# Where our own scripts  come from.\n", kept: "# Where our own scripts  come from.\n"},
		"kept: another include":         {above: "include", comment: "# Both files pin the same python version.\n", kept: "# Both files pin the same python version.\n"},
		"kept: another entry":           {above: "[tools]\n", comment: "# Keep both on the release the include above names.\n", kept: "# Keep both on the release the include above names.\n"},
		"kept: in the archive's table":  {above: tools, comment: tools + "# our mirror\n", kept: "# our mirror\n"},
	} {
		t.Run(name, func(t *testing.T) {
			root := newProject(t, "v0.1.1")
			project := read(t, root, "mise.toml")
			clean := project
			for _, comment := range starter {
				if strings.Count(clean, comment) != 1 {
					t.Fatalf("the project's mise.toml has no %q", comment)
				}
				clean = strings.Replace(clean, comment, "", 1)
			}
			before := project
			if c.above != "" {
				if old := starter[c.above]; old != "" {
					before = strings.Replace(before, old, c.comment, 1)
				} else if c.above == tools {
					before = strings.Replace(before, tools, c.comment, 1)
				} else {
					before = strings.Replace(before, "\n"+c.above, "\n"+c.comment+c.above, 1)
				}
			}
			migrated := func(content string) string {
				t.Helper()
				write(t, root, "mise.toml", content)
				git(t, root, "commit", "-q", "--allow-empty", "-am", "the project's mise.toml")
				var inputs []string
				o := update.Options{Releases: releases("v0.1.1", "v0.2.0"), Snapshots: update.Registered(), Run: lockInputs(t, root, &inputs)}
				if _, err := runUpdate(t, root, o); err != nil {
					t.Fatal(err)
				}
				git(t, root, "checkout", "-q", "-")
				return inputs[0]
			}
			got, want := migrated(before), migrated(clean)
			switch c.above {
			case "":
			case "include":
				want = strings.Replace(want, "\ninclude", "\n"+c.kept+"include", 1)
			case tools:
				want = strings.Replace(want, "\n\n[tools]\n", "\n"+c.kept+"\n[tools]\n", 1)
			default:
				want = strings.Replace(want, "\n"+c.above, "\n"+c.kept+c.above, 1)
			}
			if got != want {
				t.Errorf("from\n%s\ngot\n%s\nwant\n%s", before, got, want)
			}
		})
	}
}

func TestAnAdoptersNotesStayThroughRepeatedUpgrades(t *testing.T) {
	t.Parallel()
	const starter, note = "# Keep both on the release the include above names.\n", "# Keep both versions for rollback.\n"
	root := newProject(t, "v0.1.1")
	mise := read(t, root, "mise.toml")
	if strings.Count(mise, starter) != 1 {
		t.Fatalf("the project's mise.toml has no %q", starter)
	}
	write(t, root, "mise.toml", strings.Replace(mise, starter, note+starter, 1))
	git(t, root, "commit", "-qam", "a note")
	from := "v0.1.1"
	for _, to := range []string{"v0.2.0-rc.3", "v0.2.0-rc.4", "v0.2.0", "v0.2.1"} {
		before := read(t, root, "mise.toml")
		if _, err := runUpdate(t, root, update.Options{Releases: releases("v0.1.1", "v0.2.0-rc.3", "v0.2.0-rc.4", "v0.2.0", "v0.2.1"), To: to, Snapshots: update.Registered()}); err != nil {
			t.Fatal(err)
		}
		got := read(t, root, "mise.toml")
		if !strings.Contains(got, "\n"+note+"[tools.autark8s]\n") || strings.Contains(got, starter) {
			t.Errorf("%s has the wrong comments:\n%s", to, got)
		}
		want := strings.ReplaceAll(before, from, to)
		if to == "v0.2.1" {
			want = strings.Replace(want, "\ninclude", "\n# The tools the autark8s CLI runs are in .mise/autark8s.toml, which `autark8s update` writes.\ninclude", 1)
			want = strings.Replace(want, "\n[tools]\n", "\n[tools]\n# Your own tools. A tool pinned here wins over the release's pin in .mise/autark8s.toml.\n", 1)
			want = strings.Replace(want, galaxyInstall, listInstall, 1)
		}
		if from != "v0.1.1" && got != want {
			t.Errorf("%s changed more than the pins and its comments:\n%s\nwant\n%s", to, got, want)
		}
		from = to
	}
}
