// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package ansible

import (
	"bytes"
	"context"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fakeAnsible records playbook arguments, environment and inventory entries.
func fakeAnsible(t *testing.T) (root, records string) {
	t.Helper()
	tools := t.TempDir()
	records = t.TempDir()
	root = t.TempDir()
	write(t, filepath.Join(root, "autark8s.yaml"), "", 0600)
	for _, name := range []string{"a", "b"} {
		write(t, filepath.Join(root, "topology/hosts", name+".yaml"), "name: "+name+"\n"+hostFields, 0600)
	}
	write(t, filepath.Join(tools, "bin", "ansible-playbook"), "#!/bin/sh\nprintf '%s\\n' \"$@\" >"+records+"/args\nenv >"+records+
		"/env\nfor f in \"$ANSIBLE_INVENTORY\"/*; do printf '%s -> %s\\n' \"${f##*/}\" \"$(readlink \"$f\")\"; done >"+records+"/inventory\n", 0o755)
	t.Setenv("PATH", filepath.Join(tools, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, v := range []string{"ANSIBLE_INVENTORY", "ANSIBLE_INVENTORY_ENABLED", "ANSIBLE_INVENTORY_ANY_UNPARSED_IS_FAILED", "ANSIBLE_COLLECTIONS_PATH", "ANSIBLE_VARS_ENABLED", "ANSIBLE_REMOTE_USER", "ANSIBLE_PIPELINING", "ANSIBLE_CONFIG"} {
		t.Setenv(v, "")
		os.Unsetenv(v)
	}
	return root, records
}

func write(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}

func lines(t *testing.T, path string) []string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
}

func TestRunLimitsThePlaybookToTheHostsAndPassesTheRestOn(t *testing.T) {
	root, records := fakeAnsible(t)
	for _, c := range []struct {
		play Play
		want []string
	}{
		{Play{Playbook: "host", Hosts: []string{"a", "b"}, Check: true, Args: []string{"--diff"}}, []string{"autark8s.host.host", "--limit", "a,b", "--check", "--diff"}},
		{Play{Playbook: "install", Hosts: []string{"a"}, Yes: true}, []string{"autark8s.host.install", "--limit", "a", "-e", `{"autark8s_yes": true}`}},
	} {
		if err := Run(context.Background(), envOf(t, root), c.play, &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
			t.Fatal(err)
		}
		if got := lines(t, filepath.Join(records, "args")); !slices.Equal(got, c.want) {
			t.Errorf("arguments %q, want %q", got, c.want)
		}
	}
}

func TestRunSetsAnsiblesSettingsTheEnvironmentLeavesUnset(t *testing.T) {
	root, records := fakeAnsible(t)
	write(t, filepath.Join(root, "ansible", "ansible.cfg"), "[defaults]\n", 0o644)
	t.Setenv("ANSIBLE_REMOTE_USER", "admin")
	if err := Run(context.Background(), envOf(t, root), Play{Playbook: "host", Hosts: []string{"a"}}, &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	env := lines(t, filepath.Join(records, "env"))
	for _, want := range []string{
		"ANSIBLE_REMOTE_USER=admin",
		"ANSIBLE_INVENTORY_ENABLED=yaml",
		"ANSIBLE_INVENTORY_ANY_UNPARSED_IS_FAILED=True",
		"ANSIBLE_COLLECTIONS_PATH=" + root + "/ansible:" + root + "/ansible/collections",
		"ANSIBLE_VARS_ENABLED=host_group_vars,community.sops.sops",
		"ANSIBLE_PIPELINING=True",
		"ANSIBLE_CONFIG=" + root + "/ansible/ansible.cfg",
		"AUTARK8S_PROJECT=" + root,
	} {
		if !slices.Contains(env, want) {
			t.Errorf("no %s in the environment", want)
		}
	}
}

func TestStaticInventoryIsBesideTheProjectsVars(t *testing.T) {
	root, records := fakeAnsible(t)
	write(t, filepath.Join(root, "ansible", "inventory", "host_vars", "a.sops.yaml"), "x: y\n", 0o644)
	if err := Run(context.Background(), envOf(t, root), Play{Playbook: "host", Hosts: []string{"a"}}, &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	got := lines(t, filepath.Join(records, "inventory"))
	slices.Sort(got)
	if len(got) != 2 || !strings.HasPrefix(got[0], "host_vars -> "+root+"/ansible/inventory/host_vars") || got[1] != "hosts.yaml -> " {
		t.Errorf("inventory folder %q", got)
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

func TestCancellationCleansUpBeforeVariableWrites(t *testing.T) {
	root, records := fakeAnsible(t)
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := Run(ctx, envOf(t, root), Play{Hosts: []string{"a"}, BeforeRun: func() error { t.Fatal("wrote variables"); return nil }}, nil, nil)
	if err != context.Canceled {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(temp); err != nil || len(entries) != 0 {
		t.Errorf("inventory remains %v %v", entries, err)
	}
	if _, err := os.Stat(filepath.Join(records, "args")); !os.IsNotExist(err) {
		t.Error("playbook ran")
	}
}

func TestVariablesWrittenBeforeTheRunReachThePlay(t *testing.T) {
	root, records := fakeAnsible(t)
	err := Run(t.Context(), envOf(t, root), Play{Playbook: "host", Hosts: []string{"a"}, BeforeRun: func() error {
		write(t, filepath.Join(root, "ansible", "inventory", "group_vars", "hosts.sops.yaml"), "x: y\n", 0o644)
		return nil
	}}, &bytes.Buffer{}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if got := lines(t, filepath.Join(records, "inventory")); len(got) != 2 || !strings.HasPrefix(got[0], "group_vars -> "+root) {
		t.Errorf("the inventory has %q, want the new group_vars beside hosts.yaml", got)
	}
}
