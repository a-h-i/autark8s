// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package entail

import (
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/trustroots/trustrootstest"
)

const node = `cp: { host: h3, storage_pool: images }`

var twoProviders = []DNSProvider{
	{Name: "main", Driver: "rfc2136", Version: "0.1.0", Settings: map[string]any{"server": "192.0.2.53"}, Zones: []string{"infra.example.com", "apps.example.com"}, Names: []string{"t.infra.example.com", "apps.example.com"}},
	{Name: "aws", Driver: "route53", Version: "0.1.2", Zones: []string{"shop.example.org"}, Names: []string{"shop.example.org"}},
}

// dnsProject is a project whose cluster t has its own kustomizations, the platform's manifests and a writer file for
// each provider named.
func dnsProject(t *testing.T, writers ...string) string {
	t.Helper()
	root := newProject(t, node)
	write(t, root, ownFile, "kind: Kustomization\nresources: []\n")
	write(t, root, "kubernetes/t/configs/kustomization.yaml", "kind: Kustomization\nresources: []\n")
	platform, err := filepath.Abs("../../../kubernetes")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(platform, filepath.Join(root, "kubernetes", "autark8s")); err != nil {
		t.Fatal(err)
	}
	for _, p := range writers {
		write(t, root, "kubernetes/t/controllers/dns-"+p+".sops.yaml", fmt.Sprintf("apiVersion: v1\nkind: Secret\nmetadata: { name: dns-%s, namespace: external-dns }\n", p))
	}
	// The TSIG keys in clear, so that sync has none to add: tsig_test.go covers how sops makes them.
	for layer, namespace := range map[string]string{"controllers": "external-dns", "configs": "cert-manager"} {
		write(t, root, "kubernetes/t/"+layer+"/"+TSIGFile, "apiVersion: v1\nkind: Secret\nmetadata: { name: adi-bridge-tsig, namespace: "+namespace+" }\nstringData: { main: k, aws: k }\n")
	}
	return root
}

func syncDNS(t *testing.T, root string, providers []DNSProvider) Plan {
	t.Helper()
	p, err := forCluster(root, "t", providers)
	if err != nil {
		t.Fatal(err)
	}
	writePlan(t, root, p)
	return p
}

// build runs kustomize on a folder of the project.
func build(t *testing.T, root, folder string) string {
	t.Helper()
	if _, err := exec.LookPath("kustomize"); err != nil {
		t.Skip("kustomize is not installed")
	}
	out, err := exec.Command("kustomize", "build", filepath.Join(root, folder)).CombinedOutput()
	if err != nil {
		t.Fatalf("kustomize build %s: %v\n%s", folder, err, out)
	}
	return string(out)
}

type object struct {
	Kind     string `yaml:"kind"`
	Metadata struct {
		Name        string            `yaml:"name"`
		Annotations map[string]string `yaml:"annotations"`
	} `yaml:"metadata"`
	Spec map[string]any `yaml:"spec"`
}

func find(t *testing.T, docs []object, kind, name string) object {
	t.Helper()
	for _, d := range docs {
		if d.Kind == kind && d.Metadata.Name == name {
			return d
		}
	}
	t.Fatalf("no %s %s", kind, name)
	return object{}
}

func TestTwoDNSProvidersBuildABridgeAnExternalDNSEachAndASolverEach(t *testing.T) {
	root := dnsProject(t, "main", "aws")
	p := syncDNS(t, root, twoProviders)
	if len(p.Unwritten) != 0 {
		t.Fatalf("unwritten %v", p.Unwritten)
	}
	for _, want := range []string{"generated", TSIGFile, "dns-main.sops.yaml", "dns-aws.sops.yaml"} {
		if !strings.Contains(read(t, root, ownFile), "- "+want+"\n") {
			t.Errorf("the controllers' kustomization doesn't list %s:\n%s", want, read(t, root, ownFile))
		}
	}

	// main's cluster shares infra.example.com: the bridge serves the zone, and external-dns and the solver only t's names.
	if config := read(t, root, "kubernetes/t/controllers/generated/bridge.yaml"); !strings.Contains(config, "zones:\n      - infra.example.com\n      - apps.example.com\n") {
		t.Errorf("bridge.yaml doesn't serve main's zones:\n%s", config)
	}
	controllers := documents[object](t, build(t, root, "kubernetes/t/controllers"))
	var configMap string
	for _, d := range controllers {
		if d.Kind == "ConfigMap" && strings.HasPrefix(d.Metadata.Name, "adi-bridge-") {
			configMap = d.Metadata.Name
			if d.Metadata.Annotations["kustomize.toolkit.fluxcd.io/substitute"] != "disabled" {
				t.Errorf("Flux substitutes in %s, whose name hashes it as written", configMap)
			}
		}
	}
	if configMap == "" {
		t.Fatal("no ConfigMap adi-bridge-<hash>")
	}
	for _, c := range []struct{ provider, image, zones string }{
		{"main", "ghcr.io/a-h-i/autark8s/adi-driver-rfc2136:0.1.0", "t.infra.example.com apps.example.com"},
		{"aws", "ghcr.io/a-h-i/autark8s/adi-driver-route53:0.1.2", "shop.example.org"},
	} {
		release := find(t, controllers, "HelmRelease", "external-dns-"+c.provider)
		values := fmt.Sprint(release.Spec["values"])
		for _, want := range []string{"name:driver-" + c.provider, "image:" + c.image, "--provider=" + c.provider, "name:" + configMap, "secretName:dns-" + c.provider,
			"domainFilters:[" + c.zones + "]", "txtOwnerId:${CLUSTER_NAME}-" + c.provider, "txtPrefix:_%{record_type}-owner.", "--txt-wildcard-replacement=_wildcard"} {
			if !strings.Contains(values, want) {
				t.Errorf("external-dns-%s's values lack %s: %s", c.provider, want, values)
			}
		}
	}
	bridge := fmt.Sprint(find(t, controllers, "Deployment", "adi-bridge").Spec)
	for _, want := range []string{"name:driver-aws", "name:driver-main", "command:[/usr/local/bin/autark8s-dns-rfc2136]", "args:[serve --socket /run/adi/main/adi.sock]", "command:[/usr/local/bin/autark8s-dns-rfc2136 probe --socket /run/adi/main/adi.sock]", "mountPath:/etc/adi-bridge/writers/aws", "secretName:dns-main", "name:" + configMap} {
		if !strings.Contains(bridge, want) {
			t.Errorf("the bridge lacks %s: %s", want, bridge)
		}
	}

	configs := documents[object](t, build(t, root, "kubernetes/t/configs"))
	solvers := fmt.Sprint(find(t, configs, "ClusterIssuer", "letsencrypt-dns01").Spec)
	for _, want := range []string{"dnsZones:[shop.example.org]", "tsigKeyName:aws", "dnsZones:[t.infra.example.com apps.example.com]", "tsigKeyName:main", "key:main name:adi-bridge-tsig", "server:https://acme-v02.api.letsencrypt.org/directory", "email:admin@example.com", "privateKeySecretRef:map[name:letsencrypt-dns01-account]"} {
		if !strings.Contains(solvers, want) {
			t.Errorf("the issuer lacks %s: %s", want, solvers)
		}
	}
	if again, _ := forCluster(root, "t", twoProviders); len(again.Changes) != 0 {
		t.Errorf("a second sync changes %v", changes(again))
	}
}

