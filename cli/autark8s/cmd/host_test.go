// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/update"
)

// hostProject is a project with the hosts' files, and on PATH an autark8s-tools tree whose ansible-playbook
// records each run's arguments, one run per line; it returns the root and the record.
func hostProject(t *testing.T, hosts ...string) (root, runs string) {
	t.Helper()
	root = t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	for _, h := range hosts {
		writeFile(t, filepath.Join(root, "topology", "hosts", h+".yaml"), "name: "+h+"\naddress: 192.0.2.1\n")
	}
	tools := t.TempDir()
	runs = filepath.Join(t.TempDir(), "runs")
	writeFile(t, filepath.Join(tools, "lib", "inventory"), "#!/bin/sh\necho '{}'\n")
	writeFile(t, filepath.Join(tools, "bin", "ansible-playbook"), "#!/bin/sh\necho \"$*\" >>"+runs+"\necho ran\n")
	for _, f := range []string{"lib/inventory", "bin/ansible-playbook"} {
		if err := os.Chmod(filepath.Join(tools, f), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", filepath.Join(tools, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	stubTool(t, "sops", sopsStub)
	return root, runs
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// runIn executes the autark8s command with args on input, and returns what it printed.
func runIn(t *testing.T, in io.Reader, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	cmd := NewWith("test", func(string) update.Verifier { return fakeVerifier{} })
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetIn(in)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

// playbookRuns are the runs of ansible-playbook recorded, each its arguments.
func playbookRuns(t *testing.T, runs string) []string {
	t.Helper()
	raw, err := os.ReadFile(runs)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
}

// passphraseFile writes the host's secrets file with an encrypted passphrase, text telling one from another, and
// returns its path relative to root.
func passphraseFile(t *testing.T, root, host, text string) string {
	t.Helper()
	rel := "ansible/inventory/host_vars/" + host + ".sops.yaml"
	writeFile(t, filepath.Join(root, rel), "luks_passphrase: ENC["+text+"]\n")
	return rel
}

// gitIn runs git in the project at root, as a person with no settings of their own.
func gitIn(t *testing.T, root string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", root, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func commitFiles(t *testing.T, root string, files ...string) {
	t.Helper()
	gitIn(t, root, append([]string{"add", "--"}, files...)...)
	gitIn(t, root, "commit", "--quiet", "-m", "x")
}

func noTerminal() io.Reader { return strings.NewReader("") }

func TestHostConfigureIsADryRunOfEveryHostWithoutApply(t *testing.T) {
	root, runs := hostProject(t, "a", "b")
	out, err := runIn(t, noTerminal(), "--project", root, "host", "configure", "a", "b")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"autark8s.host.host --limit a,b --check"}
	if got := playbookRuns(t, runs); !slices.Equal(got, want) {
		t.Errorf("runs %q, want %q", got, want)
	}
	if !strings.Contains(out, "dry run: nothing changed; pass --apply to make the change") {
		t.Errorf("output %q", out)
	}
}

func TestHostUpdateAppliesOnAYesInATerminalAndOnApplyOutsideOne(t *testing.T) {
	for _, c := range []struct {
		name string
		in   io.Reader
		args []string
		want []string
	}{
		{"yes", interact.AsTerminal(strings.NewReader("y\n")), nil, []string{"autark8s.host.update --limit a --check", "autark8s.host.update --limit a"}},
		{"no", interact.AsTerminal(strings.NewReader("n\n")), nil, []string{"autark8s.host.update --limit a --check"}},
		{"apply in a terminal", interact.AsTerminal(strings.NewReader("")), []string{"--apply"}, []string{"autark8s.host.update --limit a"}},
		{"apply outside one", noTerminal(), []string{"--apply"}, []string{"autark8s.host.update --limit a"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			root, runs := hostProject(t, "a")
			if _, err := runIn(t, c.in, append([]string{"--project", root, "host", "update", "a"}, c.args...)...); err != nil {
				t.Fatal(err)
			}
			if got := playbookRuns(t, runs); !slices.Equal(got, c.want) {
				t.Errorf("runs %q, want %q", got, c.want)
			}
		})
	}
}

func TestHostInstallMakesThePassphrasesOnlyWhenApplied(t *testing.T) {
	root, runs := hostProject(t, "a", "b")
	out, err := runIn(t, noTerminal(), "--project", root, "host", "install", "a", "b")
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range []string{"a", "b"} {
		if !strings.Contains(out, "would create ansible/inventory/host_vars/"+h+".sops.yaml") {
			t.Errorf("the dry run does not name %s's passphrase: %q", h, out)
		}
		if _, err := os.Stat(filepath.Join(root, "ansible", "inventory", "host_vars", h+".sops.yaml")); err == nil {
			t.Errorf("the dry run wrote %s's passphrase", h)
		}
	}
	out, err = runIn(t, noTerminal(), "--project", root, "host", "install", "a", "b", "--apply", "--", "-e", "x=1")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{`autark8s.host.install --limit a,b --check -e {"install_passphrase_planned":["a","b"]}`, `autark8s.host.install --limit a,b -e {"autark8s_yes": true} -e x=1`}
	if got := playbookRuns(t, runs); !slices.Equal(got, want) {
		t.Errorf("runs %q, want %q", got, want)
	}
	for _, h := range []string{"a", "b"} {
		if !strings.Contains(out, "created ansible/inventory/host_vars/"+h+".sops.yaml\n") {
			t.Errorf("no passphrase made for %s: %q", h, out)
		}
	}
}

func TestHostInstallReplacesAPassphraseOnlyWhenAppliedAndSaysToCommitIt(t *testing.T) {
	root, runs := hostProject(t, "a")
	commitFiles(t, root, passphraseFile(t, root, "a", "old"))
	sops := filepath.Join(t.TempDir(), "sops")
	stubTool(t, "sops", "#!/bin/sh\necho \"$*\" >>"+sops+"\ncat >/dev/null\n")

	out, err := runIn(t, noTerminal(), "--project", root, "host", "install", "a")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "would replace the passphrase of a in ansible/inventory/host_vars/a.sops.yaml") {
		t.Errorf("the dry run does not name the replacement: %q", out)
	}
	if _, err := os.Stat(sops); err == nil {
		t.Error("the dry run ran sops")
	}

	out, err = runIn(t, noTerminal(), "--project", root, "host", "install", "a", "--apply")
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(sops); !strings.Contains(string(raw), "set --value-stdin ansible/inventory/host_vars/a.sops.yaml [\"luks_passphrase\"]") {
		t.Errorf("the passphrase was not replaced: sops ran %q", raw)
	}
	if !strings.Contains(out, "commit ansible/inventory/host_vars/a.sops.yaml") {
		t.Errorf("no word to commit the file: %q", out)
	}
	if got := playbookRuns(t, runs); len(got) != 2 {
		t.Errorf("runs %q", got)
	}
}

func TestHostInstallRefusesToReplaceAPassphraseThatIsNotCommitted(t *testing.T) {
	root, runs := hostProject(t, "committed", "changed", "staged", "untracked", "ignored", "none")
	commitFiles(t, root, passphraseFile(t, root, "committed", "old"), passphraseFile(t, root, "changed", "old"), passphraseFile(t, root, "staged", "old"))
	passphraseFile(t, root, "changed", "new")
	gitIn(t, root, "add", passphraseFile(t, root, "staged", "new"))
	passphraseFile(t, root, "untracked", "new")
	writeFile(t, filepath.Join(root, ".git", "info", "exclude"), passphraseFile(t, root, "ignored", "new")+"\n")
	sops := filepath.Join(t.TempDir(), "sops")
	stubTool(t, "sops", "#!/bin/sh\necho \"$*\" >>"+sops+"\ncat >/dev/null\n")
	refused := func(t *testing.T, text string) {
		t.Helper()
		for _, h := range []string{"changed", "staged", "untracked", "ignored"} {
			if !strings.Contains(text, "ansible/inventory/host_vars/"+h+".sops.yaml") {
				t.Errorf("%s's file is not named: %s", h, text)
			}
		}
		for _, h := range []string{"committed", "none"} {
			if strings.Contains(text, h+".sops.yaml") {
				t.Errorf("%s's file is named: %s", h, text)
			}
		}
		if !strings.Contains(text, "commit ") || !strings.Contains(text, "install again") {
			t.Errorf("the next step is missing: %s", text)
		}
		if _, err := os.Stat(sops); err == nil {
			t.Error("a passphrase was written")
		}
	}
	install := []string{"--project", root, "host", "install", "committed", "none", "changed", "staged", "untracked", "ignored"}

	_, err := runIn(t, noTerminal(), append(install, "--apply")...)
	if err == nil {
		t.Fatal("the install was not refused")
	}
	refused(t, err.Error())
	if got := playbookRuns(t, runs); got != nil {
		t.Errorf("ran %q", got)
	}

	out, err := runIn(t, interact.AsTerminal(strings.NewReader("y\n")), install...)
	if err == nil {
		t.Fatal("the dry run did not report the refusal")
	}
	refused(t, err.Error())
	if strings.Contains(out, "[y/N]") {
		t.Errorf("asked for an install it refuses: %q", out)
	}
	if got := playbookRuns(t, runs); len(got) != 1 || !strings.Contains(got[0], "--check") {
		t.Errorf("runs %q, want the one dry run", got)
	}

	stubTool(t, "ansible-playbook", "#!/bin/sh\nexit 2\n")
	out, err = runIn(t, noTerminal(), install...)
	if err == nil {
		t.Fatal("a failed dry run succeeded")
	}
	if !strings.Contains(out, "install again") {
		t.Errorf("a failed dry run hides the refusal: %q", out)
	}
}

func TestHostInstallReplacesNoPassphraseWhenGitCantSayItIsCommitted(t *testing.T) {
	for _, c := range []struct {
		name   string
		broken func(t *testing.T, root string)
		want   string
	}{
		{"no repository", func(t *testing.T, root string) {
			if err := os.RemoveAll(filepath.Join(root, ".git")); err != nil {
				t.Fatal(err)
			}
		}, "not a git repository"},
		{"no git", func(t *testing.T, _ string) { t.Setenv("PATH", t.TempDir()) }, `"git": executable file not found`},
	} {
		t.Run(c.name, func(t *testing.T) {
			root, runs := hostProject(t, "a", "b", "c")
			rel, other := passphraseFile(t, root, "a", "old"), passphraseFile(t, root, "c", "old")
			commitFiles(t, root, rel, other)
			path := os.Getenv("PATH")
			c.broken(t, root)
			_, err := runIn(t, noTerminal(), "--project", root, "host", "install", "a", "b", "c", "--apply")
			if err == nil || !strings.Contains(err.Error(), rel+" "+other) || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v", err)
			}
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				t.Error("the error is git's exit, which main ends on without a message")
			}
			if got := playbookRuns(t, runs); got != nil {
				t.Errorf("ran %q", got)
			}
			t.Setenv("PATH", path)
			if _, err := runIn(t, noTerminal(), "--project", root, "host", "install", "b", "--apply"); err != nil {
				t.Errorf("a host with no passphrase was refused: %v", err)
			}
		})
	}
}

