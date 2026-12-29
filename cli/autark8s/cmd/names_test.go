// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const nameGrammar = "lower-case letters, digits and dashes, starting with a letter"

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
		"localhost": "no host is named localhost: it is Ansible's name for the workstation, whose own tasks would run on this host",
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

func TestSignalListShowsAWrongNameAsABrokenRow(t *testing.T) {
	p := newIngestProject(t, []string{"ci", "prod"})
	p.replaceFile(t, "topology/clusters/prod.yaml", "name: prod", "name: other")
	writeFile(t, p.path("topology/clusters/Ci.yaml"), "name: Ci\n")
	writeFile(t, p.path("topology/clusters/bad\nline.yaml"), "name: x\n")
	want := "Ci: broken\n" +
		`"bad\nline": broken` + "\n" +
		"ci: metrics, logs, audit\n" +
		"prod: broken\n" +
		"nothing is sent: the project states no ingest: state one with `autark8s observability set`\n" +
		"\nBroken clusters:\n" +
		"\"Ci\" is not a cluster's name: " + nameGrammar + "\n" +
		`"bad\nline" is not a cluster's name: ` + nameGrammar + "\n" +
		"topology/clusters/prod.yaml: name is other, but the file is prod.yaml: correct the one that is wrong\n"
	p.unchanged(t, func() {
		if out := p.must(t, "cluster", "signal", "list"); out != want {
			t.Errorf("shows:\n%s\nwant:\n%s", out, want)
		}
		refused := "\"Ci\" is not a cluster's name: " + nameGrammar
		if out, err := p.says(t, noTerminal(), "cluster", "signal", "list", "Ci"); err == nil || err.Error() != refused || strings.Contains(out, "broken") {
			t.Errorf("by name: %v, %q", err, out)
		}
	})
}

// Every cluster's file is read, and every reason to stop is listed.
func TestObservabilitySetListsAWrongNameBesideTheOtherReasons(t *testing.T) {
	p := newIngestProject(t, []string{"ci", "mon"})
	p.replaceFile(t, "topology/clusters/ci.yaml", "name: ci", "name: other")
	writeFile(t, p.path(p.own("mon")), "apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources:\n  - ../../autark8s/controllers/topolvm\n")
	p.unchanged(t, func() {
		_, err := p.says(t, noTerminal(), "observability", "set", "--url", ingestOutside, "--apply")
		const wrong = "topology/clusters/ci.yaml: name is other, but the file is ci.yaml: correct the one that is wrong\n"
		if err == nil || !strings.HasPrefix(err.Error(), wrong) || !strings.Contains(err.Error(), "kubernetes/mon/controllers/kustomization.yaml lists ../../autark8s/controllers/topolvm") || !strings.HasSuffix(err.Error(), "\nnothing changed") {
			t.Errorf("got %v", err)
		}
	})
}

func (p ingestProject) replaceFile(t *testing.T, rel, old, new string) {
	t.Helper()
	raw, err := os.ReadFile(p.path(rel))
	if err != nil || !strings.Contains(string(raw), old) {
		t.Fatalf("%s does not hold %q: %v", rel, old, err)
	}
	writeFile(t, p.path(rel), strings.Replace(string(raw), old, new, 1))
}