func setIssuers(t *testing.T, root string, issuers string) {
	t.Helper()
	setCluster(t, root, "telemetry: { signals: [metrics, logs, audit] }\n"+issuers, node)
}

func TestMultipleAndCustomACMEIssuersRenderInNameOrderAndRemoveLegacyPatch(t *testing.T) {
	root := dnsProject(t, "main", "aws")
	setIssuers(t, root, "certificates: { issuers: [staging, company-ca] }\n")
	write(t, root, "autark8s.yaml", settingsHead+"dns: { infra: { zone: infra.example.com } }\n"+
		"certificates:\n"+
		"  issuers:\n"+
		"    staging:\n"+
		"      acme:\n"+
		"        server: https://acme-staging-v02.api.letsencrypt.org/directory\n"+
		"        email: ops@example.com\n"+
		"        challenge: dns01\n"+
		"    company-ca:\n"+
		"      acme:\n"+
		"        server: https://acme.corp.internal:8443/acme/acme/directory\n"+
		"        challenge: dns01\n")
	write(t, root, "kubernetes/t/configs/generated/clusterissuer-patch.yaml", "legacy\n")
	p := syncDNS(t, root, twoProviders)
	if !slices.Contains(changes(p), "remove t/configs/generated/clusterissuer-patch.yaml") {
		t.Fatalf("legacy patch not removed: %v", changes(p))
	}
	if _, err := os.Stat(filepath.Join(root, "kubernetes/t/configs/generated/clusterissuer-patch.yaml")); err == nil {
		t.Error("legacy clusterissuer-patch.yaml still exists")
	}
	raw := read(t, root, "kubernetes/t/configs/generated/clusterissuers.yaml")
	if strings.Contains(raw, "email: \"\"") || strings.Contains(raw, "&") || strings.Contains(raw, "*") {
		t.Errorf("unexpected empty email or YAML anchor in clusterissuers.yaml:\n%s", raw)
	}
	issuers := documents[object](t, raw)
	if len(issuers) != 2 || issuers[0].Metadata.Name != "company-ca" || issuers[1].Metadata.Name != "staging" {
		t.Fatalf("expected [company-ca staging], got %+v", issuers)
	}
	if acme := issuers[0].Spec["acme"].(map[string]any); acme["server"] != "https://acme.corp.internal:8443/acme/acme/directory" {
		t.Errorf("company-ca server = %v", acme["server"])
	} else if _, hasEmail := acme["email"]; hasEmail {
		t.Errorf("company-ca should omit email, got %v", acme["email"])
	} else if ref := acme["privateKeySecretRef"].(map[string]any); ref["name"] != "company-ca-account" {
		t.Errorf("company-ca privateKeySecretRef = %v", ref)
	}
	if acme := issuers[1].Spec["acme"].(map[string]any); acme["email"] != "ops@example.com" || acme["privateKeySecretRef"].(map[string]any)["name"] != "staging-account" {
		t.Errorf("staging acme = %v", acme)
	}
	if vars := read(t, root, varsFile); strings.Contains(vars, "ACME_EMAIL") {
		t.Errorf("cluster-vars.yaml should omit ACME_EMAIL when letsencrypt-dns01 is absent:\n%s", vars)
	}
	configs := documents[object](t, build(t, root, "kubernetes/t/configs"))
	find(t, configs, "ClusterIssuer", "company-ca")
	find(t, configs, "ClusterIssuer", "staging")
	find(t, configs, "CiliumNetworkPolicy", "cert-manager-to-adi-bridge")
}