func TestAFailedHostInstallSaysToCommitAndIsRetriedOnceCommitted(t *testing.T) {
	root, runs := hostProject(t, "a")
	path := os.Getenv("PATH")
	stubTool(t, "ansible-playbook", "#!/bin/sh\nexit 2\n")
	install := []string{"--project", root, "host", "install", "a", "--apply"}
	out, err := runIn(t, noTerminal(), install...)
	if err == nil {
		t.Fatal("the install did not fail")
	}
	rel := "ansible/inventory/host_vars/a.sops.yaml"
	if !strings.Contains(out, "\ncommit "+rel) {
		t.Errorf("no word to commit the file: %q", out)
	}

	t.Setenv("PATH", path)
	if _, err := runIn(t, noTerminal(), install...); err == nil || !strings.Contains(err.Error(), "commit "+rel) {
		t.Errorf("the retry before the commit: %v", err)
	}
	if got := playbookRuns(t, runs); got != nil {
		t.Errorf("ran %q", got)
	}
	commitFiles(t, root, rel)
	if _, err := runIn(t, noTerminal(), install...); err != nil {
		t.Errorf("the retry after the commit: %v", err)
	}
}

func TestAPassphraseThatCantBeWrittenLeavesTheWordToCommitTheOthers(t *testing.T) {
	root, runs := hostProject(t, "a", "b")
	commitFiles(t, root, passphraseFile(t, root, "a", "old"), passphraseFile(t, root, "b", "old"))
	stubTool(t, "sops", "#!/bin/sh\ncat >/dev/null\ncase \"$*\" in *b.sops.yaml*) exit 1 ;; esac\n")
	out, err := runIn(t, noTerminal(), "--project", root, "host", "install", "a", "b", "--apply")
	if err == nil {
		t.Fatal("the install did not fail")
	}
	if !strings.Contains(out, "\ncommit ansible/inventory/host_vars/a.sops.yaml") || strings.Contains(out, "commit ansible/inventory/host_vars/b.sops.yaml") {
		t.Errorf("output %q", out)
	}
	if got := playbookRuns(t, runs); got != nil {
		t.Errorf("ran %q", got)
	}
}

