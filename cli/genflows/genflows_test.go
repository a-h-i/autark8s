// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"bytes"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	abs, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

func TestGenerateDeterministicAndRealOutputs(t *testing.T) {
	root := repoRoot(t)

	doc1, err := Generate(root)
	if err != nil {
		t.Fatalf("first Generate failed: %v", err)
	}
	doc2, err := Generate(root)
	if err != nil {
		t.Fatalf("second Generate failed: %v", err)
	}
	b1, err := encodeJSON(doc1)
	if err != nil {
		t.Fatal(err)
	}
	b2, err := encodeJSON(doc2)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b1, b2) {
		t.Fatalf("expected deterministic output across two runs")
	}
	if bytes.Contains(b1, []byte(`\u003c`)) || bytes.Contains(b1, []byte(`\u003e`)) || bytes.Contains(b1, []byte(`\u0026`)) {
		t.Fatalf("expected SetEscapeHTML(false) in encoded JSON")
	}
	if len(b1) == 0 || b1[len(b1)-1] != '\n' {
		t.Fatalf("expected trailing newline in encoded JSON")
	}
	if strings.Contains(string(b1), "autark8s-genflows-") {
		t.Fatalf("temp directory path leaked into output")
	}

	if len(doc1.Flows) != 3 {
		t.Fatalf("expected 3 flows, got %d", len(doc1.Flows))
	}

	zot := doc1.Flows[0]
	if zot.ID != "add-an-app" || zot.Cluster != "production" {
		t.Fatalf("unexpected first flow: %s (%s)", zot.ID, zot.Cluster)
	}
	if !strings.Contains(zot.Steps.Command.Stdout, "kubernetes/production/apps/zot/kustomization.yaml") {
		t.Fatalf("expected zot stdout, got: %s", zot.Steps.Command.Stdout)
	}
	if len(zot.Steps.Diff.Files) == 0 || zot.Steps.Diff.Patch == "" {
		t.Fatalf("expected non-empty diff for zot")
	}
	if !hasResourceKind(zot.Steps.Cluster.Resources, "HelmRelease") ||
		!hasResourceKind(zot.Steps.Cluster.Resources, "Namespace") ||
		!hasResourceKind(zot.Steps.Cluster.Resources, "NetworkPolicy") {
		t.Fatalf("expected HelmRelease, Namespace, and NetworkPolicy in zot resources, got %+v", zot.Steps.Cluster.Resources)
	}

	cnpg := doc1.Flows[1]
	if cnpg.ID != "add-a-component" || cnpg.Cluster != "ci" {
		t.Fatalf("unexpected second flow: %s (%s)", cnpg.ID, cnpg.Cluster)
	}
	if !strings.Contains(cnpg.Steps.Command.Stdout, "changed kubernetes/ci/controllers/kustomization.yaml") ||
		!strings.Contains(cnpg.Steps.Command.Stdout, "changed kubernetes/ci/configs/kustomization.yaml") {
		t.Fatalf("expected cloudnative-pg stdout, got: %s", cnpg.Steps.Command.Stdout)
	}
	if !hasResourceKind(cnpg.Steps.Cluster.Resources, "PrometheusRule") ||
		!hasResourceKind(cnpg.Steps.Cluster.Resources, "HelmRelease") {
		t.Fatalf("expected PrometheusRule and HelmRelease in cloudnative-pg resources, got %+v", cnpg.Steps.Cluster.Resources)
	}

	adi := doc1.Flows[2]
	if adi.ID != "use-another-dns-provider" || adi.Cluster != "ci" || adi.Badge != "v0.2" {
		t.Fatalf("unexpected third flow: %+v", adi)
	}
	if !strings.Contains(adi.Steps.Command.Stdout, "created kubernetes/ci/controllers/generated/bridge.yaml") ||
		!strings.Contains(adi.Steps.Command.Stdout, "created kubernetes/ci/controllers/adi-bridge-tsig.sops.yaml") {
		t.Fatalf("expected ADI sync stdout, got: %s", adi.Steps.Command.Stdout)
	}
	if !strings.Contains(adi.Steps.Diff.Patch, "ghcr.io/a-h-i/autark8s/adi-driver-rfc2136:0.1.0") ||
		!strings.Contains(adi.Steps.Diff.Patch, "ENC[AES256_GCM,...]") {
		t.Fatalf("expected ADI driver image and redacted SOPS ciphertext in diff")
	}
	if len(adi.Steps.Cluster.Components) != 2 ||
		adi.Steps.Cluster.Components[0].ID != "adi-bridge" ||
		adi.Steps.Cluster.Components[1].ID != "external-dns" {
		t.Fatalf("expected adi-bridge and external-dns components, got %+v", adi.Steps.Cluster.Components)
	}
	for _, want := range []ResourceInfo{
		{Kind: "ClusterIssuer", Name: "letsencrypt-dns01"},
		{Kind: "ConfigMap", Name: "adi-bridge", Namespace: "external-dns"},
		{Kind: "Deployment", Name: "adi-bridge", Namespace: "external-dns"},
		{Kind: "HelmRelease", Name: "external-dns-bind", Namespace: "external-dns"},
		{Kind: "Secret", Name: "adi-bridge-tsig", Namespace: "cert-manager"},
		{Kind: "Secret", Name: "adi-bridge-tsig", Namespace: "external-dns"},
	} {
		if !slices.Contains(adi.Steps.Cluster.Resources, want) {
			t.Fatalf("expected resource %+v in ADI flow, got %+v", want, adi.Steps.Cluster.Resources)
		}
	}
}