func TestPrivateACMEIssuerWithTwoCARootsRendersCABundleWithoutTrustManager(t *testing.T) {
	a, b := trustrootstest.Certificate(t, "ca-a"), trustrootstest.Certificate(t, "ca-b")
	root := dnsProject(t, "main")
	setIssuers(t, root, "certificates: { issuers: [company-ca] }\n")
	write(t, root, "trust/a.pem", a)
	write(t, root, "trust/b.pem", b)
	write(t, root, "autark8s.yaml", settingsHead+"dns: { infra: { zone: infra.example.com } }\n"+
		"certificates:\n"+
		"  issuers:\n"+
		"    company-ca:\n"+
		"      acme:\n"+
		"        server: https://acme.corp.internal:8443/acme/acme/directory\n"+
		"        ca_roots: [trust/b.pem, trust/a.pem]\n"+
		"        challenge: dns01\n")

	syncDNS(t, root, twoProviders[:1])

	raw := read(t, root, "kubernetes/t/configs/generated/clusterissuers.yaml")
	issuers := documents[object](t, raw)
	if len(issuers) != 1 || issuers[0].Metadata.Name != "company-ca" {
		t.Fatalf("got issuers %+v", issuers)
	}
	want := base64.StdEncoding.EncodeToString([]byte(b + a))
	if got := issuers[0].Spec["acme"].(map[string]any)["caBundle"]; got != want {
		t.Errorf("caBundle mismatch:\ngot:  %v\nwant: %s", got, want)
	}
	if controllers := build(t, root, "kubernetes/t/controllers"); strings.Contains(controllers, "trust-manager") {
		t.Errorf("controllers unexpectedly includes trust-manager:\n%s", controllers)
	}
}

func TestAliasedCARootsSetsCABundleOnlyOnOptInIssuer(t *testing.T) {
	ca := trustrootstest.Certificate(t, "corp-ca")
	root := dnsProject(t, "main")
	setIssuers(t, root, "certificates: { issuers: [company-ca, letsencrypt-dns01] }\n")
	write(t, root, "trust/corp.pem", ca)
	write(t, root, "autark8s.yaml", settingsHead+"dns: { infra: { zone: infra.example.com } }\n"+
		"trust:\n"+
		"  roots: &roots\n"+
		"    - trust/corp.pem\n"+
		"certificates:\n"+
		"  issuers:\n"+
		"    company-ca:\n"+
		"      acme:\n"+
		"        server: https://acme.corp.internal:8443/acme/acme/directory\n"+
		"        ca_roots: *roots\n"+
		"        challenge: dns01\n"+
		"    letsencrypt-dns01:\n"+
		"      acme:\n"+
		"        server: https://acme-v02.api.letsencrypt.org/directory\n"+
		"        email: admin@example.com\n"+
		"        challenge: dns01\n")

	syncDNS(t, root, twoProviders[:1])

	configs := documents[object](t, build(t, root, "kubernetes/t/configs"))
	corp := find(t, configs, "ClusterIssuer", "company-ca").Spec["acme"].(map[string]any)
	want := base64.StdEncoding.EncodeToString([]byte(ca))
	if corp["caBundle"] != want {
		t.Errorf("company-ca caBundle = %v, want %s", corp["caBundle"], want)
	}
	le := find(t, configs, "ClusterIssuer", "letsencrypt-dns01").Spec["acme"].(map[string]any)
	if _, hasCABundle := le["caBundle"]; hasCABundle {
		t.Errorf("letsencrypt-dns01 unexpectedly set caBundle: %v", le["caBundle"])
	}
}

func TestDNSWritersWithoutCertificatesOmitSolversAndKeepGeneratedEmpty(t *testing.T) {
	for name, configsListed := range map[string]bool{"unlisted": false, "listed": true} {
		t.Run(name, func(t *testing.T) {
			root := newProject(t, node)
			setIssuers(t, root, "")
			write(t, root, "autark8s.yaml", settingsHead+"dns: { infra: { zone: infra.example.com } }\n")
			write(t, root, ownFile, "kind: Kustomization\nresources: []\n")
			configsBody := "kind: Kustomization\nresources: []\n"
			if configsListed {
				configsBody = "kind: Kustomization\nresources:\n  - generated\n"
			}
			write(t, root, "kubernetes/t/configs/kustomization.yaml", configsBody)
			platform, err := filepath.Abs("../../../kubernetes")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(platform, filepath.Join(root, "kubernetes", "autark8s")); err != nil {
				t.Fatal(err)
			}
			write(t, root, "kubernetes/t/controllers/dns-main.sops.yaml", "apiVersion: v1\nkind: Secret\nmetadata: { name: dns-main, namespace: external-dns }\n")
			write(t, root, "kubernetes/t/configs/generated/clusterissuers.yaml", "stale\n")
			write(t, root, "kubernetes/t/configs/generated/clusterissuer-patch.yaml", "legacy\n")

			syncDNS(t, root, twoProviders[:1])

			controllers := documents[object](t, build(t, root, "kubernetes/t/controllers"))
			find(t, controllers, "HelmRelease", "external-dns-main")
			if slices.ContainsFunc(controllers, func(d object) bool { return d.Kind == "Deployment" && d.Metadata.Name == "adi-bridge" }) {
				t.Error("controllers should not deploy standalone adi-bridge without ACME issuers")
			}
			if strings.Contains(read(t, root, ownFile), TSIGFile) {
				t.Errorf("controllers should not add %s without ACME issuers:\n%s", TSIGFile, read(t, root, ownFile))
			}
			for _, absent := range []string{
				"kubernetes/t/controllers/generated/adi-bridge-patch.yaml",
				"kubernetes/t/controllers/" + TSIGFile,
				"kubernetes/t/configs/" + TSIGFile,
				"kubernetes/t/configs/generated/clusterissuers.yaml",
				"kubernetes/t/configs/generated/clusterissuer-patch.yaml",
			} {
				if _, err := os.Stat(filepath.Join(root, absent)); err == nil {
					t.Errorf("expected %s to be absent", absent)
				}
			}
			genPath := filepath.Join(root, "kubernetes/t/configs/generated/kustomization.yaml")
			if configsListed {
				got := read(t, root, "kubernetes/t/configs/generated/kustomization.yaml")
				if !strings.Contains(got, "resources: []\n") {
					t.Errorf("expected empty resources in configs/generated/kustomization.yaml:\n%s", got)
				}
				if out := build(t, root, "kubernetes/t/configs"); strings.Contains(out, "ClusterIssuer") {
					t.Errorf("configs should contain no ClusterIssuer:\n%s", out)
				}
			} else if _, err := os.Stat(genPath); err == nil {
				t.Error("expected configs/generated/kustomization.yaml to be absent when unlisted")
			}
		})
	}
}

