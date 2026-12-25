// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

// cliVar makes the test binary run as the autark8s command, so a test runs it in a process of its own, as a person does.
const cliVar = "AUTARK8S_TEST_RUN_CLI"

// serveCLI runs the autark8s command and exits when the test binary runs as one; TestMain calls it first.
func serveCLI() {
	if os.Getenv(cliVar) != "1" {
		return
	}
	if err := cmd.NewWith("test", func(string) release.Verifier { return nil }).Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "autark8s:", err)
		os.Exit(1)
	}
	os.Exit(0)
}

// commandHost is the host h6, with a volume group for the VMs.
const commandHost = "storage: { system: { on: nvme-a, encrypted: true }, volume_groups: { vms: { on: hdd-a, encrypted: true } } }\n" +
	"hardware: { drives: [{ id: nvme-a, type: nvme }, { id: hdd-a, type: hdd }] }\n"

// commandProject is a project with the cluster ci on the host h6 at 203.0.113.6, run with the autark8s command and the
// real OpenTofu. Stubs stand in only for sops, which gives the driver's credentials and a passphrase, talosctl and findmnt.
type commandProject struct{ root string }

// newCommandProject writes the project: autark8s.yaml, the cluster's API name and the lines it adds to the cluster's
// file, the driver's credentials, and the files of the cluster's OpenTofu root, by name.
func newCommandProject(t *testing.T, autark8sYAML, apiHostname, clusterLines, credentialsJSON string, root map[string]string) commandProject {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("findmnt is Linux's")
	}
	if _, err := exec.LookPath("tofu"); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("tofu is not on PATH, and CI runs these tests")
		}
		t.Skip("tofu is not on PATH")
	}
	p := commandProject{t.TempDir()}
	stubs := t.TempDir()
	credentials := filepath.Join(stubs, "credentials.json")
	writeLiveFile(t, stubs, "credentials.json", credentialsJSON)
	for name, script := range map[string]string{
		"findmnt":  "#!/bin/sh\necho tmpfs\n",
		"sops":     "#!/bin/sh\ncase \"$*\" in *passphrase*) printf 'a passphrase for the test, long enough' ;; *json*) cat " + credentials + " ;; " + tooltest.TalosCA(t) + " *) printf eA== ;; esac\n",
		"talosctl": "#!/bin/sh\nfor last; do :; done; touch \"$last\"\n",
	} {
		writeLiveFile(t, stubs, name, script)
		if err := os.Chmod(filepath.Join(stubs, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", stubs+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	files := map[string]string{
		"autark8s.yaml":          autark8sYAML,
		"topology/hosts/h6.yaml": "address: 203.0.113.6\n" + commandHost,
		"topology/clusters/ci.yaml": "name: ci\nid: 7\napi_hostname: " + apiHostname + "\n" + clusterLines + "node_pools:\n  controlplane:\n    role: controlplane\n    nodes:\n" +
			"      cp-1: { host: h6, storage_pool: vms, ip_last_octet: 10 }\n",
		"kubernetes/ci/controllers/kustomization.yaml": "kind: Kustomization\nresources:\n  - ours\n",
		"talos/ci/secrets.sops.yaml":                   "{}\n",
		"talos/ci/kubernetes-ca.crt":                   "x",
		"tofu/clusters/ci/state.sops.yaml":             "{}\n",
	}
	for name, content := range root {
		files["tofu/clusters/ci/"+name] = content
	}
	for rel, content := range files {
		writeLiveFile(t, p.root, rel, content)
	}
	return p
}

// run runs autark8s with args in the project, and returns what it printed.
func (p commandProject) run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	c := exec.Command(self, append([]string{"--project", p.root}, args...)...)
	c.Env = append(os.Environ(), cliVar+"=1")
	out, err := c.CombinedOutput()
	return string(out), err
}

// mustRun runs autark8s with args and fails the test when it fails.
func (p commandProject) mustRun(t *testing.T, args ...string) string {
	t.Helper()
	out, err := p.run(t, args...)
	if err != nil {
		t.Fatalf("autark8s %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

// state lists the addresses the cluster's state holds.
func (p commandProject) state(t *testing.T) []string {
	t.Helper()
	return strings.Fields(p.mustRun(t, "cluster", "tofu", "ci", "--", "state", "list"))
}

// hasDNSTF says the cluster's root still holds dns.tf.
func (p commandProject) hasDNSTF(t *testing.T) bool {
	t.Helper()
	_, err := os.Stat(filepath.Join(p.root, "tofu", "clusters", "ci", "dns.tf"))
	return err == nil
}

// writeLiveFile writes a file under root.
func writeLiveFile(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