func TestApplySetupRejectsInvalidPath(t *testing.T) {
	dir := t.TempDir()
	for _, bad := range []string{"../escape.yaml", "/etc/passwd", ".", ""} {
		err := applySetup(dir, ScenarioSetup{Files: map[string]string{bad: "x"}})
		if err == nil {
			t.Fatalf("expected error for invalid file path %q", bad)
		}
		err = applySetup(dir, ScenarioSetup{YAMLMerge: map[string]map[string]any{bad: {"a": 1}}})
		if err == nil {
			t.Fatalf("expected error for invalid yaml_merge path %q", bad)
		}
	}
}

func TestBuildDriversRejectsInvalidSpec(t *testing.T) {
	root := repoRoot(t)
	binDir := t.TempDir()
	if err := buildDrivers(root, binDir, []DriverSpec{{Name: "../bad", Version: "0.1.0"}}); err == nil {
		t.Fatalf("expected error for invalid driver name")
	}
	if err := buildDrivers(root, binDir, []DriverSpec{{Name: "rfc2136", Version: "dev"}}); err == nil {
		t.Fatalf("expected error for dev driver version")
	}
	if err := buildDrivers(root, binDir, []DriverSpec{{Name: "nonexistent", Version: "0.1.0"}}); err == nil {
		t.Fatalf("expected error for missing driver directory")
	}
}

func TestFormatSOPSExcerptRejectsUnencrypted(t *testing.T) {
	if _, err := formatSOPSExcerpt([]byte("apiVersion: v1\nkind: Secret\n")); err == nil {
		t.Fatalf("expected error when sops metadata block is missing")
	}
}

func TestRunScenarioRejectsEmptyDiff(t *testing.T) {
	root := repoRoot(t)
	catalog, err := loadComponentCatalog(filepath.Join(root, "web-docs", "components.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	// production already runs app:forgejo in examples/reference/, so adding it again is a no-op.
	sc := Scenario{
		Order:     1,
		ID:        "noop",
		Label:     "No-op",
		Summary:   "No-op scenario",
		Cluster:   "production",
		Args:      []string{"cluster", "component", "add", "production", "app:forgejo"},
		Sentences: ScenarioSentences{Command: "c", Diff: "d", Push: "p", Cluster: "k"},
		PushCmd:   "git push",
	}
	_, err = runScenario(root, sc, catalog)
	if err == nil || !strings.Contains(err.Error(), "no changes") {
		t.Fatalf("expected empty-diff error, got: %v", err)
	}
}

func TestRunScenarioRejectsUnknownCommand(t *testing.T) {
	root := repoRoot(t)
	catalog, err := loadComponentCatalog(filepath.Join(root, "web-docs", "components.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	sc := Scenario{
		Order:     1,
		ID:        "bad-cmd",
		Label:     "Bad",
		Summary:   "Bad command",
		Cluster:   "production",
		Args:      []string{"definitely-not-a-command"},
		Sentences: ScenarioSentences{Command: "c", Diff: "d", Push: "p", Cluster: "k"},
		PushCmd:   "git push",
	}
	_, err = runScenario(root, sc, catalog)
	if err == nil || !strings.Contains(err.Error(), "failed") {
		t.Fatalf("expected command failure error, got: %v", err)
	}
}

func hasResourceKind(resources []ResourceInfo, kind string) bool {
	return slices.ContainsFunc(resources, func(r ResourceInfo) bool { return r.Kind == kind })
}