func TestHostInstallInATerminalAsksForAHostWhosePassphraseItWouldMake(t *testing.T) {
	root, runs := hostProject(t, "a")
	tools := t.TempDir()
	// The guard of an encrypted root: a dry run refuses a host with no passphrase unless one is planned for it.
	writeFile(t, filepath.Join(tools, "ansible-playbook"), "#!/bin/sh\necho \"$*\" >>"+runs+"\n"+
		`case "$*" in *--check*) case "$*" in *'"install_passphrase_planned":["a"]'*) ;; *) exit 2 ;; esac ;; esac`+"\n")
	if err := os.Chmod(filepath.Join(tools, "ansible-playbook"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", tools+string(os.PathListSeparator)+os.Getenv("PATH"))
	secret := filepath.Join(root, "ansible", "inventory", "host_vars", "a.sops.yaml")

	out, err := runIn(t, interact.AsTerminal(strings.NewReader("n\n")), "--project", root, "host", "install", "a")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "would create ansible/inventory/host_vars/a.sops.yaml") || !strings.Contains(out, "[y/N]") {
		t.Errorf("no dry run and question: %q", out)
	}
	if _, err := os.Stat(secret); err == nil {
		t.Error("the passphrase was written before the yes")
	}

	if _, err := runIn(t, interact.AsTerminal(strings.NewReader("y\n")), "--project", root, "host", "install", "a"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(secret); err != nil {
		t.Errorf("no passphrase after the yes: %v", err)
	}
	dry := `autark8s.host.install --limit a --check -e {"install_passphrase_planned":["a"]}`
	want := []string{dry, dry, `autark8s.host.install --limit a -e {"autark8s_yes": true}`}
	if got := playbookRuns(t, runs); !slices.Equal(got, want) {
		t.Errorf("runs %q, want %q", got, want)
	}
}

func TestAHostVerbRefusesAHostWithoutAFile(t *testing.T) {
	root, runs := hostProject(t, "a")
	_, err := runIn(t, noTerminal(), "--project", root, "host", "update", "a", "c")
	if err == nil || !strings.Contains(err.Error(), "topology/hosts/c.yaml") {
		t.Errorf("got %v", err)
	}
	if _, err := runIn(t, noTerminal(), "--project", root, "host", "update"); err == nil || !strings.Contains(err.Error(), "<host>") {
		t.Errorf("no host given: %v", err)
	}
	if got := playbookRuns(t, runs); got != nil {
		t.Errorf("ran %q", got)
	}
}

func TestAFailedDryRunStopsBeforeAsking(t *testing.T) {
	root, runs := hostProject(t, "a")
	tools := t.TempDir()
	writeFile(t, filepath.Join(tools, "ansible-playbook"), "#!/bin/sh\necho \"$*\" >>"+runs+"\nexit 2\n")
	if err := os.Chmod(filepath.Join(tools, "ansible-playbook"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", tools+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, err := runIn(t, interact.AsTerminal(strings.NewReader("y\n")), "--project", root, "host", "install", "a")
	if err == nil {
		t.Fatal("a failed dry run succeeded")
	}
	if got := playbookRuns(t, runs); len(got) != 1 {
		t.Errorf("runs %q", got)
	}
	if strings.Contains(out, "[y/N]") {
		t.Errorf("asked after a failed dry run: %q", out)
	}
}

// The real ansible-playbook, with the repository's inventory and host collection, against a project whose host file
// the inventory can't read.
func TestABrokenInventoryFailsTheCommand(t *testing.T) {
	for _, tool := range []string{"ansible-playbook", "yq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " is not installed")
		}
	}
	repo, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "topology", "hosts", "a.yaml"), "name: a\naddress: [192.0.2.1\n")
	t.Setenv("PATH", filepath.Join(repo, "autark8s-tools", "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("ANSIBLE_COLLECTIONS_PATH", filepath.Join(repo, "ansible")+":"+filepath.Join(repo, "ansible", "collections"))
	t.Setenv("ANSIBLE_NOCOLOR", "1")
	out, err := runIn(t, noTerminal(), "--project", root, "host", "update", "a")
	if err == nil {
		t.Fatalf("the command succeeded:\n%s", out)
	}
	if !strings.Contains(out, "inventory") {
		t.Errorf("output does not name the inventory:\n%s", out)
	}
}
