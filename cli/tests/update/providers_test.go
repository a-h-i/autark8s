// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/update"
)

const (
	versionsOfA, lockOfA = "tofu/clusters/a/versions.tf", "tofu/clusters/a/.terraform.lock.hcl"
	versionsOfB, lockOfB = "tofu/clusters/b/versions.tf", "tofu/clusters/b/.terraform.lock.hcl"
)

var (
	anyVersion = regexp.MustCompile(`((?:version|constraints) +=) "[0-9.]+"`)
	anyHash    = regexp.MustCompile(`(?m)(^    "(?:h1|zh):.*\n)+`)
)

// onOldProviders is a file of a root with every provider at version 0.0.1.
func onOldProviders(text string) string {
	return anyHash.ReplaceAllString(anyVersion.ReplaceAllString(text, `$1 "0.0.1"`), "    \"h1:old\",\n")
}

func TestTheUpdateGivesEveryRootTheProvidersOfANewOne(t *testing.T) {
	t.Parallel()
	const ownNeed = "    random = {\n      source  = \"hashicorp/random\"\n      version = \"3.1.0\"\n    }\n"
	const ownLock = "provider \"registry.opentofu.org/hashicorp/random\" {\n  version = \"3.1.0\"\n  hashes = [\n    \"h1:own\",\n  ]\n}\n"
	withOwn := func(versions string) string {
		return strings.Replace(versions, "  required_providers {\n", "  required_providers {\n"+ownNeed, 1)
	}
	root := newProject(t, "v0.2.0", "a", "b")
	versions, lock := read(t, root, versionsOfA), read(t, root, lockOfA)
	versionsB := read(t, root, versionsOfB)
	commitFiles(t, root, map[string]string{
		versionsOfA: withOwn(onOldProviders(versions)), lockOfA: onOldProviders(lock) + "\n" + ownLock,
		versionsOfB: onOldProviders(versionsB), lockOfB: onOldProviders(lock),
	})

	res := raiseTo(t, root, "v0.2.0", "v0.2.1", "v0.2.2")

	assertFiles(t, root, map[string]string{
		versionsOfA: withOwn(versions), lockOfA: lock + "\n" + ownLock,
		versionsOfB: versionsB, lockOfB: lock,
	})
	if strings.Contains(res.out, "provider") || strings.Contains(res.out, "does not lock") {
		t.Errorf("printed:\n%s", res.out)
	}
	if got := git(t, root, "log", "--format=%s", "-1", "--", lockOfA); !strings.Contains(got, "v0.2.2") {
		t.Errorf("the providers moved in %q, want the commit of the target", got)
	}
	if got := git(t, root, "status", "--porcelain"); got != "" {
		t.Errorf("left uncommitted:\n%s", got)
	}
}

func TestTheUpdateSaysWhatToDoWhereItLeavesARootsProviders(t *testing.T) {
	t.Parallel()
	root := newProject(t, "v0.2.0", "a", "b")
	old := onOldProviders(read(t, root, lockOfA))
	shared := onOldProviders(read(t, root, versionsOfA))
	want := read(t, root, lockOfB)
	commitFiles(t, root, map[string]string{"tofu/shared.tf": shared, lockOfA: old})
	link := filepath.Join(root, versionsOfA)
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../shared.tf", link); err != nil {
		t.Fatal(err)
	}
	commitFiles(t, root, map[string]string{versionsOfB: onOldProviders(read(t, root, versionsOfB)), lockOfB: old})

	res := raiseTo(t, root, "v0.2.0", "v0.2.1")

	assertFiles(t, root, map[string]string{versionsOfA: shared, lockOfA: old, lockOfB: want})
	for _, part := range []string{
		"left the providers in tofu/clusters/a as they are: versions.tf or .terraform.lock.hcl is a link", "the modules need carlpett/sops ",
		"`tofu -chdir=tofu/clusters/a init -backend=false`",
	} {
		if !strings.Contains(res.out, part) {
			t.Errorf("did not print %q:\n%s", part, res.out)
		}
	}
}

