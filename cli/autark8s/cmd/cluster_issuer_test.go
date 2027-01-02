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

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/project"
)

// issuerProject is listProject with two declared issuers and clusters that differ in what their ACME issuers have.
func issuerProject(t *testing.T) string {
	t.Helper()
	root := listProject(t)
	settings, err := os.ReadFile(filepath.Join(root, "autark8s.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "autark8s.yaml"), string(settings)+`certificates: { issuers: {
letsencrypt-dns01: { acme: { server: "https://acme-v02.api.letsencrypt.org/directory", challenge: dns01 } },
company-ca: { acme: { server: "https://acme.example.com/directory", challenge: dns01 } } } }
`)
	for name, extra := range map[string]string{
		"ci":      "certificates: { issuers: [letsencrypt-dns01, selfsigned] }\n",
		"prod":    "certificates: { issuers: [selfsigned, letsencrypt-dns01], default_issuer: selfsigned }\n",
		"both":    "dns: { app_zones: [eu.example.org] }\ncertificates: { issuers: [letsencrypt-dns01, company-ca] }\n",
		"inner":   "certificates: { issuers: [selfsigned] }\n",
		"empty":   "certificates: { issuers: [], default_issuer: ours }\n",
		"missing": "",
		"gone":    "certificates: { issuers: [old-ca] }\n",
	} {
		writeFile(t, filepath.Join(root, "topology", "clusters", name+".yaml"), listCluster(t, name, extra))
	}
	return root
}

func TestIssuerListShowsWhatEachClusterStatesAndWhyOneWaits(t *testing.T) {
	root := issuerProject(t)
	before := projectTree(t, root)
	rows := []string{
		"both: company-ca, letsencrypt-dns01, without a default: company-ca, letsencrypt-dns01 wait, since both has no credentials of a DNS writer: run `autark8s cluster dns writer add both main` or `autark8s cluster dns writer add both gcp`\n",
		"ci: letsencrypt-dns01, selfsigned, without a default\n",
		"empty: none, and the default is ours, which it does not list\n",
		"gone: old-ca (default): autark8s.yaml does not declare old-ca\n",
		"inner: selfsigned (default)\n",
		"missing: none\n",
		"prod: letsencrypt-dns01, selfsigned (default): letsencrypt-dns01 waits, since prod has no credentials of a DNS writer: run `autark8s cluster dns writer add prod main`\n",
	}
	out, err := run(t, "cluster", "issuer", "list", "--project", root)
	if want := strings.Join(rows, ""); err != nil || out != want {
		t.Errorf("%v, shows:\n%s\nwant:\n%s", err, out, want)
	}
	if out, err := run(t, "cluster", "issuer", "list", "prod", "--project", root); err != nil || out != rows[6] {
		t.Errorf("%v, shows %q for prod, want %q", err, out, rows[6])
	}
	if !maps.Equal(before, projectTree(t, root)) {
		t.Error("a list changed the project")
	}
}

func TestIssuerListWithoutAProviderOfTheDomain(t *testing.T) {
	root := issuerProject(t)
	path := filepath.Join(root, "autark8s.yaml")
	settings, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, strings.Replace(string(settings), ", provider: main }", " }", 1))
	writeFile(t, filepath.Join(root, "kubernetes", "both", "controllers", "dns-main.sops.yaml"), "not: sops\n")
	for name, want := range map[string]string{
		"prod": "prod: letsencrypt-dns01, selfsigned (default): letsencrypt-dns01 waits, since prod writes no DNS zone: add one with `autark8s cluster dns add prod <zone>`\n",
		// The writer left at main, where both has no zone any more, is none for its zone at gcp.
		"both": "both: company-ca, letsencrypt-dns01, without a default: company-ca, letsencrypt-dns01 wait, since both has no credentials of a DNS writer: run `autark8s cluster dns writer add both gcp`\n",
	} {
		if out, err := run(t, "cluster", "issuer", "list", name, "--project", root); err != nil || out != want {
			t.Errorf("%v, shows %q, want %q", err, out, want)
		}
	}
}

func TestAnAddedIssuerReachesTheClusterWithTheSync(t *testing.T) {
	p := newSyncProject(t, noDisk)
	const issuers = "kubernetes/ci/configs/generated/clusterissuers.yaml"
	p.write(t, "kubernetes/ci/configs/kustomization.yaml", "kind: Kustomization\nresources: []\n")
	yes := interact.AsTerminal(strings.NewReader("y\n"))
	out, err := runIn(t, yes, "--project", p.root, "cluster", "issuer", "add", "ci", "selfsigned")
	want := "\nci: 1 change\n\n 1. Certificate issuers of ci\n      update topology/clusters/ci.yaml\n      add selfsigned to certificates.issuers\n\n" +
		"make this change to ci? [y/N] changed topology/clusters/ci.yaml\n" +
		"next: `autark8s cluster sync ci`\nnext: commit and push\n"
	if err != nil || out != want {
		t.Fatalf("%v, says:\n%s\nwant:\n%s", err, out, want)
	}
	if out, err := p.sync(t, noTerminal(), "--check"); err == nil || !strings.Contains(out+err.Error(), issuers) {
		t.Errorf("a forgotten sync is not found: %v\n%s", err, out)
	}
	if out, err := p.sync(t, noTerminal(), "--files-only"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, p.read(t, issuers), "name: selfsigned\n")
	contains(t, p.read(t, "kubernetes/ci/cluster-vars.yaml"), "CLUSTER_ISSUER: selfsigned\n")
}

func TestAClusterMovesToAnotherIssuerWithOneSync(t *testing.T) {
	p := newSyncProject(t, noDisk)
	const file, vars = "topology/clusters/ci.yaml", "kubernetes/ci/cluster-vars.yaml"
	p.write(t, "autark8s.yaml", strings.Replace(p.read(t, "autark8s.yaml"), "ingest: {", "ingest: { cluster: ci,", 1))
	p.write(t, project.HostsSecrets, "alloy_ingest_password: ENC[stub]\n")
	p.write(t, "kubernetes/ci/configs/kustomization.yaml", "kind: Kustomization\nresources: []\n")
	p.write(t, file, p.read(t, file)+"certificates: { issuers: [letsencrypt-dns01] }\n")
	if out, err := p.sync(t, noTerminal(), "--files-only"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	const warning = "selfsigned becomes the default issuer of ci, which receives the telemetry"
	change := func(warns bool, args ...string) string {
		t.Helper()
		before := projectTree(t, p.root)
		in := interact.AsTerminal(strings.NewReader("y\n"))
		out, err := runIn(t, in, append([]string{"--project", p.root, "cluster", "issuer"}, args...)...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		asked, _, _ := strings.Cut(out, "[y/N]")
		if strings.Contains(asked, warning) != warns {
			t.Errorf("%v warns before the question: %v, want %v\n%s", args, !warns, warns, out)
		}
		contains(t, out, "next: `autark8s cluster sync ci`")
		after := projectTree(t, p.root)
		delete(before, filepath.Join(p.root, file))
		delete(after, filepath.Join(p.root, file))
		if !maps.Equal(before, after) {
			t.Errorf("%v changed a file beside the topology file", args)
		}
		return out
	}

	contains(t, change(false, "add", "ci", "selfsigned"), "letsencrypt-dns01 stays the default issuer of ci")
	contains(t, p.read(t, file), "default_issuer: letsencrypt-dns01")
	if out, err := p.sync(t, noTerminal(), "--files-only"); err != nil || strings.Contains(out, warning) {
		t.Errorf("a sync warns of an issuer beside the default: %v\n%s", err, out)
	}
	change(true, "remove", "ci", "letsencrypt-dns01")
	if strings.Contains(p.read(t, file), "default_issuer") {
		t.Error("the default is still stated")
	}
	for _, want := range []bool{true, false} {
		out, err := p.sync(t, noTerminal(), "--files-only")
		if err != nil || strings.Contains(out, warning) != want {
			t.Errorf("%v, the sync warns: %v, want %v\n%s", err, !want, want, out)
		}
	}
	contains(t, p.read(t, vars), "CLUSTER_ISSUER: selfsigned\n")
}

func TestTheDefaultOfSeveralIssuersIsNotRemoved(t *testing.T) {
	root := issuerProject(t)
	path := filepath.Join(root, "topology", "clusters", "ci.yaml")
	writeFile(t, path, listCluster(t, "ci", "certificates: { issuers: [letsencrypt-dns01, company-ca, selfsigned], default_issuer: company-ca }\n"))
	before := projectTree(t, root)
	in := interact.AsTerminal(strings.NewReader("y\n"))
	out, err := runIn(t, in, "--project", root, "cluster", "issuer", "remove", "ci", "company-ca")
	if err == nil || !strings.Contains(err.Error(), "`autark8s cluster issuer default ci <issuer>`") || strings.Contains(out, "[y/N]") {
		t.Errorf("%v, says:\n%s", err, out)
	}
	if !maps.Equal(before, projectTree(t, root)) {
		t.Error("the project changed")
	}
}

func TestAnUnknownIssuerIsRefusedBeforeTheQuestion(t *testing.T) {
	root := issuerProject(t)
	before := projectTree(t, root)
	in := interact.AsTerminal(strings.NewReader("y\n"))
	out, err := runIn(t, in, "--project", root, "cluster", "issuer", "add", "ci", "letsencrypt")
	want := "letsencrypt is neither selfsigned nor declared under certificates.issuers in autark8s.yaml, which declares company-ca, letsencrypt-dns01"
	if err == nil || err.Error() != want || strings.Contains(out, "[y/N]") {
		t.Errorf("%v, says:\n%s\nwant %s", err, out, want)
	}
	if !maps.Equal(before, projectTree(t, root)) {
		t.Error("the project changed")
	}
}
