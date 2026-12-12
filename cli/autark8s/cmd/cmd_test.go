// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// run executes the autark8s command with args and returns what it printed.
func run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	cmd := New("test")
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

func TestACommandFindsTheProjectFromAFolderInsideIt(t *testing.T) {
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(root, "topology")
	if err := os.MkdirAll(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := run(t, "--project", inside, "add", "host", "host-1",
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
	root := t.TempDir()
	out, err := run(t, "init", root)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "created autark8s.yaml\n") {
		t.Errorf("init's output %q does not name autark8s.yaml", out)
	}
	pathsUnderRoot(t, root, out)
	inside := filepath.Join(root, "kubernetes")
	if _, err := run(t, "--project", inside, "add", "host", "host-1",
		"--address", "198.51.100.10", "--region", "fsn1.hetzner", "--cpus", "4", "--memory-mib", "65536"); err != nil {
		t.Fatal(err)
	}
	host := filepath.Join(root, "topology", "hosts", "host-1.yaml")
	if err := os.WriteFile(host, []byte("name: host-1\nstorage:\n  volume_groups:\n    vms: { on: a }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"add", "host", "host-2", "--address", "198.51.100.11", "--region", "fsn1.hetzner", "--cpus", "4", "--memory-mib", "65536"},
		{"add", "cluster:topology", "ci", "--host", "host-1", "--api-hostname", "k8s.ci.infra.example.com"},
		{"add", "vswitch", "ingress", "--cluster", "ci"},
		{"add", "cluster:talos", "ci"},
		{"state", "set", "--bucket", "state", "--region", "region-1", "--endpoint", "https://s3.example.com"},
		{"add", "cluster:tofu", "ci", "--modules", "oci://ghcr.io/a-h-i/autark8s/tofu?tag=v0.0.1"},
		{"add", "cluster:kubernetes", "ci", "--artifact", "oci://ghcr.io/a-h-i/autark8s/kubernetes", "--tag", "v0.0.1"},
		{"add", "component", "ci", "app:zot"},
	} {
		out, err := run(t, append([]string{"--project", inside}, args...)...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if !strings.Contains(out, "created ") && !strings.Contains(out, "changed ") {
			t.Errorf("%v: output %q names no file", args, out)
		}
		pathsUnderRoot(t, root, out)
		for _, line := range strings.Split(out, "\n") {
			if strings.HasPrefix(line, "  add     ") && !strings.HasPrefix(line, "  add     kubernetes/ci/") {
				t.Errorf("%v: %q does not name the secret's file from the project's root", args, line)
			}
		}
	}
}

func TestAddClusterKubernetesWarnsOnlyWhenItCannotVerifyTheArtifact(t *testing.T) {
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "--project", root, "add", "host", "host-1",
		"--address", "198.51.100.10", "--region", "fsn1.hetzner", "--cpus", "4", "--memory-mib", "65536"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "topology", "hosts", "host-1.yaml"), []byte("name: host-1\nstorage:\n  volume_groups:\n    vms: { on: a }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for cluster, c := range map[string]struct {
		artifact string
		warns    bool
	}{
		"ci":   {"oci://ghcr.io/a-h-i/autark8s/kubernetes", false},
		"prod": {"oci://registry.example.com/autark8s/kubernetes", true},
	} {
		if _, err := run(t, "--project", root, "add", "cluster:topology", cluster, "--host", "host-1", "--api-hostname", "k8s."+cluster+".example.com"); err != nil {
			t.Fatal(err)
		}
		out, err := run(t, "--project", root, "add", "cluster:kubernetes", cluster, "--artifact", c.artifact, "--tag", "v0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		if warns := strings.Contains(out, "warning:"); warns != c.warns {
			t.Errorf("%s: warns %v, want %v:\n%s", c.artifact, warns, c.warns, out)
		}
	}
}

func TestAddHostNeedsItsFourFacts(t *testing.T) {
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "--project", root, "add", "host", "host-1", "--address", "198.51.100.10"); err == nil {
		t.Error("accepted a host with no region, CPUs or memory")
	}
}

func TestAddHostTakesItsHardwareFromTheServerOrTheFlags(t *testing.T) {
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	for name, args := range map[string][]string{
		"neither --from nor --address": {"--region", "fsn1.hetzner"},
		"--from with --cpus":           {"--from", "198.51.100.10", "--region", "fsn1.hetzner", "--cpus", "4"},
		"--from with no region":        {"--from", "198.51.100.10"},
		"--from with a host name":      {"--from", "host.example.com", "--region", "fsn1.hetzner"},
	} {
		if _, err := run(t, append([]string{"--project", root, "add", "host", "host-1"}, args...)...); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if entries, _ := os.ReadDir(filepath.Join(root, "topology", "hosts")); len(entries) != 0 {
		t.Errorf("wrote %d host files", len(entries))
	}
}

func TestAddClusterTopologyTakesSeveralHosts(t *testing.T) {
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{"host-1", "host-2"} {
		path := filepath.Join(root, "topology", "hosts", host+".yaml")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("storage:\n  volume_groups:\n    vms: {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := run(t, "--project", root, "add", "cluster:topology", "ci",
		"--host", "host-1", "--host", "host-2", "--api-hostname", "k8s.ci.example.com"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(root, "topology", "clusters", "ci.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "hosts: [host-1, host-2]\n") {
		t.Errorf("both hosts are not listed:\n%s", raw)
	}
}

func TestAdminCheckSSHFailsOnAWrongKeyAndPassesOnceItIsGone(t *testing.T) {
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	key := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl"
	if _, err := run(t, "--project", root, "admin", "add:ssh", "ada", key); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "autark8s.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(raw), key, key+" ada@laptop", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := run(t, "--project", root, "admin", "check:ssh"); err == nil || !strings.Contains(out, "ada:") {
		t.Errorf("a key with a comment passed: %q, %v", out, err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := run(t, "--project", root, "admin", "check:ssh"); err != nil {
		t.Errorf("a valid key failed: %q, %v", out, err)
	}
}

func TestAdminCheckAgeFailsOnAWrongKeyAndPassesOnceItIsGone(t *testing.T) {
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	key := "age1ql3z7hjy54pw3hyww5ayyfg7zqgvc7w3j2elw8zmrj2kg5sfn9aqmcac8p"
	if _, err := run(t, "--project", root, "admin", "add:age", "ada", key); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "autark8s.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	typo := strings.Replace(key, "ql3z", "ql3x", 1)
	if err := os.WriteFile(path, []byte(strings.Replace(string(raw), key, typo, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := run(t, "--project", root, "admin", "check:age"); err == nil || !strings.Contains(out, "ada:") {
		t.Errorf("a key with a typo passed: %q, %v", out, err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := run(t, "--project", root, "admin", "check:age"); err != nil {
		t.Errorf("a valid key failed: %q, %v", out, err)
	}
}

func TestSOPSRenderTellsToReEncryptOnlyWhenRecipientsChange(t *testing.T) {
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	key := "age1ql3z7hjy54pw3hyww5ayyfg7zqgvc7w3j2elw8zmrj2kg5sfn9aqmcac8p"
	out, err := run(t, "--project", root, "admin", "add:age", "ada", key)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "sops updatekeys") {
		t.Errorf("a new recipient, and no word about re-encrypting: %q", out)
	}
	byHand := "creation_rules:\n  - path_regex: (talos|tofu|ansible|accounts)/.*\\.sops\\.ya?ml$\n    age: " + key + "\n"
	if err := os.WriteFile(filepath.Join(root, ".sops.yaml"), []byte(byHand), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err = run(t, "--project", root, "sops", "render")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "sops updatekeys") || !strings.Contains(out, "every path keeps its recipients") {
		t.Errorf("the same recipients written by hand: %q", out)
	}
}

func TestAdminRemoveRewritesTheSOPSConfigWithoutTheAdmin(t *testing.T) {
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	keep, gone := "age1ql3z7hjy54pw3hyww5ayyfg7zqgvc7w3j2elw8zmrj2kg5sfn9aqmcac8p", "age1q6p36q69rash3ay9dm5gukxpzfdwwq9y7dwkl0e8eez2qq40kd5scwkn92"
	for name, key := range map[string]string{"ada": keep, "bob": gone} {
		if _, err := run(t, "--project", root, "admin", "add:age", name, key); err != nil {
			t.Fatal(err)
		}
	}
	out, err := run(t, "--project", root, "admin", "remove", "bob")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "sops updatekeys") || !strings.Contains(out, "then: replace every secret's value") {
		t.Errorf("no word about re-encrypting and replacing: %q", out)
	}
	if raw, _ := os.ReadFile(filepath.Join(root, ".sops.yaml")); strings.Contains(string(raw), gone) || !strings.Contains(string(raw), keep) {
		t.Errorf("the SOPS config:\n%s", raw)
	}
}

// generate runs autark8s generate on the project at root with in as its input.
func generate(t *testing.T, root string, in io.Reader, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	cmd := New("0.1.0")
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetIn(in)
	cmd.SetArgs(append([]string{"--project", root, "generate"}, args...))
	err := cmd.Execute()
	return out.String(), err
}

func TestGenerateReplacesAFileOnlyOnAYes(t *testing.T) {
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	pipe := func() io.Reader {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintln(w, "y")
		w.Close()
		t.Cleanup(func() { r.Close() })
		return r
	}
	agents := filepath.Join(root, "AGENTS.md")
	for _, c := range []struct {
		name    string
		in      io.Reader
		args    []string
		replace bool
	}{
		{"no", strings.NewReader("n\n"), nil, false},
		{"no answer", strings.NewReader(""), nil, false},
		{"yes", strings.NewReader("y\n"), nil, true},
		{"--yes", strings.NewReader(""), []string{"-y"}, true},
		{"no terminal", pipe(), nil, false},
	} {
		if err := os.WriteFile(agents, []byte("mine\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := generate(t, root, c.in, append([]string{"AGENTS.md"}, c.args...)...); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got, _ := os.ReadFile(agents); (string(got) != "mine\n") != c.replace {
			t.Errorf("%s: replaced is %v, want %v", c.name, !c.replace, c.replace)
		}
	}
}
