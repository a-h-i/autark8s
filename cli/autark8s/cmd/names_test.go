// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/topology/topologytest"
)

const nameGrammar = "lower-case letters, digits and dashes, starting with a letter"

const reservedHost = " is a reserved name, which no host can have: give the host another name and update its references"

// A command that can reach something remote refuses a bad name before it does.
func TestVSwitchImportRefusesABadClusterNameBeforeRobot(t *testing.T) {
	f := newSwitchRobot(t)
	if err := os.Remove("accounts/hetzner-robot.sops.yaml"); err != nil {
		t.Fatal(err)
	}
	out := f.invoke(false, false, nil, importBlue+" --cluster Ci")
	if want := "\n\"Ci\" is not a cluster's name: " + nameGrammar; out != want || f.reads != 0 {
		t.Errorf("got %q after %d requests, want %q", out, f.reads, want)
	}
}

func TestRescueRefusesABadHostNameBeforeRobot(t *testing.T) {
	f := readyRescue(t)
	if err := os.Remove("accounts/hetzner-robot.sops.yaml"); err != nil {
		t.Fatal(err)
	}
	out := f.invoke(false, "Epyc")
	if want := "\n\"Epyc\" is not a host's name: " + nameGrammar; out != want {
		t.Errorf("got %q, want %q", out, want)
	}
	f.expect()
}

func TestClusterAddRefusesABadHostNameBeforeItVerifiesTheModules(t *testing.T) {
	root := clusterProject(t)
	before := projectTree(t, root)
	args := append([]string{"--project", root}, clusterArgs("ci", "--host", "Epyc", "--modules", "oci://ghcr.io/a-h-i/autark8s/tofu?tag=v0.0.1", "--tag", "v0.0.1")...)
	_, err := runVerified(t, fakeVerifier{refuse: map[string]string{"v0.0.1": "bad signature"}}, args...)
	if want := "\"Epyc\" is not a host's name: " + nameGrammar; err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
	if !maps.Equal(before, projectTree(t, root)) {
		t.Error("a refused run changed the project")
	}
}

func TestHostAddRefusesABadNameBeforeItReadsTheHardware(t *testing.T) {
	stubTool(t, "sops", sopsStub)
	mark := filepath.Join(t.TempDir(), "called")
	stubTool(t, "ssh", "#!/bin/sh\ntouch "+mark+"\nexit 1\n")
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"Epyc":      "\"Epyc\" is not a host's name: " + nameGrammar,
		"ungrouped": "\"ungrouped\"" + reservedHost,
		"localhost": "\"localhost\"" + reservedHost,
	} {
		_, err := run(t, "--project", root, "host", "add", name, "--address", "198.51.100.10", "--region", "fsn1.hetzner", "--read-hardware")
		if err == nil || err.Error() != want {
			t.Errorf("got %v, want %s", err, want)
		}
		if _, err := os.Stat(mark); err == nil {
			t.Error("ran ssh")
		}
	}
}

func TestAReservedNameIsRefusedForEveryKind(t *testing.T) {
	root := clusterProject(t)
	before := projectTree(t, root)
	refusal := func(kind, name string) string {
		return fmt.Sprintf("%q is a reserved name, which no %s can have: give the %s another name and update its references", name, kind, kind)
	}
	for _, name := range []string{"all", "ungrouped", "localhost", "host", "hosts", "cluster", "clusters", "vswitch", "vswitches"} {
		t.Run(name, func(t *testing.T) {
			for kind, args := range map[string][]string{
				"host":    {"host", "add", name, "--address", "198.51.100.11", "--region", "fsn1.hetzner", "--cpus", "4", "--memory-mib", "65536"},
				"cluster": clusterArgs(name, "--modules", "../../../modules", "--tag", "v0.0.1", "--digest", "sha256:"+strings.Repeat("0", 64)),
				"vSwitch": {"vswitch", "add", name},
			} {
				_, err := run(t, append([]string{"--project", root}, args...)...)
				if want := refusal(kind, name); err == nil || err.Error() != want {
					t.Errorf("adding a %s: got %v, want %s", kind, err, want)
				}
			}
			if !maps.Equal(before, projectTree(t, root)) {
				t.Error("a refused command changed the project")
			}

			written := t.TempDir()
			writeFile(t, filepath.Join(written, "autark8s.yaml"), "{}\n")
			for kind, file := range map[string][2]string{
				"host":    {"hosts", topologytest.Host(t, "name: "+name+"\n")},
				"cluster": {"clusters", topologytest.Cluster(t, "name: "+name+"\nnode_pools: { cp: { role: controlplane, nodes: { cp-1: { host: host-1 } } } }\n")},
				"vSwitch": {"vswitches", "name: " + name + "\nvlan: 4000\nclusters: {}\n"},
			} {
				path := filepath.Join(written, "topology", file[0], name+".yaml")
				writeFile(t, path, file[1])
				out, err := run(t, "--project", written, "check", "--root", written, "--only", "topology-schema")
				if want := "FAIL topology-schema\ntopology-schema:\n  " + refusal(kind, name) + "\n"; err == nil || out != want {
					t.Errorf("checking a %s: %v, printed\n%s\nwant\n%s", kind, err, out, want)
				}
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