func TestADNSProviderWithoutItsWriterFileIsLeftOut(t *testing.T) {
	root := dnsProject(t, "main")
	p := syncDNS(t, root, twoProviders)
	if !slices.Equal(p.Unwritten, []string{"aws"}) {
		t.Fatalf("unwritten %v", p.Unwritten)
	}
	if _, err := os.Stat(filepath.Join(root, "kubernetes/t/controllers/generated/external-dns-aws")); err == nil {
		t.Error("aws has an external-dns")
	}
}

type podContainer struct {
	Name         string `yaml:"name"`
	VolumeMounts []struct {
		Name      string `yaml:"name"`
		MountPath string `yaml:"mountPath"`
	} `yaml:"volumeMounts"`
}

type workload struct {
	Kind     string `yaml:"kind"`
	Metadata struct {
		Name string `yaml:"name"`
	} `yaml:"metadata"`
	Spec struct {
		Template struct {
			Spec struct {
				InitContainers []podContainer `yaml:"initContainers"`
				Containers     []podContainer `yaml:"containers"`
				Volumes        []struct {
					Name     string         `yaml:"name"`
					EmptyDir map[string]any `yaml:"emptyDir"`
				} `yaml:"volumes"`
			} `yaml:"spec"`
		} `yaml:"template"`
	} `yaml:"spec"`
}

func TestNoDriverMountsAnotherProvidersSocketFolder(t *testing.T) {
	root := dnsProject(t, "main", "aws")
	syncDNS(t, root, twoProviders)
	var pod workload
	for _, d := range documents[workload](t, build(t, root, "kubernetes/t/controllers")) {
		if d.Kind == "Deployment" && d.Metadata.Name == "adi-bridge" {
			pod = d
		}
	}
	spec := pod.Spec.Template.Spec
	if len(spec.InitContainers) != 2 {
		t.Fatalf("the bridge has %d drivers, not 2", len(spec.InitContainers))
	}
	folders := map[string]bool{}
	for _, v := range spec.Volumes {
		if v.EmptyDir != nil {
			folders[v.Name] = true
		}
	}
	mountedBy := map[string][]string{}
	for _, c := range spec.InitContainers {
		for _, m := range c.VolumeMounts {
			if folders[m.Name] {
				mountedBy[m.Name] = append(mountedBy[m.Name], c.Name)
				if want := "/run/adi/" + strings.TrimPrefix(c.Name, "driver-"); m.MountPath != want {
					t.Errorf("%s mounts %s at %s, not %s", c.Name, m.Name, m.MountPath, want)
				}
			}
		}
	}
	for folder, drivers := range mountedBy {
		if len(drivers) != 1 {
			t.Errorf("the drivers %v share the folder %s", drivers, folder)
		}
	}
	if len(mountedBy) != 2 {
		t.Errorf("the drivers mount %v, not a socket folder each", mountedBy)
	}
	mounted := 0
	for _, m := range spec.Containers[0].VolumeMounts {
		if folders[m.Name] {
			mounted++
		}
	}
	if mounted != 2 {
		t.Errorf("the bridge mounts %d socket folders, not 2", mounted)
	}
}

func TestADriverBesideExternalDNSGetsNoServiceAccountToken(t *testing.T) {
	root := dnsProject(t, "main")
	syncDNS(t, root, twoProviders[:1])
	type release struct {
		Kind     string `yaml:"kind"`
		Metadata struct {
			Name string `yaml:"name"`
		} `yaml:"metadata"`
		Spec struct {
			Values struct {
				InitContainers []podContainer `yaml:"initContainers"`
				ExtraVolumes   []struct {
					Name     string         `yaml:"name"`
					EmptyDir map[string]any `yaml:"emptyDir"`
				} `yaml:"extraVolumes"`
			} `yaml:"values"`
		} `yaml:"spec"`
	}
	var values *release
	for _, d := range documents[release](t, build(t, root, "kubernetes/t/controllers")) {
		if d.Kind == "HelmRelease" && d.Metadata.Name == "external-dns-main" {
			values = &d
		}
	}
	if values == nil {
		t.Fatal("no HelmRelease external-dns-main")
	}
	drivers := values.Spec.Values.InitContainers
	if len(drivers) != 1 {
		t.Fatalf("external-dns has %d drivers, not 1", len(drivers))
	}
	var over string
	for _, m := range drivers[0].VolumeMounts {
		if m.MountPath == "/var/run/secrets/kubernetes.io/serviceaccount" {
			over = m.Name
		}
	}
	if over == "" {
		t.Fatalf("%s mounts nothing where Kubernetes puts the ServiceAccount token, so it gets the token: %v", drivers[0].Name, drivers[0].VolumeMounts)
	}
	for _, v := range values.Spec.Values.ExtraVolumes {
		if v.Name == over && v.EmptyDir != nil {
			return
		}
	}
	t.Errorf("the volume %s over the token's folder is not an empty folder of the pod", over)
}

