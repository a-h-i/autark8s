// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/update"
)

func TestClusterCertificateIssuersMigratesSelfSignedAndSeedsTopology(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, root, "autark8s.yaml", "certificates:\n  issuers:\n    letsencrypt-dns01:\n      acme:\n        server: https://acme-v02.api.letsencrypt.org/directory\n        email: admin@example.com\n        challenge: dns01\n    company-ca:\n      acme:\n        server: https://acme.corp.internal:8443/acme/acme/directory\n        challenge: dns01\n")

	// Non-DNS cluster with retired selfsigned-issuer gets [selfsigned] only and generated manifests without ADI policy.
	writeClusterEntry(t, root, "ci")
	write(t, root, "topology/clusters/ci.yaml", "name: ci\n")
	write(t, root, "kubernetes/ci/configs/kustomization.yaml", "kind: Kustomization\nresources:\n  - platform-monitoring\n  - ../../autark8s/configs/selfsigned-issuer\n")

	// DNS cluster without selfsigned-issuer gets all declared ACME issuers.
	writeClusterEntry(t, root, "obs")
	write(t, root, "topology/clusters/obs.yaml", "name: obs\n")
	write(t, root, "kubernetes/obs/controllers/dns-main.sops.yaml", "kind: Secret\n")
	write(t, root, "kubernetes/obs/configs/kustomization.yaml", "kind: Kustomization\nresources:\n  - generated\n")

	// DNS cluster combining writer + existing clusterissuers.yaml + selfsigned-issuer keeps ACME solvers and adds selfsigned.
	writeClusterEntry(t, root, "combo")
	write(t, root, "topology/clusters/combo.yaml", "name: combo\n")
	write(t, root, "kubernetes/combo/controllers/dns-main.sops.yaml", "kind: Secret\n")
	write(t, root, "kubernetes/combo/configs/kustomization.yaml", "kind: Kustomization\nresources:\n  - generated\n  - ../../autark8s/configs/selfsigned-issuer/\n")
	certs, err := project.ReadCertificates(root)
	if err != nil {
		t.Fatal(err)
	}
	var solver entail.DNS01Solver
	solver.Selector.DNSZones = []string{"combo.infra.example.com"}
	solver.DNS01.RFC2136.Nameserver = "adi-bridge.external-dns.svc.cluster.local:53"
	solver.DNS01.RFC2136.TSIGKeyName = "main"
	solver.DNS01.RFC2136.TSIGAlgorithm = "HMACSHA512"
	solver.DNS01.RFC2136.TSIGSecret.Name = "adi-bridge-tsig"
	solver.DNS01.RFC2136.TSIGSecret.Key = "main"
	existing, err := entail.RenderClusterIssuers(certs, []entail.DNS01Solver{solver}, false)
	if err != nil {
		t.Fatal(err)
	}
	write(t, root, "kubernetes/combo/configs/generated/clusterissuers.yaml", string(existing))

	// Cluster already stating certificates is left untouched.
	writeClusterEntry(t, root, "kept")
	write(t, root, "topology/clusters/kept.yaml", "name: kept\ncertificates:\n  issuers: []\n")

	// Cluster without a topology file is skipped.
	writeClusterEntry(t, root, "missing-topo")

	changed, err := (update.ClusterCertificateIssuers{}).Apply(update.Env{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"topology/clusters/ci.yaml",
		"kubernetes/ci/configs/kustomization.yaml",
		"kubernetes/ci/configs/generated/clusterissuers.yaml",
		"kubernetes/ci/configs/generated/kustomization.yaml",
		"topology/clusters/obs.yaml",
		"topology/clusters/combo.yaml",
		"kubernetes/combo/configs/kustomization.yaml",
		"kubernetes/combo/configs/generated/clusterissuers.yaml",
		"kubernetes/combo/configs/generated/kustomization.yaml",
	} {
		if !slices.Contains(changed, want) {
			t.Errorf("changed %v missing %s", changed, want)
		}
	}
	for _, untouched := range []string{"topology/clusters/kept.yaml", "topology/clusters/missing-topo.yaml"} {
		if slices.Contains(changed, untouched) {
			t.Errorf("changed %v unexpectedly includes %s", changed, untouched)
		}
	}

	if got := read(t, root, "topology/clusters/ci.yaml"); !strings.Contains(got, "certificates:\n  issuers: [selfsigned]\n") {
		t.Errorf("ci.yaml:\n%s", got)
	}
	if got := read(t, root, "topology/clusters/obs.yaml"); !strings.Contains(got, "certificates:\n  issuers: [company-ca, letsencrypt-dns01]\n") {
		t.Errorf("obs.yaml:\n%s", got)
	}
	if got := read(t, root, "topology/clusters/combo.yaml"); !strings.Contains(got, "certificates:\n  issuers: [company-ca, letsencrypt-dns01, selfsigned]\n") {
		t.Errorf("combo.yaml:\n%s", got)
	}
	if got := read(t, root, "kubernetes/ci/configs/kustomization.yaml"); strings.Contains(got, "selfsigned-issuer") || !strings.Contains(got, "  - generated\n") {
		t.Errorf("ci configs/kustomization.yaml:\n%s", got)
	}
	wantCIIssuers, _ := entail.RenderClusterIssuers(project.Certificates{}, nil, true)
	if got := read(t, root, "kubernetes/ci/configs/generated/clusterissuers.yaml"); got != string(wantCIIssuers) {
		t.Errorf("ci clusterissuers.yaml:\ngot:\n%s\nwant:\n%s", got, wantCIIssuers)
	}
	wantCIKust, _ := entail.RenderConfigsKustomization(true, false)
	if got := read(t, root, "kubernetes/ci/configs/generated/kustomization.yaml"); got != string(wantCIKust) {
		t.Errorf("ci generated/kustomization.yaml:\ngot:\n%s\nwant:\n%s", got, wantCIKust)
	}
	wantComboIssuers, _ := entail.RenderClusterIssuers(certs, []entail.DNS01Solver{solver}, true)
	if got := read(t, root, "kubernetes/combo/configs/generated/clusterissuers.yaml"); got != string(wantComboIssuers) {
		t.Errorf("combo clusterissuers.yaml:\ngot:\n%s\nwant:\n%s", got, wantComboIssuers)
	}
	wantComboKust, _ := entail.RenderConfigsKustomization(true, true)
	if got := read(t, root, "kubernetes/combo/configs/generated/kustomization.yaml"); got != string(wantComboKust) {
		t.Errorf("combo generated/kustomization.yaml:\ngot:\n%s\nwant:\n%s", got, wantComboKust)
	}

	if second, err := (update.ClusterCertificateIssuers{}).Apply(update.Env{Root: root}); err != nil || len(second) != 0 {
		t.Errorf("second run changed %v, err=%v", second, err)
	}
}

