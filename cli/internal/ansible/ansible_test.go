// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package ansible

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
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
	tooltest.WriteProgram(t, filepath.Join(tools, "bin", "ansible-playbook"), "#!/bin/sh\nprintf '%s\\n' \"$@\" >"+records+"/args\nenv >"+records+
		"/env\nfor f in \"$ANSIBLE_INVENTORY\"/*; do printf '%s -> %s\\n' \"${f##*/}\" \"$(readlink \"$f\")\"; done >"+records+"/inventory\n")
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
		{Play{Playbook: "host", Hosts: []string{"a", "b"}, Check: true, Args: []string{"--diff"}}, []string{"autark8s.host.host", "--check", "--diff", "--limit", "a,b"}},
		{Play{Playbook: "install", Hosts: []string{"a"}, Yes: true}, []string{"autark8s.host.install", "-e", `{"autark8s_yes": true}`, "--limit", "a"}},
		{Play{Playbook: "wipe", Hosts: []string{"a"}, Args: []string{"--limit", "b"}}, []string{"autark8s.host.wipe", "--limit", "b", "--limit", "a"}},
	} {
		if err := Run(context.Background(), tooltest.Env(t, root), c.play, &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
			t.Fatal(err)
		}
		if got := lines(t, filepath.Join(records, "args")); !slices.Equal(got, c.want) {
			t.Errorf("arguments %q, want %q", got, c.want)
		}
	}
}

func TestAnsibleSelectsTheNamedHostWhateverLimitTheArgumentsHold(t *testing.T) {
	ansible, err := exec.LookPath("ansible-playbook")
	if err != nil {
		t.Skip("ansible-playbook is not installed")
	}
	root, _ := fakeAnsible(t)
	collections, err := filepath.Abs("../../../ansible")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANSIBLE_COLLECTIONS_PATH", collections)
	bin := t.TempDir()
	tooltest.WriteProgram(t, filepath.Join(bin, "ansible-playbook"), "#!/bin/sh\nplaybook=$1\nshift\nexec '"+ansible+"' \"$playbook\" --list-hosts \"$@\"\n")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	play := Play{Playbook: "wipe", Hosts: []string{"a"}, Inventory: []byte("all: {hosts: {a: {}, b: {}}}\n"), Args: []string{"--limit", "b"}}
	var out, errOut bytes.Buffer
	if err := Run(t.Context(), tooltest.Env(t, root), play, &out, &errOut); err != nil {
		t.Fatalf("%v: %s", err, errOut.String())
	}
	if _, hosts, _ := strings.Cut(out.String(), "hosts (1):"); strings.TrimSpace(hosts) != "a" {
		t.Errorf("selected %s", out.String())
	}
}

func TestRunSetsAnsiblesSettingsTheEnvironmentLeavesUnset(t *testing.T) {
	root, records := fakeAnsible(t)
	write(t, filepath.Join(root, "ansible", "ansible.cfg"), "[defaults]\n", 0o644)
	t.Setenv("ANSIBLE_REMOTE_USER", "admin")
	if err := Run(context.Background(), tooltest.Env(t, root), Play{Playbook: "host", Hosts: []string{"a"}}, &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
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
	if err := Run(context.Background(), tooltest.Env(t, root), Play{Playbook: "host", Hosts: []string{"a"}}, &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	got := lines(t, filepath.Join(records, "inventory"))
	slices.Sort(got)
	if len(got) != 2 || !strings.HasPrefix(got[0], "host_vars -> "+root+"/ansible/inventory/host_vars") || got[1] != "hosts.yaml -> " {
		t.Errorf("inventory folder %q", got)
	}
}

func TestCancellationCleansUpBeforeVariableWrites(t *testing.T) {
	root, records := fakeAnsible(t)
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := Run(ctx, tooltest.Env(t, root), Play{Hosts: []string{"a"}, BeforeRun: func() error { t.Fatal("wrote variables"); return nil }}, nil, nil)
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
	err := Run(t.Context(), tooltest.Env(t, root), Play{Playbook: "host", Hosts: []string{"a"}, BeforeRun: func() error {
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