func TestAProviderTheClusterNoLongerWritesToLosesItsExternalDNS(t *testing.T) {
	root := dnsProject(t, "main", "aws")
	syncDNS(t, root, twoProviders)
	p := syncDNS(t, root, twoProviders[:1])
	for _, want := range []string{"remove t/controllers/generated/external-dns-aws/kustomization.yaml", "remove t/controllers/generated/external-dns-aws/helmrelease-patch.yaml"} {
		if !slices.Contains(changes(p), want) {
			t.Errorf("no %q in %v", want, changes(p))
		}
	}
	none := syncDNS(t, root, nil)
	if slices.ContainsFunc(none.Changes, func(c Change) bool {
		return c.Action != Remove && !strings.HasSuffix(c.Path, "generated/kustomization.yaml")
	}) {
		t.Errorf("a cluster with no providers keeps DNS files: %v", changes(none))
	}
	if out := build(t, root, "kubernetes/t/configs"); strings.Contains(out, "ClusterIssuer") {
		t.Errorf("a cluster with no providers keeps its DNS-01 issuer:\n%s", out)
	}
	if out := build(t, root, "kubernetes/t/controllers"); !strings.Contains(out, "kind: Namespace\n") || !strings.Contains(out, "  name: external-dns\n") || strings.Contains(out, "HelmRelease") {
		t.Errorf("with its Secrets still listed, the cluster keeps the namespace external-dns and no external-dns:\n%s", out)
	}
	if again, _ := forCluster(root, "t", nil); len(again.Changes) != 0 {
		t.Errorf("a second sync changes %v", changes(again))
	}
}

func TestAClusterWithNoProviderKeepsTheNamespaceOfAWriterFileItStillLists(t *testing.T) {
	root := dnsProject(t, "main")
	setIssuers(t, root, "")
	syncDNS(t, root, twoProviders[:1])
	syncDNS(t, root, nil)
	out := build(t, root, "kubernetes/t/controllers")
	if !strings.Contains(out, "kind: Namespace\n") || !strings.Contains(out, "  name: external-dns\n") {
		t.Errorf("the writer's Secret has no namespace:\n%s", out)
	}
}

// statesProviders states the DNS providers in the project file of dnsProject.
func statesProviders(t *testing.T, root string, names ...string) {
	t.Helper()
	providers := "dns:\n  infra: { zone: infra.example.com }\n  providers:\n"
	for _, name := range names {
		providers += "    " + name + ": { driver: fake, credentials: dns/" + name + ".sops.yaml }\n"
	}
	settings := read(t, root, "autark8s.yaml")
	if is := strings.Replace(settings, "dns: { infra: { zone: infra.example.com } }\n", providers, 1); is != settings {
		write(t, root, "autark8s.yaml", is)
		return
	}
	t.Fatalf("no dns to change in:\n%s", settings)
}

func TestAWriterFileThatIsGoneTakesItsLineAndItsExternalDNSAlong(t *testing.T) {
	root := dnsProject(t, "main", "aws")
	statesProviders(t, root, "main", "aws")
	syncDNS(t, root, twoProviders)
	write(t, root, ownFile, read(t, root, ownFile)+"  - extra.yaml\n")
	write(t, root, "kubernetes/t/controllers/extra.yaml", "apiVersion: v1\nkind: ConfigMap\nmetadata: { name: extra }\n")
	if err := os.Remove(filepath.Join(root, "kubernetes/t/controllers/dns-aws.sops.yaml")); err != nil {
		t.Fatal(err)
	}
	p := syncDNS(t, root, twoProviders)
	if want := []string{"shop.example.org"}; !slices.Equal(p.StoppedDNS, want) {
		t.Errorf("stops %v, want %v", p.StoppedDNS, want)
	}
	if !slices.Contains(changes(p), "change t/controllers/kustomization.yaml") {
		t.Errorf("the plan does not name the list it changes: %v", changes(p))
	}
	if own := read(t, root, ownFile); strings.Contains(own, "dns-aws") || strings.Contains(own, "write aws with") || !strings.Contains(own, "- dns-main.sops.yaml") || !strings.Contains(own, "- extra.yaml") {
		t.Errorf("the line of dns-aws.sops.yaml alone should go:\n%s", own)
	}
	if out := build(t, root, "kubernetes/t/controllers"); strings.Contains(out, "dns-aws") || !strings.Contains(out, "secretName: dns-main") {
		t.Errorf("the build should need the Secret of main alone:\n%s", out)
	}
	if again, err := forCluster(root, "t", twoProviders); err != nil || len(again.Changes) != 0 || len(again.StoppedDNS) != 0 {
		t.Errorf("a second sync changes %v and stops %v: %v", changes(again), again.StoppedDNS, err)
	}
}

func TestNamesThatStopAreThoseNoExternalDNSWritesAnyMore(t *testing.T) {
	main, aws := twoProviders[0], twoProviders[1]
	fewer, moved := main, aws
	fewer.Names = []string{"t.infra.example.com"}
	moved.Names = []string{"shop.example.org", "example.com"}
	for name, c := range map[string]struct {
		to   []DNSProvider
		want []string
	}{
		"one zone of several":              {[]DNSProvider{fewer, aws}, []string{"apps.example.com"}},
		"names that another provider gets": {[]DNSProvider{moved}, nil},
		"no zone at all":                   {nil, []string{"shop.example.org", "t.infra.example.com", "apps.example.com"}},
	} {
		t.Run(name, func(t *testing.T) {
			root := dnsProject(t, "main", "aws")
			syncDNS(t, root, twoProviders)
			p, err := forCluster(root, "t", c.to)
			if err != nil || !slices.Equal(p.StoppedDNS, c.want) {
				t.Errorf("stops %v, want %v: %v", p.StoppedDNS, c.want, err)
			}
		})
	}
}

func TestAZoneUnderAnothersStopsWithItsOwnWriter(t *testing.T) {
	root := dnsProject(t, "main", "aws")
	statesProviders(t, root, "main", "aws")
	nested := []DNSProvider{twoProviders[0], twoProviders[1]}
	nested[0].Zones, nested[0].Names = []string{"example.org"}, []string{"example.org"}
	syncDNS(t, root, nested)
	if err := os.Remove(filepath.Join(root, "kubernetes/t/controllers/dns-aws.sops.yaml")); err != nil {
		t.Fatal(err)
	}
	if p := syncDNS(t, root, nested); !slices.Equal(p.StoppedDNS, []string{"shop.example.org"}) {
		t.Errorf("stops %v, want shop.example.org, which main leaves to aws", p.StoppedDNS)
	}
}

