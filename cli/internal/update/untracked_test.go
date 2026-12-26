// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/update"
)

func TestAnUntrackedFileWhereAnUpdateWritesIsRefusedBeforeAnythingChanges(t *testing.T) {
	t.Parallel()
	for name, file := range map[string]string{
		"in a tracked folder":    "kubernetes/a/cluster-vars.yaml",
		"in a folder of its own": "kubernetes/new/app.yaml",
		"at the top":             "AGENTS.md",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := newProject(t, pinned, "a")
			if git(t, root, "ls-files", "--", file) != "" {
				git(t, root, "rm", "-q", "--cached", file)
				git(t, root, "commit", "-qm", "untrack")
			}
			write(t, root, file, "the adopter's own\n")
			branch, status := git(t, root, "symbolic-ref", "--short", "HEAD"), git(t, root, "status", "--porcelain")

			_, err := runUpdate(t, root, update.Options{Releases: releases(pinned, "v0.0.3"), Apply: true})

			if err == nil || !strings.Contains(err.Error(), "git does not track these files") || !strings.Contains(err.Error(), strings.Split(file, "app.yaml")[0]) {
				t.Errorf("error: %v", err)
			}
			if read(t, root, file) != "the adopter's own\n" || git(t, root, "status", "--porcelain") != status || git(t, root, "symbolic-ref", "--short", "HEAD") != branch {
				t.Error("the refused update changed the project")
			}
		})
	}
}

func TestEveryFileARegisteredUpdateWritesIsRefusedWhenUntracked(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	autark8s(t, "--project", root, "cluster", "component", "add", "a", "app:lgtm")
	patch, rules := lgtmMerges(t, "")
	commitFiles(t, root, map[string]string{
		at(patchFile, "a"): patch.Bases["v0.0.1"],
		at(rulesFile, "a"): rules.Bases["v0.0.1"],
		"kubernetes/a/configs/platform-monitoring/lgtm/hosts/host.yaml": hostAlertsMerge(t).Bases["v0.0.1"],
	})
	// What the steps for the files outside a cluster's folders look for.
	for f, old := range map[string]string{
		"topology/hosts/host-1.yaml": "lock_memory: true\n",
		".gitignore":                 "# Downloads autark8s-check caches\n",
		".sops.yaml":                 "# `autark8s sops render` rewrites it\n",
	} {
		write(t, root, f, read(t, root, f)+old)
	}
	git(t, root, "rm", "-q", ".gitleaks.toml")
	git(t, root, "commit", "-qam", "files as an old release wrote them")
	start := git(t, root, "rev-parse", "HEAD")
	o := update.Options{Releases: releases(pinned, "v0.0.3", "v0.0.4", "v0.1.0", "v0.2.0", "v0.2.1"), Snapshots: update.Registered(), Apply: true}
	if res, err := runUpdate(t, root, o); err != nil {
		t.Fatalf("%v\n%s", err, res.out)
	}
	written := strings.Split(git(t, root, "diff", "--name-only", start, "HEAD"), "\n")
	git(t, root, "checkout", "-q", start)
	var want []string
	for _, f := range written {
		// mise's lock files and the CLI's mise files have checks of their own.
		if f == "mise.lock" || f == ".mise/autark8s.toml" || f == ".mise/conf.d/autark8s-completion.toml" || strings.HasPrefix(f, ".mise/locks/") {
			continue
		}
		want = append(want, f)
		if git(t, root, "ls-files", "--", f) == "" {
			write(t, root, f, "the adopter's own\n")
		} else {
			git(t, root, "rm", "-q", "--cached", f)
		}
	}
	if len(want) < 10 {
		t.Fatalf("the update wrote only %q", want)
	}
	git(t, root, "commit", "-qm", "untrack")

	_, err := runUpdate(t, root, o)

	if err == nil {
		t.Fatal("the update ran")
	}
	named := strings.Split(err.Error(), "\n  ")[1:]
	for _, f := range want {
		if !slices.ContainsFunc(named, func(n string) bool { return n == f || strings.HasSuffix(n, "/") && strings.HasPrefix(f, n) }) {
			t.Errorf("an update writes %s, and it is not refused when untracked:\n%v", f, err)
		}
	}
}

func TestAnIgnoredFileWhereAnUpdateWritesDoesNotStopIt(t *testing.T) {
	t.Parallel()
	root := newProject(t, pinned, "a")
	write(t, root, ".gitignore", read(t, root, ".gitignore")+"kubernetes/notes.txt\n")
	git(t, root, "commit", "-qam", "ignore")
	write(t, root, "kubernetes/notes.txt", "mine\n")

	if _, err := runUpdate(t, root, update.Options{Releases: releases(pinned, "v0.0.3"), Apply: true}); err != nil {
		t.Fatal(err)
	}
}
