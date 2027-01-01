// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"errors"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
)

const (
	forge    = "ssh://git@git.example.com:2222/o/p"
	forgeKey = "[git.example.com]:2222 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIDxDCZpDPp5gmbsAMM37S8Kdlom46Wcbnw2LEOrDjgtZ"
	newKey   = "[git.example.com]:2222 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl"
)

// repoProject is a project, as init makes it, beside a Git host that answers with the key.
func repoProject(t *testing.T, key string) string {
	t.Helper()
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "mise.toml")); err != nil {
		t.Fatal(err)
	}
	hostAnswers(t, key)
	return root
}

func hostAnswers(t *testing.T, key string) {
	t.Helper()
	stubTool(t, "ssh-keyscan", "#!/bin/sh\necho '"+key+"'\n")
}

func projectFile(t *testing.T, root string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, "autark8s.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestRepoSetWritesOnlyOnceAgreedTo(t *testing.T) {
	root := repoProject(t, forgeKey)
	before := projectFile(t, root)
	for _, in := range []io.Reader{noTerminal(), interact.AsTerminal(strings.NewReader("n\n"))} {
		out, err := runIn(t, in, "--project", root, "repo", "set", forge)
		if err != nil || projectFile(t, root) != before {
			t.Fatalf("%v, wrote\n%s", err, projectFile(t, root))
		}
		contains(t, out, "[git.example.com]:2222", "ssh-ed25519 SHA256:", "would set repo.url to "+forge)
	}
	out, err := runIn(t, interact.AsTerminal(strings.NewReader(forge+"\ny\n")), "--project", root, "repo", "set")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out, "changed autark8s.yaml", "created kubernetes/settings/repo-vars.yaml")
	contains(t, projectFile(t, root), "repo:\n  url: "+forge+"\n  known_hosts:\n    - \""+forgeKey+"\"\n", "# dns.default.host: ")
	vars, err := os.ReadFile(filepath.Join(root, "kubernetes/settings/repo-vars.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	contains(t, string(vars), "REPO_SYNC_URL: "+forge)
	if out, err := run(t, "--project", root, "repo", "set", forge); err != nil || !strings.Contains(out, "already") {
		t.Errorf("a second set: %v, %s", err, out)
	}
}

func TestRepoSetKeepsSettingsItHasNoPlaceFor(t *testing.T) {
	root := repoProject(t, forgeKey)
	file := filepath.Join(root, "kubernetes/settings/repo-vars.yaml")
	const vars = "data:\n  REPO_SYNC_URL: x\n  MY_VAR: x\n  IMAGE_AUTOMATION_BRANCH: deploy\n"
	writeFile(t, file, vars)
	before := projectFile(t, root)
	_, err := run(t, "--project", root, "repo", "set", forge, "--apply")
	if err == nil || !strings.Contains(err.Error(), "would lose IMAGE_AUTOMATION_BRANCH, MY_VAR") {
		t.Errorf("got %v", err)
	}
	if raw, _ := os.ReadFile(file); string(raw) != vars || projectFile(t, root) != before {
		t.Errorf("changed the project:\n%s", raw)
	}
}

func TestRepoSetTakesTheGitRemoteWithoutAURL(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	root := repoProject(t, forgeKey)
	remote := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", root, "remote"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	remote("add", "origin", "https://git.example.com/o/p.git")
	before := projectFile(t, root)
	out, err := run(t, "--project", root, "repo", "set", "--apply")
	if err == nil || projectFile(t, root) != before {
		t.Fatalf("took an HTTPS remote: %v\n%s", err, out)
	}
	contains(t, out, "origin is over HTTPS")
	contains(t, err.Error(), "<url>")

	remote("set-url", "origin", forge)
	if out, err = run(t, "--project", root, "repo", "set", "--apply"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out, "taking "+forge+" from the git remote origin")
	contains(t, projectFile(t, root), "url: "+forge)
}

func TestRepoHostKeysShowsAndRenewsAChangedKey(t *testing.T) {
	root := repoProject(t, forgeKey)
	if out, err := run(t, "--project", root, "repo", "set", forge, "--apply"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := run(t, "--project", root, "repo", "host-keys", "--check"); err != nil {
		t.Fatalf("unchanged: %v\n%s", err, out)
	}
	hostAnswers(t, newKey)
	before := projectFile(t, root)
	out, err := run(t, "--project", root, "repo", "host-keys", "--check")
	if err == nil || projectFile(t, root) != before {
		t.Fatalf("a changed key passed the check: %v", err)
	}
	contains(t, out, "new keys of [git.example.com]:2222", "lines that go:")
	if out, err := run(t, "--project", root, "repo", "host-keys", "--apply"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := projectFile(t, root); !strings.Contains(got, newKey) || strings.Contains(got, forgeKey) {
		t.Errorf("wrote\n%s", got)
	}
}

func TestRepoHostKeysOfAHostWithNoKeyYetAreAllNew(t *testing.T) {
	root := repoProject(t, forgeKey+"\n"+newKey)
	writeFile(t, filepath.Join(root, "autark8s.yaml"), projectFile(t, root)+"repo:\n  url: "+forge+"\n")
	out, err := run(t, "--project", root, "repo", "host-keys", "--apply")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out, "new keys of [git.example.com]:2222", "ssh-ed25519 SHA256:dlY0CzUT8CwhJKqoG967xwmCzp8AYFbYtxvZ5w8178M\n", "ssh-ed25519 SHA256:+DiY3wvvV6TuJJhbpZisF/zLDA0zPMSvHdkr4UvCOqU\n")
	if shown := strings.Count(out, "ssh-ed25519 SHA256:"); shown != 2 {
		t.Errorf("shows %d keys, want both:\n%s", shown, out)
	}
	if strings.Contains(out, "lines that go") {
		t.Errorf("lists a line that was never there:\n%s", out)
	}
	contains(t, projectFile(t, root), forgeKey, newKey)
}

func TestRepoHostKeysOfARepositoryOverHTTPSAsksNoHost(t *testing.T) {
	root := repoProject(t, forgeKey)
	asked := filepath.Join(t.TempDir(), "asked")
	stubTool(t, "ssh-keyscan", "#!/bin/sh\ntouch "+asked+"\nexit 9\n")
	writeFile(t, filepath.Join(root, "autark8s.yaml"), projectFile(t, root)+"repo:\n  url: https://git.example.com/o/p\n")
	before := projectFile(t, root)
	out, err := run(t, "--project", root, "repo", "host-keys", "--apply")
	if err != nil || out != "https://git.example.com/o/p is read over HTTPS, which uses no SSH host key\n" || projectFile(t, root) != before {
		t.Errorf("%v, printed %q", err, out)
	}
	if _, err := os.Stat(asked); err == nil {
		t.Error("asked the host for its keys")
	}
}

func TestRepoSetRefusesBeforeTheFirstWrite(t *testing.T) {
	for name, c := range map[string]struct {
		before func(t *testing.T, root, vars string)
		says   string
	}{
		"the settings and repo-vars.yaml are one file": {func(t *testing.T, root, vars string) {
			if err := os.MkdirAll(filepath.Dir(vars), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.RemoveAll(vars); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(root, "autark8s.yaml"), vars); err != nil {
				t.Fatal(err)
			}
		}, "are the same file"},
		"the settings and repo-vars.yaml are one file by a hard link": {func(t *testing.T, root, vars string) {
			if err := errors.Join(os.MkdirAll(filepath.Dir(vars), 0o755), os.RemoveAll(vars), os.Link(filepath.Join(root, "autark8s.yaml"), vars)); err != nil {
				t.Fatal(err)
			}
		}, "are the same file"},
		"repo-vars.yaml can't be read": {func(t *testing.T, _, vars string) {
			writeFile(t, vars, "data: [\n")
		}, "repo-vars.yaml"},
	} {
		t.Run(name, func(t *testing.T) {
			root := repoProject(t, forgeKey)
			c.before(t, root, filepath.Join(root, "kubernetes/settings/repo-vars.yaml"))
			before := projectTree(t, root)
			out, err := run(t, "--project", root, "repo", "set", forge, "--apply")
			if err == nil || !strings.Contains(err.Error(), c.says) {
				t.Fatalf("got %v\n%s", err, out)
			}
			if after := projectTree(t, root); !maps.Equal(after, before) {
				t.Errorf("changed the project:\n%s", out)
			}
		})
	}
}

// extraLines is a project whose list holds the host's key and lines that are not.
func extraLines(t *testing.T) string {
	t.Helper()
	root := repoProject(t, forgeKey)
	_, key, _ := strings.Cut(newKey, " ")
	writeFile(t, filepath.Join(root, "autark8s.yaml"), projectFile(t, root)+"repo:\n  url: "+forge+"\n  known_hosts:\n"+
		"    # checked by Ada\n    - \""+forgeKey+"\" # the forge\n    - \"*.example.com "+key+"\" # all of them\n    - \"# a comment line\"\n    - nonsense\n")
	return root
}

const extraLinesShown = "lines that go:\n    *.example.com ssh-ed25519 SHA256:+DiY3wvvV6TuJJhbpZisF/zLDA0zPMSvHdkr4UvCOqU\n    \"# a comment line\"\n    \"nonsense\"\n"

func TestRepoCommandsListEveryLineThatGoesBeforeTheQuestion(t *testing.T) {
	for _, args := range [][]string{{"host-keys"}, {"set", forge}} {
		root := extraLines(t)
		before := projectFile(t, root)
		args = append([]string{"--project", root, "repo"}, args...)
		out, err := runIn(t, interact.AsTerminal(strings.NewReader("n\n")), args...)
		if err != nil || projectFile(t, root) != before {
			t.Fatalf("%v, wrote\n%s", err, projectFile(t, root))
		}
		shown, _, asked := strings.Cut(out, "write this to autark8s.yaml?")
		if !asked {
			t.Fatalf("no question in\n%s", out)
		}
		contains(t, shown, extraLinesShown)
		if out, err = run(t, append(args, "--apply")...); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		after := projectFile(t, root)
		if _, list, _ := strings.Cut(after, "known_hosts:\n"); list != "    # checked by Ada\n    - \""+forgeKey+"\" # the forge\n" {
			t.Errorf("the list is\n%s", list)
		}
		contains(t, after, "  # all of them\n  known_hosts:\n")
	}
}

func TestRepoHostKeysCheckFailsOnALineThatIsNotTheHostsKey(t *testing.T) {
	root := extraLines(t)
	before := projectFile(t, root)
	out, err := run(t, "--project", root, "repo", "host-keys", "--check")
	if err == nil || !strings.Contains(err.Error(), "repo.known_hosts is not exactly the host keys of [git.example.com]:2222") || projectFile(t, root) != before {
		t.Errorf("got %v, wrote\n%s", err, projectFile(t, root))
	}
	if out != extraLinesShown {
		t.Errorf("printed\n%s", out)
	}
}
