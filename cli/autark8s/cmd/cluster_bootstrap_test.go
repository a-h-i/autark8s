// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

// bootstrapProject is a copy of the fixture project, with stubs of the tools that reach its cluster ci; changes is the file
// each change to the cluster is written to.
func bootstrapProject(t *testing.T) (root, changes string) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("findmnt is Linux's")
	}
	for _, name := range []string{"kustomize", "flux"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skip(name + " is not installed")
		}
	}
	repository := filepath.Join("..", "..", "..")
	root, changes = t.TempDir(), filepath.Join(t.TempDir(), "changes")
	writeFile(t, filepath.Join(root, "talos", "ci", "secrets.sops.yaml"), "{}\n")
	for _, dir := range []string{"topology", "kubernetes"} {
		if err := os.CopyFS(filepath.Join(root, dir), os.DirFS(filepath.Join(repository, "fixture-projects", "forgejo", dir))); err != nil {
			t.Fatal(err)
		}
	}
	settings, err := os.ReadFile(filepath.Join(repository, "fixture-projects", "forgejo", "autark8s.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	const url = "  url: ssh://git@github.com/a-h-i/autark8s\n"
	known := url + "  known_hosts:\n"
	for _, host := range []string{"github.com", "old.example.com"} {
		known += "    - " + host + " ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl\n"
	}
	writeFile(t, filepath.Join(root, "autark8s.yaml"), strings.Replace(string(settings), url, known, 1))
	platform, err := filepath.Abs(filepath.Join(repository, "kubernetes"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("AUTARK8S_PLATFORM", platform)
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	stubTool(t, "findmnt", "#!/bin/sh\necho tmpfs\n")
	stubTool(t, "sops", "#!/bin/sh\ncase \"$*\" in "+tooltest.TalosCA(t)+" *) printf eA== ;; esac\n")
	stubTool(t, "talosctl", "#!/bin/sh\nfor last; do :; done; touch \"$last\"\n")
	stubTool(t, "helm", "#!/bin/sh\necho helm >>"+changes+"\n")
	stubTool(t, "kubectl", "#!/bin/sh\ncase \"$*\" in *'get nodes'*) seq 50 ;; *'-f -') cat >>"+changes+" ;; esac\n")
	return root, changes
}

func TestBootstrapShowsWhatItWouldDoUntilItIsAgreedTo(t *testing.T) {
	root, changes := bootstrapProject(t)
	for _, in := range []io.Reader{noTerminal(), interact.AsTerminal(strings.NewReader("n\n"))} {
		out, err := runIn(t, in, "--project", root, "cluster", "bootstrap", "ci")
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		contains(t, out, "cni: install Cilium ", "security: apply the policies of ", "flux: install the Flux Operator ",
			"from ssh://git@github.com/a-h-i/autark8s", "    github.com ssh-ed25519 SHA256:", "    old.example.com ssh-ed25519 SHA256:", "nothing changed")
		if raw, err := os.ReadFile(changes); err == nil {
			t.Fatalf("changed the cluster:\n%s", raw)
		}
	}
	out, err := run(t, "--project", root, "cluster", "bootstrap", "ci", "--apply")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	raw, err := os.ReadFile(changes)
	if err != nil {
		t.Fatal(err)
	}
	contains(t, string(raw), "helm", "kind: CiliumClusterwideNetworkPolicy", "kind: FluxInstance")
	if left, _ := filepath.Glob(filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), "autark8s", "*", "*", "ci", ".private.*")); left != nil {
		t.Errorf("left behind: %v", left)
	}
}

func TestBootstrapRefusesAPhaseItDoesNotHave(t *testing.T) {
	root, _ := bootstrapProject(t)
	if _, err := run(t, "--project", root, "cluster", "bootstrap", "ci", "--only", "dns"); err == nil || !strings.Contains(err.Error(), "cni, security or flux") {
		t.Error(err)
	}
}

func TestBootstrapWithOnlySecurityAppliesThePoliciesAndNothingElse(t *testing.T) {
	root, changes := bootstrapProject(t)
	out, err := run(t, "--project", root, "cluster", "bootstrap", "ci", "--only", "security", "--apply")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	raw, err := os.ReadFile(changes)
	if err != nil {
		t.Fatal(err)
	}
	contains(t, string(raw), "kind: CiliumClusterwideNetworkPolicy")
	for _, other := range []string{"helm", "kind: FluxInstance"} {
		if strings.Contains(string(raw), other) {
			t.Errorf("--only security also applied %q", other)
		}
	}
}
