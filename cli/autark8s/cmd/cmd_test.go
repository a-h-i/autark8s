// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"bytes"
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
	want := filepath.Join(root, "topology", "hosts", "host-1.yaml")
	if !strings.Contains(out, want) {
		t.Errorf("output %q does not name %s", out, want)
	}
	if _, err := os.Stat(want); err != nil {
		t.Error(err)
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
