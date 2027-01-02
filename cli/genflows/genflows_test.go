// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"bytes"
	"os"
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
	if !strings.Contains(zot.Steps.Command.Stdout, "created kubernetes/production/apps/zot/\n") {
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
	if adi.ID != "use-another-dns-provider" || adi.Cluster != "ci" || adi.Badge != "" {
		t.Fatalf("unexpected third flow: %+v", adi)
	}
	if !strings.Contains(adi.Steps.Command.Stdout, "created kubernetes/ci/controllers/generated/bridge.yaml") ||
		!strings.Contains(adi.Steps.Command.Stdout, "created kubernetes/ci/controllers/generated/external-dns-main/kustomization.yaml") ||
		!strings.Contains(adi.Steps.Command.Stdout, "created kubernetes/ci/controllers/generated/external-dns-bind/kustomization.yaml") ||
		!strings.Contains(adi.Steps.Command.Stdout, "created kubernetes/ci/controllers/adi-bridge-tsig.sops.yaml") {
		t.Fatalf("expected ADI sync stdout, got: %s", adi.Steps.Command.Stdout)
	}
	if !strings.Contains(adi.Steps.Diff.Patch, "ghcr.io/a-h-i/autark8s/adi-driver-rfc2136:0.1.0") ||
		!strings.Contains(adi.Steps.Diff.Patch, "ghcr.io/a-h-i/autark8s/adi-driver-route53:0.2.0") ||
		!strings.Contains(adi.Steps.Diff.Patch, "ENC[AES256_GCM,...]") {
		t.Fatalf("expected both ADI driver images and redacted SOPS ciphertext in diff")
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
		{Kind: "HelmRelease", Name: "external-dns-main", Namespace: "external-dns"},
		{Kind: "Secret", Name: "adi-bridge-tsig", Namespace: "cert-manager"},
		{Kind: "Secret", Name: "adi-bridge-tsig", Namespace: "external-dns"},
		{Kind: "Secret", Name: "dns-bind", Namespace: "external-dns"},
		{Kind: "Secret", Name: "dns-main", Namespace: "external-dns"},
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

func TestApplySetupHandlesNullYAML(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "empty.yaml")
	if err := os.WriteFile(target, []byte("null\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := applySetup(dir, ScenarioSetup{YAMLMerge: map[string]map[string]any{"empty.yaml": {"dns": "ok"}}}); err != nil {
		t.Fatalf("applySetup on null YAML failed: %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "dns: ok") {
		t.Fatalf("expected merged key, got: %s", got)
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

func TestSOPSExcerptAndFilenameDetection(t *testing.T) {
	if isSOPSFile(".sops.yaml") || isSOPSFile("sub/.sops.yml") {
		t.Fatalf("expected .sops.yaml config basename to be excluded")
	}
	if !isSOPSFile("kubernetes/ci/controllers/adi-bridge-tsig.sops.yaml") {
		t.Fatalf("expected *.sops.yaml secret to match")
	}
	if _, err := formatSOPSExcerpt([]byte("apiVersion: v1\nkind: Secret\n")); err == nil {
		t.Fatalf("expected error when sops metadata block is missing")
	}
	if _, err := formatSOPSExcerpt([]byte("apiVersion: v1\nkind: Secret\nstringData:\n  k: plaintext\nsops:\n  version: 3.13.3\n")); err == nil {
		t.Fatalf("expected error when no encrypted scalars are present")
	}
	in := []byte("apiVersion: v1\nkind: Secret\nstringData:\n  nested:\n    a: ENC[AES256_GCM,data:abc,type:str]\n  list:\n    - ENC[AES256_GCM,data:def,type:str]\nsops:\n  lastmodified: '2026-12-20T00:00:00Z'\n")
	out, err := formatSOPSExcerpt(in)
	if err != nil {
		t.Fatalf("formatSOPSExcerpt failed: %v", err)
	}
	if strings.Contains(out, "data:abc") || strings.Contains(out, "data:def") || strings.Contains(out, "lastmodified") {
		t.Fatalf("expected encrypted values and sops metadata to be redacted, got:\n%s", out)
	}
	if strings.Count(out, "ENC[AES256_GCM,...]") != 2 {
		t.Fatalf("expected 2 redacted scalars, got:\n%s", out)
	}
	if out, err := formatSOPSExcerpt(slices.Concat(in, []byte("---\n"), in)); err == nil || err.Error() != "expected one YAML document" || out != "" {
		t.Fatalf("two documents: got %q, %v", out, err)
	}
}

func TestCollectKustomizationResourcesSkipsPatchesAndUnreferencedDirs(t *testing.T) {
	dir := t.TempDir()
	mustWrite := func(rel, content string) {
		t.Helper()
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("kustomization.yaml", "apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources:\n  - base.yaml\npatches:\n  - path: patch.yaml\nconfigMapGenerator:\n  - name: cfg\n    namespace: app\n")
	mustWrite("base.yaml", "apiVersion: v1\nkind: Namespace\nmetadata:\n  name: app\n---\napiVersion: apiextensions.k8s.io/v1\nkind: CustomResourceDefinition\nmetadata:\n  name: widgets.example.com\n---\napiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: web\n  namespace: app\n")
	mustWrite("patch.yaml", "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: patch-only\n  namespace: app\n")
	mustWrite("unreferenced/extra.yaml", "apiVersion: v1\nkind: Service\nmetadata:\n  name: stray\n  namespace: app\n")

	out := map[ResourceInfo]bool{}
	if err := collectKustomizationResources(dir, "-prod", out, map[string]bool{}); err != nil {
		t.Fatalf("collectKustomizationResources failed: %v", err)
	}
	for _, want := range []ResourceInfo{
		{Kind: "Namespace", Name: "app"},
		{Kind: "CustomResourceDefinition", Name: "widgets.example.com"},
		{Kind: "Deployment", Name: "web-prod", Namespace: "app"},
		{Kind: "ConfigMap", Name: "cfg-prod", Namespace: "app"},
	} {
		if !out[want] {
			t.Fatalf("missing expected resource %+v in %+v", want, out)
		}
	}
	if len(out) != 4 {
		t.Fatalf("expected exactly 4 resources (patches and unreferenced dirs skipped), got %+v", out)
	}
	if got := clusterLayer("kubernetes/ci/controllers/generated", "ci"); got != "controllers" {
		t.Fatalf("expected layer controllers, got %q", got)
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
		Args:      []string{"cluster", "component", "add", "production", "app:forgejo", "--apply"},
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

func TestLaterVersionsAreThoseAfterThePinnedRelease(t *testing.T) {
	tags := []string{"v0.3.0", "v0.2.3", "v0.2.4"}
	for pin, want := range map[string][]string{
		"v0.2.3":      {"v0.2.4", "v0.3.0"},
		"v0.3.0-rc.1": {"v0.3.0"},
		"v0.3.0":      nil,
	} {
		at, later, err := laterVersions([]byte("[tools.autark8s]\nversion = \""+pin+"\"\n"), tags)
		if err != nil || at != pin || !slices.Equal(later, want) {
			t.Errorf("pin %s: got %q, %v, %v; want %v", pin, at, later, err, want)
		}
	}
}

func hasResourceKind(resources []ResourceInfo, kind string) bool {
	return slices.ContainsFunc(resources, func(r ResourceInfo) bool { return r.Kind == kind })
}