func TestClusterCertificateIssuersMatchesStarterTemplateCommentAndBlock(t *testing.T) {
	t.Parallel()
	// Assert exact parity between cli/internal/project/cluster.yaml.tmpl and the v0.3.0 update step (release-flow.md §6).
	tmplRaw, err := os.ReadFile(filepath.Join("..", "project", "cluster.yaml.tmpl"))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	write(t, root, "autark8s.yaml", "certificates:\n  issuers:\n    letsencrypt-dns01:\n      acme:\n        server: https://acme-v02.api.letsencrypt.org/directory\n        challenge: dns01\n    company-ca:\n      acme:\n        server: https://acme.corp.internal/directory\n        challenge: dns01\n")
	writeClusterEntry(t, root, "obs")
	write(t, root, "topology/clusters/obs.yaml", "name: obs\n")

	if _, err := (update.ClusterCertificateIssuers{}).Apply(update.Env{Root: root}); err != nil {
		t.Fatal(err)
	}
	updated := read(t, root, "topology/clusters/obs.yaml")
	commentLine := "# Certificate issuers this cluster runs: names from certificates.issuers in autark8s.yaml, and/or selfsigned.\n"
	if !strings.Contains(string(tmplRaw), commentLine+"certificates:\n  issuers: [") {
		t.Fatalf("cluster.yaml.tmpl missing expected comment/block:\n%s", tmplRaw)
	}
	wantSuffix := commentLine + "certificates:\n  issuers: [company-ca, letsencrypt-dns01]\n"
	if !strings.HasSuffix(updated, wantSuffix) {
		t.Errorf("updated topology/clusters/obs.yaml:\n%s\nwant suffix:\n%s", updated, wantSuffix)
	}
}

func TestClusterCertificateIssuersV01ProjectWithoutCertificatesSeedsSelfSigned(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, root, "autark8s.yaml", "dns: { infra: { zone: infra.example.com } }\n")
	writeClusterEntry(t, root, "ci")
	write(t, root, "topology/clusters/ci.yaml", "name: ci\n")
	write(t, root, "kubernetes/ci/configs/kustomization.yaml", "kind: Kustomization\nresources:\n  - ../../autark8s/configs/selfsigned-issuer\n")

	if _, err := (update.ClusterCertificateIssuers{}).Apply(update.Env{Root: root}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, root, "topology/clusters/ci.yaml"); !strings.Contains(got, "certificates:\n  issuers: [selfsigned]\n") {
		t.Errorf("ci.yaml:\n%s", got)
	}
}

