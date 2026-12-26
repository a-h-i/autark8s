// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"filippo.io/age"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/update"
)

// fakeVerifier verifies every artifact as fakeDigest(version), but the versions in refuse.
type fakeVerifier struct{ refuse map[string]string }

func (f fakeVerifier) Artifact(_, version string) (string, error) {
	if said, ok := f.refuse[version]; ok {
		return "", errors.New(said)
	}
	return fakeDigest(version), nil
}

// fakeDigest is the digest fakeVerifier gives the version.
func fakeDigest(version string) string {
	return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(version)))
}

func (fakeVerifier) CLI(string, func(string) error) error { return errors.New("no CLI in tests") }

func (fakeVerifier) Tools(string) error { return nil }

// run executes the autark8s command with args, with fakeVerifier, and returns what it printed.
func run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	if len(args) > 0 && args[0] == "init" {
		return runBuild(t, "v0.2.0", fakeVerifier{}, args...)
	}
	return runVerified(t, fakeVerifier{}, args...)
}

// runVerified executes the autark8s command with args and verify, and returns what it printed.
func runVerified(t *testing.T, verify release.Verifier, args ...string) (string, error) {
	t.Helper()
	return runBuild(t, "test", verify, args...)
}

// runBuild executes the autark8s command stamped as version, with verify, and returns what it printed.
func runBuild(t *testing.T, version string, verify release.Verifier, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	cmd := NewWith(version, func(string) release.Verifier { return verify })
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

// sopsStub stands in for sops where a test's subject is not encryption: it writes a stand-in for an encrypted file.
const sopsStub = "#!/bin/sh\ncat >/dev/null\n[ \"$3\" = encrypt ] && printf 'luks_passphrase: ENC[stub]\\n'\nexit 0\n"

// stubTool puts first on PATH a tool name that runs script.
func stubTool(t *testing.T, name, script string) {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestACommandFindsTheProjectFromAFolderInsideIt(t *testing.T) {
	stubTool(t, "sops", sopsStub)
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(root, "topology")
	if err := os.MkdirAll(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := run(t, "--project", inside, "host", "add", "host-1",
		"--address", "198.51.100.10", "--region", "fsn1.hetzner", "--cpus", "4", "--memory-mib", "65536")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "created topology/hosts/host-1.yaml\n") {
		t.Errorf("output %q does not name topology/hosts/host-1.yaml", out)
	}
	if _, err := os.Stat(filepath.Join(root, "topology", "hosts", "host-1.yaml")); err != nil {
		t.Error(err)
	}
}

// pathsUnderRoot fails for each path after "created " or "changed " that is not relative to root or not there.
func pathsUnderRoot(t *testing.T, root, out string) {
	t.Helper()
	for _, line := range strings.Split(out, "\n") {
		var path string
		switch {
		case strings.HasPrefix(line, "created "), strings.HasPrefix(line, "changed "):
			path = strings.TrimSuffix(strings.Fields(line)[1], ":")
		default:
			continue
		}
		path = strings.TrimSuffix(path, "/")
		if filepath.IsAbs(path) {
			t.Errorf("%q names an absolute path", line)
			continue
		}
		if _, err := os.Stat(filepath.Join(root, path)); err != nil {
			t.Errorf("%q names a path that is not under the project's root: %v", line, err)
		}
	}
}

func TestEveryCommandNamesFilesRelativeToTheProjectRoot(t *testing.T) {
	needTools(t)
	root := t.TempDir()
	out, err := run(t, "init", root)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "created autark8s.yaml\n") {
		t.Errorf("init's output %q does not name autark8s.yaml", out)
	}
	pathsUnderRoot(t, root, out)
	setRepo(t, root)
	if err := os.Remove(filepath.Join(root, "mise.toml")); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "--project", root, "admin", "add", "ada", "--age", testAgeRecipient(t)); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(root, "kubernetes")
	if _, err := run(t, "--project", inside, "host", "add", "host-1",
		"--address", "198.51.100.10", "--region", "fsn1.hetzner", "--cpus", "4", "--memory-mib", "65536"); err != nil {
		t.Fatal(err)
	}
	host := filepath.Join(root, "topology", "hosts", "host-1.yaml")
	if err := os.WriteFile(host, []byte("name: host-1\nstorage:\n  volume_groups:\n    vms: { on: a }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"host", "add", "host-2", "--address", "198.51.100.11", "--region", "fsn1.hetzner", "--cpus", "4", "--memory-mib", "65536"},
		clusterArgs("ci", "--modules", "oci://ghcr.io/a-h-i/autark8s/tofu?tag=v0.0.1", "--tag", "v0.0.1"),
		{"vswitch", "add", "ingress", "--cluster", "ci"},
		{"cluster", "component", "add", "ci", "app:zot"},
	} {
		out, err := run(t, append([]string{"--project", inside}, args...)...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if !strings.Contains(out, "created ") && !strings.Contains(out, "changed ") {
			t.Errorf("%v: output %q names no file", args, out)
		}
		pathsUnderRoot(t, root, out)
		if args[0] == "cluster" && args[1] == "add" && !strings.Contains(out, "\n    sops edit tofu/clusters/ci/backend.sops.yaml\n") {
			t.Errorf("%v: output %q does not name the skeleton from the project's root", args, out)
		}
		if args[1] == "component" && !strings.Contains(out, "\n  add     kubernetes/ci/apps/zot/zot-sync-credentials.sops.yaml: the Secret ") {
			t.Errorf("%v: output %q does not name the secret's file once, from the project's root", args, out)
		}
	}
}

// needTools skips a test that makes a cluster's secrets when sops or talosctl is missing.
func needTools(t *testing.T) {
	t.Helper()
	for _, tool := range []string{"sops", "talosctl"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " is not installed")
		}
	}
}