func TestDNSRefusesAMissingFileTheClusterListsForNoProviderOfTheProject(t *testing.T) {
	root := dnsProject(t, "main")
	statesProviders(t, root, "main")
	write(t, root, ownFile, "kind: Kustomization\nresources: [dns-resolver.sops.yaml]\n")
	_, err := forCluster(root, "t", twoProviders[:1])
	if err == nil || !strings.Contains(err.Error(), "kubernetes/t/controllers/kustomization.yaml lists dns-resolver.sops.yaml, which doesn't exist") {
		t.Fatalf("got %v", err)
	}
}

func TestDNSRefusesRetiredV01EntriesWithoutWriterOrACMEIssuers(t *testing.T) {
	for name, tc := range map[string]struct{ file, line, list, entry string }{
		"external-dns": {
			ownFile,
			"resources:\n  - ../../autark8s/controllers/external-dns\n",
			"resources",
			"../../autark8s/controllers/external-dns",
		},
		"external-dns provider": {
			ownFile,
			"components:\n  - ../../autark8s/controllers/external-dns/provider/route53\n",
			"components",
			"../../autark8s/controllers/external-dns/provider/route53",
		},
		"letsencrypt-dns01": {
			"kubernetes/t/configs/kustomization.yaml",
			"resources:\n  - ../../autark8s/configs/letsencrypt-dns01\n",
			"resources",
			"../../autark8s/configs/letsencrypt-dns01",
		},
		"letsencrypt-dns01 provider": {
			"kubernetes/t/configs/kustomization.yaml",
			"components:\n  - ../../autark8s/configs/letsencrypt-dns01/provider/azure-dns\n",
			"components",
			"../../autark8s/configs/letsencrypt-dns01/provider/azure-dns",
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := newProject(t, node)
			write(t, root, "autark8s.yaml", settingsHead+"dns: { infra: { zone: infra.example.com } }\n")
			write(t, root, ownFile, "kind: Kustomization\nresources: []\n")
			write(t, root, "kubernetes/t/configs/kustomization.yaml", "kind: Kustomization\nresources: []\n")
			write(t, root, tc.file, "kind: Kustomization\n"+tc.line)
			_, err := forCluster(root, "t", nil)
			if err == nil {
				t.Fatalf("%s: expected refusal for retired v0.1 entry %s", name, tc.entry)
			}
			msg := err.Error()
			for _, want := range []string{
				tc.file,
				tc.entry,
				tc.list,
				"v0.2",
				"https://autark8s.org/docs/v0.2/runbooks/move-a-cluster-off-dns-tf/",
				"autark8s cluster sync t --files-only",
			} {
				if !strings.Contains(msg, want) {
					t.Errorf("%s: refusal %q missing %q", name, msg, want)
				}
			}
		})
	}
}

func TestDNSRefusesThePlatformsADIBridgeInTheClustersOwnList(t *testing.T) {
	root := dnsProject(t, "main")
	write(t, root, ownFile, "kind: Kustomization\nresources:\n  - ../../autark8s/controllers/adi-bridge\n")
	_, err := forCluster(root, "t", twoProviders)
	if err == nil {
		t.Fatal("expected refusal for hand-listed adi-bridge")
	}
	want := "kubernetes/t/controllers/kustomization.yaml lists ../../autark8s/controllers/adi-bridge under resources, which the cluster's DNS providers in autark8s.yaml bring: remove it there, as generated lists it"
	if err.Error() != want {
		t.Errorf("got %q, want %q", err.Error(), want)
	}
}

func TestDNSRefusesADriverBuiltWithNoRelease(t *testing.T) {
	root := dnsProject(t, "main")
	for _, version := range []string{"dev", ""} {
		unreleased := []DNSProvider{twoProviders[0]}
		unreleased[0].Version = version
		_, err := forCluster(root, "t", unreleased)
		if want := fmt.Sprintf("the rfc2136 driver reports the version %q, whose image no cluster can pull", version); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want %s", err, want)
		}
	}
}

func TestDNSLeavesTheClustersOtherComponentsAlone(t *testing.T) {
	root := dnsProject(t, "main")
	write(t, root, ownFile, "kind: Kustomization\ncomponents:\n  - ../../autark8s/controllers/openbao/ours\n")
	if _, err := forCluster(root, "t", twoProviders); err != nil {
		t.Fatal(err)
	}
}

func TestDNSNamesTheConfigsFolderAClusterLacks(t *testing.T) {
	root := dnsProject(t, "main")
	if err := os.RemoveAll(filepath.Join(root, "kubernetes/t/configs")); err != nil {
		t.Fatal(err)
	}
	_, err := forCluster(root, "t", twoProviders)
	if err == nil || !strings.Contains(err.Error(), "no kubernetes/t/configs/kustomization.yaml: `autark8s cluster add` makes a cluster's Kubernetes folder") {
		t.Fatalf("got %v", err)
	}
}

func TestDNSRefusesADriverThePlatformDoesntPublishWithoutItsImage(t *testing.T) {
	root := dnsProject(t, "main")
	acme := []DNSProvider{twoProviders[0]}
	acme[0].Driver = "acme"
	_, err := forCluster(root, "t", acme)
	if err == nil || !strings.Contains(err.Error(), "dns.providers.main.image is missing: the platform publishes no image of the acme driver") {
		t.Fatalf("got %v", err)
	}
}

func TestADriversImageIsItsRepositoryTaggedWithItsVersion(t *testing.T) {
	root := dnsProject(t, "main")
	acme := []DNSProvider{twoProviders[0]}
	acme[0].Driver, acme[0].Image = "acme", "registry.example.com/acme/adi-driver-acme"
	syncDNS(t, root, acme)
	release := find(t, documents[object](t, build(t, root, "kubernetes/t/controllers")), "HelmRelease", "external-dns-main")
	if values := fmt.Sprint(release.Spec["values"]); !strings.Contains(values, "image:registry.example.com/acme/adi-driver-acme:0.1.0") {
		t.Errorf("external-dns-main's driver isn't the provider's image at its version: %s", values)
	}
}