func TestClusterCertificateIssuersRefusesModifiedClusterIssuersWithWorkingAdvice(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, root, "autark8s.yaml", "certificates:\n  issuers:\n    letsencrypt-dns01:\n      acme:\n        server: https://acme-v02.api.letsencrypt.org/directory\n        challenge: dns01\n")
	writeClusterEntry(t, root, "combo")
	write(t, root, "topology/clusters/combo.yaml", "name: combo\n")
	write(t, root, "kubernetes/combo/controllers/dns-main.sops.yaml", "kind: Secret\n")
	write(t, root, "kubernetes/combo/configs/kustomization.yaml", "kind: Kustomization\nresources:\n  - ../../autark8s/configs/selfsigned-issuer\n")
	write(t, root, "kubernetes/combo/configs/generated/clusterissuers.yaml", "# hand edited\napiVersion: cert-manager.io/v1\nkind: ClusterIssuer\n")

	_, err := (update.ClusterCertificateIssuers{}).Apply(update.Env{Root: root})
	if err == nil {
		t.Fatal("expected refusal for hand-edited clusterissuers.yaml")
	}
	for _, want := range []string{
		"kubernetes/combo/configs/generated/clusterissuers.yaml",
		"restore it from git",
		"remove ../../autark8s/configs/selfsigned-issuer from kubernetes/combo/configs/kustomization.yaml first",
		"autark8s cluster sync combo --files-only",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q missing %q", err.Error(), want)
		}
	}
}

func TestClusterCertificateIssuersFinishesWhenRunAgainAfterAFailedWrite(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, root, "autark8s.yaml", "dns: { infra: { zone: infra.example.com } }\n")
	writeClusterEntry(t, root, "ci")
	write(t, root, "topology/clusters/ci.yaml", "name: ci\n")
	write(t, root, "kubernetes/ci/configs/kustomization.yaml", "kind: Kustomization\nresources:\n  - platform-monitoring\n  - ../../autark8s/configs/selfsigned-issuer\n")
	generated := "kubernetes/ci/configs/generated/kustomization.yaml"
	inTheWay := filepath.Join(root, generated)
	if err := os.MkdirAll(inTheWay, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := (update.ClusterCertificateIssuers{}).Apply(update.Env{Root: root}); err == nil || !strings.Contains(err.Error(), generated) {
		t.Fatalf("error %v, want the failed write of %s", err, generated)
	}
	if err := os.Remove(inTheWay); err != nil {
		t.Fatal(err)
	}

	if _, err := (update.ClusterCertificateIssuers{}).Apply(update.Env{Root: root}); err != nil {
		t.Fatal(err)
	}
	want, err := entail.RenderConfigsKustomization(true, false)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(inTheWay); err != nil || string(got) != string(want) {
		t.Errorf("%s: %v\ngot:\n%s\nwant:\n%s", generated, err, got, want)
	}
	if got := read(t, root, "kubernetes/ci/configs/kustomization.yaml"); strings.Contains(got, "selfsigned-issuer") || !strings.Contains(got, "  - generated\n") {
		t.Errorf("configs/kustomization.yaml:\n%s", got)
	}
}

func TestClusterCertificateIssuersReplacesTheFilesItReadsAgainWhole(t *testing.T) {
	t.Parallel()
	if os.Getuid() == 0 {
		t.Skip("root writes to a read-only file")
	}
	root := t.TempDir()
	const topologyFile, issuersFile = "topology/clusters/combo.yaml", "kubernetes/combo/configs/generated/clusterissuers.yaml"
	write(t, root, "autark8s.yaml", "certificates:\n  issuers:\n    company-ca:\n      acme:\n        server: https://acme.corp.internal/directory\n        challenge: dns01\n")
	writeClusterEntry(t, root, "combo")
	write(t, root, topologyFile, "name: combo\n")
	write(t, root, "kubernetes/combo/controllers/dns-main.sops.yaml", "kind: Secret\n")
	write(t, root, "kubernetes/combo/configs/kustomization.yaml", "kind: Kustomization\nresources:\n  - generated\n  - ../../autark8s/configs/selfsigned-issuer\n")
	certs, err := project.ReadCertificates(root)
	if err != nil {
		t.Fatal(err)
	}
	var solver entail.DNS01Solver
	solver.Selector.DNSZones = []string{"combo.infra.example.com"}
	existing, err := entail.RenderClusterIssuers(certs, []entail.DNS01Solver{solver}, false)
	if err != nil {
		t.Fatal(err)
	}
	write(t, root, issuersFile, string(existing))
	// A read-only file can be replaced, but not written in place, where a failed write would leave a part of it.
	for _, file := range []string{topologyFile, issuersFile} {
		if err := os.Chmod(filepath.Join(root, file), 0o444); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := (update.ClusterCertificateIssuers{}).Apply(update.Env{Root: root}); err != nil {
		t.Fatal(err)
	}
	want, err := entail.RenderClusterIssuers(certs, []entail.DNS01Solver{solver}, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, root, issuersFile); got != string(want) {
		t.Errorf("%s:\n%s\nwant:\n%s", issuersFile, got, want)
	}
	if got := read(t, root, topologyFile); !strings.HasPrefix(got, "name: combo\n") || !strings.HasSuffix(got, "  issuers: [company-ca, selfsigned]\n") {
		t.Errorf("%s:\n%s", topologyFile, got)
	}
}