// testAgeRecipient is the recipient of a throwaway age key.
func testAgeRecipient(t *testing.T) string {
	t.Helper()
	id, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	return id.Recipient().String()
}

// setRepo gives the project at root the repository it syncs from.
func setRepo(t *testing.T, root string) {
	t.Helper()
	file := filepath.Join(root, "autark8s.yaml")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, file, string(raw)+"repo:\n  url: ssh://git@github.com/example-org/example-project\n")
}

func TestEveryCommandTheV020SnapshotWritesIntoAProjectExists(t *testing.T) {
	root := t.TempDir()
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("mise.toml", "[tasks.a]\nrun = \"autark8s admin check:ssh\"\n[tasks.b]\nrun = \"autark8s admin check:age\"\n")
	write("autark8s.yaml", "# `autark8s admin add:ssh` sets it; `autark8s admin add:age` sets it.\n# state: the S3-compatible bucket that holds every cluster's OpenTofu state; `autark8s state set` sets it.\n# `autark8s cluster add:age` sets it.\n")
	write("AGENTS.md", "$(autark8s-kubeconfig <cluster>) $(autark8s-talosconfig <cluster>) `autark8s-tofu <cluster> plan -out=<file>`\n")
	for _, step := range update.Registered()["v0.2.0"].Steps {
		if _, err := step.Apply(update.Env{Root: root}); err != nil {
			t.Fatal(err)
		}
	}
	var commands []string
	for _, name := range []string{"mise.toml", "autark8s.yaml", "AGENTS.md"} {
		raw, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile("autark8s ((?:admin|cluster|state) [a-z]+(?: --[a-z]+)?)").FindAllStringSubmatch(string(raw), -1) {
			commands = append(commands, m[1])
		}
	}
	if len(commands) != 9 {
		t.Fatalf("found %v, want nine commands", commands)
	}
	for _, c := range commands {
		args := strings.Fields(c)
		cmd, rest, err := NewWith("test", func(string) release.Verifier { return fakeVerifier{} }).Find(args)
		if err != nil || !cmd.Runnable() || len(rest) > 1 || (len(rest) == 1 && cmd.Flags().Lookup(strings.TrimPrefix(rest[0], "--")) == nil) {
			t.Errorf("%q is not a command: %v", c, err)
		}
	}
}

func TestAPathWithATildeNamesTheHomeFolderWhetherPromptedOrGivenOnAFlag(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	key := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl"
	if err := os.MkdirAll(filepath.Join(home, ".ssh"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".ssh", "id.pub"), []byte(key+" ada@laptop\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(home, "infra")
	if _, err := run(t, "init", "~/infra"); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "--project=~/infra", "admin", "add", "ada", "--ssh=~/.ssh/id.pub"); err != nil {
		t.Fatalf("flags: %v", err)
	}
	raw, _ := os.ReadFile(filepath.Join(root, "autark8s.yaml"))
	if !strings.Contains(string(raw), key) {
		t.Errorf("the key behind --ssh=~/... was not written:\n%s", raw)
	}

	other := filepath.Join(home, "other")
	if _, err := run(t, "init", other); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	cmd := NewWith("test", func(string) release.Verifier { return fakeVerifier{} })
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetIn(interact.AsTerminal(strings.NewReader("bob\n~/.ssh/id.pub\n\n")))
	cmd.SetArgs([]string{"--project", other, "admin", "add"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("prompt: %v\n%s", err, out.String())
	}
	raw, _ = os.ReadFile(filepath.Join(other, "autark8s.yaml"))
	if !strings.Contains(string(raw), key) {
		t.Errorf("the key behind the prompted ~/... was not written:\n%s\n%s", raw, out.String())
	}
}

// envOf is the environment of the project at root.
func envOf(t *testing.T, root string) tool.Env {
	t.Helper()
	env, err := tool.For(root)
	if err != nil {
		t.Fatal(err)
	}
	return env
}

func TestInitNextStepsNameCertificatesIssuers(t *testing.T) {
	out, err := run(t, "init", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "certificates.issuers.letsencrypt-dns01.acme.email") || strings.Contains(out, "dns.acme_email") {
		t.Errorf("unexpected init output:\n%s", out)
	}
}