func TestTheUpdateWritesNoLockFileThatGitIgnores(t *testing.T) {
	t.Parallel()
	root := newProject(t, "v0.2.0", "a", "b")
	versions, old := read(t, root, versionsOfA), onOldProviders(read(t, root, lockOfA))
	oldB := onOldProviders(read(t, root, versionsOfB))
	if err := os.Remove(filepath.Join(root, lockOfA)); err != nil {
		t.Fatal(err)
	}
	git(t, root, "rm", "--quiet", "--cached", lockOfB)
	commitFiles(t, root, map[string]string{
		".gitignore": read(t, root, ".gitignore") + "\n.terraform.lock.hcl\n",
		versionsOfA:  onOldProviders(versions), versionsOfB: oldB,
	})
	write(t, root, lockOfB, old)

	res := raiseTo(t, root, "v0.2.0", "v0.2.1")

	assertFiles(t, root, map[string]string{versionsOfA: versions, versionsOfB: oldB, lockOfB: old})
	if _, err := os.Stat(filepath.Join(root, lockOfA)); !os.IsNotExist(err) {
		t.Errorf("wrote a lock file that git ignores: %v", err)
	}
	if want := "left the providers in tofu/clusters/b as they are: git does not track .terraform.lock.hcl; the modules need carlpett/sops "; !strings.Contains(res.out, want) {
		t.Errorf("did not print %q:\n%s", want, res.out)
	}
}

func TestTheUpdateNamesAProviderTheLockFileLacks(t *testing.T) {
	t.Parallel()
	root := newProject(t, "v0.2.0", "a")
	lock, talos, _ := strings.Cut(read(t, root, lockOfA), "provider \"registry.opentofu.org/siderolabs/talos\"")
	version := strings.Split(talos, `"`)[1]
	commitFiles(t, root, map[string]string{lockOfA: lock})

	res := raiseTo(t, root, "v0.2.0", "v0.2.1")

	assertFiles(t, root, map[string]string{lockOfA: lock})
	want := "tofu/clusters/a/.terraform.lock.hcl does not lock siderolabs/talos " + version + ": run `tofu -chdir=tofu/clusters/a init -backend=false` and commit the file\n"
	if !strings.Contains(res.out, want) {
		t.Errorf("did not print %q:\n%s", want, res.out)
	}
}

func TestAbortTakesBackTheLockFileTheUpdateWrote(t *testing.T) {
	t.Parallel()
	root := newProject(t, "v0.2.0", "a")
	old, lock := onOldProviders(read(t, root, versionsOfA)), read(t, root, lockOfA)
	if err := os.Remove(filepath.Join(root, lockOfA)); err != nil {
		t.Fatal(err)
	}
	commitFiles(t, root, map[string]string{versionsOfA: old})
	write(t, root, ".git/hooks/pre-commit", "#!/bin/sh\nexit 1\n")
	if err := os.Chmod(filepath.Join(root, ".git/hooks/pre-commit"), 0o755); err != nil {
		t.Fatal(err)
	}
	opts := update.Options{Releases: releases("v0.2.0", "v0.2.1"), Snapshots: update.Registered(), Apply: true, To: "v0.2.1"}
	if res, err := runUpdate(t, root, opts); err == nil {
		t.Fatalf("the refused commit did not fail the update:\n%s", res.out)
	}
	assertFiles(t, root, map[string]string{lockOfA: lock})

	if res, err := runWith(t, root, opts, update.Abort); err != nil {
		t.Fatalf("%v\n%s", err, res.out)
	}

	assertFiles(t, root, map[string]string{versionsOfA: old})
	if _, err := os.Stat(filepath.Join(root, lockOfA)); !os.IsNotExist(err) {
		t.Errorf("the lock file is still there: %v", err)
	}
}
