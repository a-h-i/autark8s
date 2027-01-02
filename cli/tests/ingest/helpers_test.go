// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package ingest tests cluster signals and the ingest, through the autark8s command.
package ingest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"filippo.io/age"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd"
	"github.com/a-h-i/autark8s/cli/internal/dns/dnstest"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

// A parallel test can't set the environment, so every test shares one. A test that needs another sets it and stays serial.
func TestMain(m *testing.M) {
	dnstest.Serve()
	dir, err := shareEnvironment()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	code := tooltest.Run(m)
	os.RemoveAll(dir)
	os.Exit(code)
}

// shareEnvironment sets the environment of every test, and returns the folder that holds what it names.
func shareEnvironment() (string, error) {
	dir, err := os.MkdirTemp("", "autark8s-ingest.")
	if err != nil {
		return "", err
	}
	cliFolder = filepath.Join(dir, "cli")
	bin, runtimeFolder := filepath.Join(dir, "bin"), filepath.Join(dir, "runtime")
	for _, folder := range []string{cliFolder, bin, runtimeFolder} {
		if err := os.Mkdir(folder, 0o700); err != nil {
			return dir, err
		}
	}
	// No test here reaches a cluster or its state, and OpenTofu has nothing to change.
	stubs := maps.Clone(tooltest.RuntimeDirStubs)
	stubs["tofu"] = "#!/bin/sh\nexit 0\n"
	for name, script := range stubs {
		// Nothing starts a process yet, so no child can hold the script open.
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			return dir, err
		}
	}
	key, err := age.GenerateX25519Identity()
	if err != nil {
		return dir, err
	}
	repo, err := filepath.Abs("../../..")
	if err != nil {
		return dir, err
	}
	env := map[string]string{
		"PATH":                      strings.Join([]string{bin, cliFolder, os.Getenv("PATH")}, string(os.PathListSeparator)),
		"SOPS_AGE_KEY":              key.String(),
		"AUTARK8S_PLATFORM":         filepath.Join(repo, "kubernetes"),
		"XDG_RUNTIME_DIR":           runtimeFolder,
		"ANSIBLE_INVENTORY":         "",
		"ANSIBLE_INVENTORY_ENABLED": "",
	}
	if os.Getenv("KUBECONFORM_CACHE") == "" {
		env["KUBECONFORM_CACHE"] = filepath.Join(repo, ".cache", "kubeconform")
	}
	for name, value := range env {
		if err := os.Setenv(name, value); err != nil {
			return dir, err
		}
	}
	return dir, nil
}

// cliFolder is where builtCLI builds, on every test's PATH.
var cliFolder string

// buildCLI builds the CLI from this source, once: linking it takes seconds.
var buildCLI = sync.OnceValues(func() (string, error) {
	cli := filepath.Join(cliFolder, "autark8s")
	if out, err := exec.Command("go", "build", "-buildvcs=false", "-o", cli, "../../autark8s").CombinedOutput(); err != nil {
		return "", fmt.Errorf("build the CLI: %w\n%s", err, out)
	}
	return cli, nil
})

// builtCLI is the path of the CLI built from this source.
func builtCLI(t *testing.T) string {
	t.Helper()
	cli, err := buildCLI()
	if err != nil {
		t.Fatal(err)
	}
	return cli
}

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
	return runBuild(t, "test", fakeVerifier{}, args...)
}

// runBuild executes the autark8s command stamped as version, with verify, and returns what it printed.
func runBuild(t *testing.T, version string, verify release.Verifier, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	command := cmd.NewWith(version, func(string) release.Verifier { return verify })
	command.SetOut(&out)
	command.SetErr(&out)
	command.SetArgs(args)
	err := command.Execute()
	return out.String(), err
}

// runIn executes the autark8s command with args on input, and returns what it printed.
func runIn(t *testing.T, in io.Reader, args ...string) (string, error) {
	t.Helper()
	return runContext(t.Context(), in, args...)
}

func runContext(ctx context.Context, in io.Reader, args ...string) (string, error) {
	var out bytes.Buffer
	command := cmd.NewWith("test", func(string) release.Verifier { return fakeVerifier{} })
	command.SetOut(&out)
	command.SetErr(&out)
	command.SetIn(in)
	command.SetArgs(args)
	err := command.ExecuteContext(ctx)
	return out.String(), err
}

func noTerminal() io.Reader { return strings.NewReader("") }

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

const hostsPasswordFile = "ansible/inventory/group_vars/hosts.sops.yaml"

// stubTool puts first on PATH a tool name that runs script.
func stubTool(t *testing.T, name, script string) {
	t.Helper()
	bin := t.TempDir()
	tooltest.WriteProgram(t, filepath.Join(bin, name), script)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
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

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// projectTree lists every file and folder under root, with each file's content.
func projectTree(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			files[path] = "folder"
			return nil
		}
		raw, err := os.ReadFile(path)
		files[path] = string(raw)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// clusterArgs are cluster add's arguments for the cluster name on host-1 with a state bucket, then extra.
func clusterArgs(name string, extra ...string) []string {
	return append([]string{"cluster", "add", name, "--host", "host-1", "--api-hostname", "k8s." + name + ".infra.example.com",
		"--state-s3-bucket", "state", "--state-s3-endpoint", "https://s3.example.com", "--state-s3-region", "region-1", "--apply"}, extra...)
}