func TestAnExternalDNSLeavesTheNamesOfAZoneUnderItsOwnAtAnotherProviderToThatProvider(t *testing.T) {
	root := dnsProject(t, "main", "aws")
	nested := []DNSProvider{
		{Name: "aws", Driver: "route53", Version: "0.1.2", Zones: []string{"example.com"}, Names: []string{"example.com"}},
		{Name: "main", Driver: "rfc2136", Version: "0.1.0", Zones: []string{"ci.example.com", "other.org"}, Names: []string{"t.ci.example.com", "other.org"}},
	}
	syncDNS(t, root, nested)
	controllers := documents[object](t, build(t, root, "kubernetes/t/controllers"))
	upper := fmt.Sprint(find(t, controllers, "HelmRelease", "external-dns-aws").Spec["values"])
	if !strings.Contains(upper, "domainFilters:[example.com]") || !strings.Contains(upper, "excludeDomains:[ci.example.com]") {
		t.Errorf("the upper zone's external-dns doesn't leave ci.example.com to the lower one: %s", upper)
	}
	if lower := fmt.Sprint(find(t, controllers, "HelmRelease", "external-dns-main").Spec["values"]); strings.Contains(lower, "excludeDomains") {
		t.Errorf("the lower zone's external-dns excludes names: %s", lower)
	}
}

func TestAnExternalDNSLeavesTheNamesOfALowerZoneToItsProviderBeforeThatProvidersWriterFileExists(t *testing.T) {
	root := dnsProject(t, "aws")
	nested := []DNSProvider{
		{Name: "aws", Driver: "route53", Version: "0.1.2", Zones: []string{"example.com"}, Names: []string{"example.com"}},
		{Name: "main", Driver: "rfc2136", Version: "0.1.0", Zones: []string{"ci.example.com"}, Names: []string{"ci.example.com"}},
	}
	p := syncDNS(t, root, nested)
	if !slices.Equal(p.Unwritten, []string{"main"}) {
		t.Fatalf("unwritten %v", p.Unwritten)
	}
	upper := fmt.Sprint(find(t, documents[object](t, build(t, root, "kubernetes/t/controllers")), "HelmRelease", "external-dns-aws").Spec["values"])
	if !strings.Contains(upper, "excludeDomains:[ci.example.com]") {
		t.Errorf("the upper zone's external-dns writes the names of a lower zone whose provider has no writer file yet: %s", upper)
	}
}

func TestSelectedSubsetOfACMEAndSelfSignedRendersInAlphabeticalOrder(t *testing.T) {
	root := dnsProject(t, "main", "aws")
	write(t, root, "autark8s.yaml", settingsHead+"dns: { infra: { zone: infra.example.com } }\n"+
		"certificates:\n"+
		"  issuers:\n"+
		"    letsencrypt-dns01:\n"+
		"      acme: { server: https://acme-v02.api.letsencrypt.org/directory, email: ops@example.com, challenge: dns01 }\n"+
		"    company-ca:\n"+
		"      acme: { server: https://acme.corp.internal:8443/acme/acme/directory, challenge: dns01 }\n")
	setIssuers(t, root, "certificates: { issuers: [selfsigned, company-ca] }\n")

	p := syncDNS(t, root, twoProviders)
	if !p.HasACMEIssuers || len(p.WaitingACMEIssuers) != 0 {
		t.Errorf("HasACMEIssuers=%v WaitingACMEIssuers=%v", p.HasACMEIssuers, p.WaitingACMEIssuers)
	}
	issuers := documents[object](t, read(t, root, "kubernetes/t/configs/generated/clusterissuers.yaml"))
	if len(issuers) != 2 || issuers[0].Metadata.Name != "company-ca" || issuers[1].Metadata.Name != "selfsigned" {
		t.Fatalf("expected [company-ca selfsigned], got %+v", issuers)
	}
	if _, ok := issuers[1].Spec["selfSigned"]; !ok {
		t.Errorf("selfsigned missing spec.selfSigned: %+v", issuers[1].Spec)
	}
	configs := documents[object](t, build(t, root, "kubernetes/t/configs"))
	find(t, configs, "ClusterIssuer", "company-ca")
	find(t, configs, "ClusterIssuer", "selfsigned")
	find(t, configs, "CiliumNetworkPolicy", "cert-manager-to-adi-bridge")
	controllers := documents[object](t, build(t, root, "kubernetes/t/controllers"))
	find(t, controllers, "Deployment", "adi-bridge")
}

func TestSelfSignedOnlyClusterRendersWithoutDNSWritersOrADIBridge(t *testing.T) {
	root := newProject(t, node)
	write(t, root, ownFile, "kind: Kustomization\nresources: []\n")
	write(t, root, "kubernetes/t/configs/kustomization.yaml", "kind: Kustomization\nresources: []\n")
	platform, err := filepath.Abs("../../../kubernetes")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(platform, filepath.Join(root, "kubernetes", "autark8s")); err != nil {
		t.Fatal(err)
	}
	setIssuers(t, root, "certificates: { issuers: [selfsigned] }\n")

	p := syncDNS(t, root, nil)
	if p.HasACMEIssuers || len(p.WaitingACMEIssuers) != 0 {
		t.Errorf("HasACMEIssuers=%v WaitingACMEIssuers=%v", p.HasACMEIssuers, p.WaitingACMEIssuers)
	}
	if !strings.Contains(read(t, root, "kubernetes/t/configs/kustomization.yaml"), "- generated\n") {
		t.Errorf("configs/kustomization.yaml missing generated:\n%s", read(t, root, "kubernetes/t/configs/kustomization.yaml"))
	}
	issuers := documents[object](t, read(t, root, "kubernetes/t/configs/generated/clusterissuers.yaml"))
	if len(issuers) != 1 || issuers[0].Metadata.Name != "selfsigned" {
		t.Fatalf("expected [selfsigned], got %+v", issuers)
	}
	if got := read(t, root, "kubernetes/t/configs/generated/kustomization.yaml"); strings.Contains(got, "provider/adi") {
		t.Errorf("unexpected ADI component:\n%s", got)
	}
	for _, absent := range []string{
		"kubernetes/t/controllers/generated/adi-bridge-patch.yaml",
		"kubernetes/t/controllers/" + TSIGFile,
		"kubernetes/t/configs/" + TSIGFile,
	} {
		if _, err := os.Stat(filepath.Join(root, absent)); err == nil {
			t.Errorf("expected %s to be absent", absent)
		}
	}
	if controllers := build(t, root, "kubernetes/t/controllers"); strings.Contains(controllers, "adi-bridge") {
		t.Errorf("controllers unexpectedly includes adi-bridge:\n%s", controllers)
	}
}

func TestOmittedOrEmptyCertificateIssuersRenderZeroIssuersAndKeepExternalDNS(t *testing.T) {
	for name, block := range map[string]string{
		"omitted": "",
		"empty":   "certificates: { issuers: [] }\n",
	} {
		t.Run(name, func(t *testing.T) {
			root := dnsProject(t, "main")
			// First render selfsigned to verify subsequent removal.
			setIssuers(t, root, "certificates: { issuers: [selfsigned] }\n")
			syncDNS(t, root, twoProviders[:1])

			setIssuers(t, root, block)
			p := syncDNS(t, root, twoProviders[:1])
			if p.HasACMEIssuers || len(p.WaitingACMEIssuers) != 0 {
				t.Errorf("HasACMEIssuers=%v WaitingACMEIssuers=%v", p.HasACMEIssuers, p.WaitingACMEIssuers)
			}
			for _, absent := range []string{
				"kubernetes/t/configs/generated/clusterissuers.yaml",
				"kubernetes/t/controllers/generated/adi-bridge-patch.yaml",
			} {
				if _, err := os.Stat(filepath.Join(root, absent)); err == nil {
					t.Errorf("expected %s to be absent", absent)
				}
			}
			controllers := documents[object](t, build(t, root, "kubernetes/t/controllers"))
			find(t, controllers, "HelmRelease", "external-dns-main")
			if slices.ContainsFunc(controllers, func(d object) bool { return d.Kind == "Deployment" && d.Metadata.Name == "adi-bridge" }) {
				t.Error("controllers unexpectedly includes adi-bridge")
			}
			if got := read(t, root, "kubernetes/t/configs/generated/kustomization.yaml"); !strings.Contains(got, "resources: []\n") || strings.Contains(got, "provider/adi") {
				t.Errorf("unexpected configs/generated/kustomization.yaml:\n%s", got)
			}
			if out := build(t, root, "kubernetes/t/configs"); strings.Contains(out, "ClusterIssuer") {
				t.Errorf("configs unexpectedly contains ClusterIssuer:\n%s", out)
			}
		})
	}
}

func TestSelectedACMEIssuerWaitsWithoutDNSProviderAndStillRendersSelfSigned(t *testing.T) {
	root := newProject(t, node)
	write(t, root, "kubernetes/t/configs/kustomization.yaml", "kind: Kustomization\nresources: []\n")
	setIssuers(t, root, "certificates: { issuers: [letsencrypt-dns01, selfsigned] }\n")

	p := syncDNS(t, root, nil)
	if !p.HasACMEIssuers {
		t.Error("expected HasACMEIssuers=true")
	}
	if !slices.Equal(p.WaitingACMEIssuers, []string{"letsencrypt-dns01"}) {
		t.Errorf("WaitingACMEIssuers = %v, want [letsencrypt-dns01]", p.WaitingACMEIssuers)
	}
	issuers := documents[object](t, read(t, root, "kubernetes/t/configs/generated/clusterissuers.yaml"))
	if len(issuers) != 1 || issuers[0].Metadata.Name != "selfsigned" {
		t.Fatalf("expected only [selfsigned], got %+v", issuers)
	}
}

func TestUnknownCertificateIssuerIsRefused(t *testing.T) {
	root := newProject(t, node)
	setIssuers(t, root, "certificates: { issuers: [unknown-ca] }\n")
	_, err := forCluster(root, "t", nil)
	if err == nil || !strings.Contains(err.Error(), "topology/clusters/t.yaml") || !strings.Contains(err.Error(), "unknown-ca") {
		t.Fatalf("got %v, want refusal naming topology/clusters/t.yaml and unknown-ca", err)
	}
}

func TestDNSRefusesLegacyLetsEncryptWhenWriterExistsAndClusterOptsOut(t *testing.T) {
	root := dnsProject(t, "main")
	setIssuers(t, root, "certificates: { issuers: [] }\n")
	write(t, root, "kubernetes/t/configs/kustomization.yaml", "kind: Kustomization\nresources:\n  - ../../autark8s/configs/letsencrypt-dns01\n")
	_, err := forCluster(root, "t", twoProviders[:1])
	if err == nil {
		t.Fatal("expected legacy letsencrypt-dns01 refusal")
	}
	for _, want := range []string{
		"kubernetes/t/configs/kustomization.yaml",
		"../../autark8s/configs/letsencrypt-dns01",
		"https://autark8s.org/docs/v0.2/runbooks/move-a-cluster-off-dns-tf/",
		"autark8s cluster sync t --files-only",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("got %q, missing %q", err.Error(), want)
		}
	}
	if strings.Contains(err.Error(), "as generated lists it") {
		t.Errorf("got %q, should not claim generated lists the issuer when opted out", err.Error())
	}
}
