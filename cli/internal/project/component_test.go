// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package project

import (
	"bytes"
	"errors"
	"github.com/a-h-i/autark8s/cli/internal/component"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const editedKustomization = "" +
	"# Our controllers.\n" +
	"apiVersion: kustomize.config.k8s.io/v1beta1\n" +
	"kind: Kustomization\n" +
	"resources:\n" +
	"  - ../../autark8s/controllers/cilium # the CNI\n" +
	"  # Ours.\n" +
	"  - our-operator\n" +
	"patches:\n" +
	"  - path: our-patch.yaml\n" +
	"    target:\n" +
	"      kind: Deployment\n"

// giveADataDisk adds a data disk to the cluster's control-plane node in the topology.
func giveADataDisk(t *testing.T, root, cluster string) {
	t.Helper()
	path := filepath.Join(root, "topology", "clusters", cluster+".yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	line := "        ip_last_octet: 10\n"
	if strings.Count(string(raw), line) != 1 {
		t.Fatalf("the starter topology changed:\n%s", raw)
	}
	with := strings.Replace(string(raw), line, line+"        data_disks: { data: { gib: 10 } }\n", 1)
	if err := os.WriteFile(path, []byte(with), 0o644); err != nil {
		t.Fatal(err)
	}
}

// clusterWithLayers is a project with cluster a, which has a data disk, and its controllers layer.
func clusterWithLayers(t *testing.T, controllers string) string {
	t.Helper()
	root := tofuProject(t)
	giveADataDisk(t, root, "a")
	if err := writeNew(filepath.Join(root, "kubernetes", "a", "controllers", "kustomization.yaml"), []byte(controllers)); err != nil {
		t.Fatal(err)
	}
	if err := writeNew(filepath.Join(root, "kubernetes", "a", "configs", "platform-monitoring", "kustomization.yaml"), []byte("apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources:\n  - ../../../autark8s/configs/platform-monitoring\n")); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestAddComponentAddsItsEntriesAndKeepsWhatTheFileHad(t *testing.T) {
	root := clusterWithLayers(t, editedKustomization)
	withConfigs(t, root)
	added, err := AddComponent(root, "a", "infra:cloudnative-pg")
	if err != nil || len(added.Changed) != 2 {
		t.Fatalf("got %+v, %v", added, err)
	}
	raw, _ := os.ReadFile(filepath.Join(root, OwnControllers("a")))
	got := string(raw)
	for _, line := range strings.Split(strings.TrimSpace(editedKustomization), "\n") {
		if !strings.Contains(got, line+"\n") {
			t.Errorf("lost the line %q", line)
		}
	}
	if want := "  - our-operator\n  - ../../autark8s/controllers/cloudnative-pg\n"; !strings.Contains(got, want) {
		t.Errorf("no %q in:\n%s", want, got)
	}
}

func TestAddComponentTwiceChangesNothingTheSecondTime(t *testing.T) {
	root := clusterWithLayers(t, editedKustomization)
	withConfigs(t, root)
	_, err := AddComponent(root, "a", "infra:cloudnative-pg")
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(filepath.Join(root, OwnControllers("a")))
	second, err := AddComponent(root, "a", "infra:cloudnative-pg")
	after, _ := os.ReadFile(filepath.Join(root, OwnControllers("a")))
	if err != nil || len(second.Changed) != 0 || string(before) != string(after) {
		t.Fatalf("second run: %+v, %v, file changed: %v", second, err, string(before) != string(after))
	}
}

func TestAddComponentRefusesAClusterWithoutATopologyFileAndWritesNothing(t *testing.T) {
	root := clusterWithLayers(t, editedKustomization)
	for _, folder := range []string{"stray", "broken"} {
		if err := writeNew(filepath.Join(root, "kubernetes", folder, "apps", "kustomization.yaml"), []byte(editedKustomization)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, "kubernetes", "settings"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeNew(topology.ClusterFile(root, "broken"), []byte("name: [\n")); err != nil {
		t.Fatal(err)
	}
	before := tree(t, root)
	for cluster, refusal := range map[string]string{
		"settings": "the project has no cluster settings (" + topology.ClusterFile(root, "settings") + ")",
		"stray":    "the project has no cluster stray (" + topology.ClusterFile(root, "stray") + ")",
		"broken":   topology.ClusterFile(root, "broken") + ": yaml:",
	} {
		_, err := AddComponent(root, cluster, "app:zot")
		if err == nil || !strings.HasPrefix(err.Error(), refusal) {
			t.Errorf("%s: got %v, want %q", cluster, err, refusal)
		}
		if after := tree(t, root); !maps.Equal(before, after) {
			t.Errorf("%s: the project changed: %q", cluster, slices.Sorted(maps.Keys(after)))
		}
	}
}

func TestAddComponentMakesAListTheFileLacksAndFillsAnEmptyOne(t *testing.T) {
	root := clusterWithLayers(t, "apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources: []\n")
	withConfigs(t, root)
	_, err := AddComponent(root, "a", "infra:cloudnative-pg")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(root, OwnControllers("a")))
	if want := "resources:\n  - ../../autark8s/controllers/cloudnative-pg\n"; !strings.Contains(string(raw), want) {
		t.Errorf("no %q in:\n%s", want, raw)
	}
}

func TestAnAppGetsItsStarterFolderOnceAndTheClusterOwnsItAfter(t *testing.T) {
	root := clusterWithLayers(t, editedKustomization)
	apps := filepath.Join(root, "kubernetes", "a", "apps", "kustomization.yaml")
	if err := writeNew(apps, []byte("apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources: []\n")); err != nil {
		t.Fatal(err)
	}
	added, err := AddComponent(root, "a", "app:zot")
	if err != nil || len(added.Created) == 0 || len(added.Changed) != 1 {
		t.Fatalf("got %+v, %v", added, err)
	}
	if len(added.Secrets) != 1 || added.Secrets[0].File != "kubernetes/a/apps/zot/zot-sync-credentials.sops.yaml" {
		t.Errorf("the secret to add is not the cluster's: %+v", added.Secrets)
	}
	if len(added.Changes) == 0 || !strings.HasPrefix(added.Changes[0].File, "kubernetes/a/apps/zot/") {
		t.Errorf("the values to change are not the cluster's: %+v", added.Changes)
	}
	own := filepath.Join(root, "kubernetes", "a", "apps", "zot", "kustomization.yaml")
	raw, err := os.ReadFile(own)
	if err != nil || !strings.Contains(string(raw), "  - ../../../autark8s/apps/zot\n") {
		t.Fatalf("the starter does not build on the platform's app: %v\n%s", err, raw)
	}
	if list, _ := os.ReadFile(apps); !strings.Contains(string(list), "  - zot\n") {
		t.Errorf("the apps layer does not list it:\n%s", list)
	}
	if err := os.WriteFile(own, []byte("# ours now\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	again, err := AddComponent(root, "a", "app:zot")
	if err != nil || len(again.Created)+len(again.Changed) != 0 {
		t.Fatalf("a second run: %+v, %v", again, err)
	}
	if raw, _ := os.ReadFile(own); string(raw) != "# ours now\n" {
		t.Error("a second run rewrote the cluster's file")
	}
}

func TestLGTMGetsATenantPerClusterOfTheProjectAndOneForTheHosts(t *testing.T) {
	root := clusterWithLayers(t, editedKustomization)
	if err := writeNew(filepath.Join(root, "kubernetes", "a", "apps", "kustomization.yaml"), []byte("apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources: []\n")); err != nil {
		t.Fatal(err)
	}
	statesIngest(t, root, Ingest{Cluster: "a"})
	added, err := AddComponent(root, "a", "app:lgtm")
	if err != nil {
		t.Fatal(err)
	}
	slack := false
	for _, s := range added.Secrets {
		slack = slack || (s.Name == "lgtm/alertmanager-slack" && s.Keys == "a b hosts")
	}
	if !slack {
		t.Errorf("the Slack secret's keys are not the tenants: %+v", added.Secrets)
	}
	lgtm := filepath.Join(root, "kubernetes", "a", "apps", "lgtm")
	read := func(name string) string {
		raw, err := os.ReadFile(filepath.Join(lgtm, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	if list := read("kustomization.yaml"); !strings.Contains(list, "      - alertmanager/a.yaml\n      - alertmanager/b.yaml\n      - alertmanager/hosts.yaml\n") {
		t.Errorf("the Alertmanager files listed:\n%s", list)
	}
	// The cluster that runs LGTM watches the others' silence; they do not.
	if own, other := read("alertmanager/a.yaml"), read("alertmanager/b.yaml"); !strings.Contains(own, "dead-mans-switch") || strings.Contains(other, "dead-mans-switch") {
		t.Error("the dead man's switch is not on the LGTM cluster's tenant alone")
	}
	if b := read("alertmanager/b.yaml"); !strings.Contains(b, "/etc/mimir/alertmanager-slack/b\n") || !strings.Contains(b, "title: '[b] {{ template") {
		t.Errorf("tenant b's file:\n%s", b)
	}
	grafana := read("grafana-patch.yaml")
	for _, want := range []string{"OBSERVABILITY_CLUSTER_TENANTS: a|b\n", "uid: alertmanager-hosts\n", "uid: mimir-rules-b\n"} {
		if !strings.Contains(grafana, want) {
			t.Errorf("no %q in Grafana's patch", want)
		}
	}
	if strings.Contains(grafana, "mimir-rules-hosts") || strings.Contains(grafana+read("kustomization.yaml"), "forgejo") {
		t.Error("a rules data source for the hosts, or an example cluster's name")
	}
	if _, err := os.Stat(filepath.Join(lgtm, "alertmanager", "TENANT.yaml")); err == nil {
		t.Error("the template itself was written")
	}
}

func TestAClusterThatRenamedItsGatewayFolderStillHasTheGateway(t *testing.T) {
	root := clusterWithLayers(t, editedKustomization)
	for _, layer := range []string{"configs", "apps"} {
		if err := writeNew(filepath.Join(root, "kubernetes", "a", layer, "kustomization.yaml"), []byte("apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources: []\n")); err != nil {
			t.Fatal(err)
		}
	}
	entry := "apiVersion: kustomize.toolkit.fluxcd.io/v1\nkind: Kustomization\nmetadata:\n  name: autark8s\nspec:\n  path: ./kubernetes/autark8s/cluster\n"
	if err := writeNew(filepath.Join(root, "kubernetes", "a", "a.autark8s.yaml"), []byte(entry)); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"infra:envoy-gateway", "infra:cloudnative-pg", "infra:image-automation"} {
		if _, err := AddComponent(root, "a", name); err != nil {
			t.Fatal(err)
		}
	}
	configs := filepath.Join(root, "kubernetes", "a", "configs", "kustomization.yaml")
	raw, _ := os.ReadFile(configs)
	own := strings.Replace(string(raw), "- gateway\n", "- ingress\n", 1)
	if own == string(raw) {
		t.Fatal("the gateway's config is not listed")
	}
	if err := os.WriteFile(configs, []byte(own), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := AddComponent(root, "a", "app:forgejo"); err != nil {
		t.Errorf("Forgejo, which needs the gateway: %v", err)
	}
}

func TestAnAppThatNeedsAControllerIsRefusedWithoutIt(t *testing.T) {
	root := clusterWithLayers(t, editedKustomization)
	for _, layer := range []string{"configs", "apps"} {
		if err := writeNew(filepath.Join(root, "kubernetes", "a", layer, "kustomization.yaml"), []byte("apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources: []\n")); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := AddComponent(root, "a", "app:arc-runners"); err == nil || !strings.Contains(err.Error(), "infra:actions-runner-controller") {
		t.Fatalf("without the controller: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "kubernetes", "a", "apps", "arc-runners")); err == nil {
		t.Error("a refused run wrote the starter")
	}
	if _, err := AddComponent(root, "a", "infra:actions-runner-controller"); err != nil {
		t.Fatal(err)
	}
	if _, err := AddComponent(root, "a", "app:arc-runners"); err != nil {
		t.Errorf("with the controller: %v", err)
	}
}

func TestAControllerWithAStarterGetsItsOwnFolderInTheControllersLayer(t *testing.T) {
	root := clusterWithLayers(t, editedKustomization)
	configs := filepath.Join(root, "kubernetes", "a", "configs", "kustomization.yaml")
	if err := writeNew(configs, []byte("apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources: []\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := AddComponent(root, "a", "infra:openbao"); err == nil || !strings.Contains(err.Error(), "infra:external-secrets") {
		t.Fatalf("without the store's operator: %v", err)
	}
	if _, err := AddComponent(root, "a", "infra:external-secrets"); err != nil {
		t.Fatal(err)
	}
	added, err := AddComponent(root, "a", "infra:openbao")
	if err != nil || len(added.Created) == 0 {
		t.Fatalf("got %+v, %v", added, err)
	}
	for _, s := range added.Secrets {
		if !strings.HasPrefix(s.File, "kubernetes/a/controllers/openbao/") {
			t.Errorf("a secret outside the cluster's folder: %+v", s)
		}
	}
	own, err := os.ReadFile(filepath.Join(root, "kubernetes", "a", "controllers", "openbao", "kustomization.yaml"))
	if err != nil || !strings.Contains(string(own), "  - ../../../autark8s/controllers/openbao\n") {
		t.Fatalf("the starter does not build on the platform's controller: %v\n%s", err, own)
	}
	for _, s := range added.Secrets {
		if !strings.Contains(string(own), "  - "+filepath.Base(s.File)+"\n") {
			t.Errorf("the starter does not list %s", s.File)
		}
	}
	if list, _ := os.ReadFile(filepath.Join(root, "kubernetes", "a", "controllers", "kustomization.yaml")); !strings.Contains(string(list), "  - openbao\n") {
		t.Errorf("the controllers layer does not list the cluster's folder:\n%s", list)
	}
	if list, _ := os.ReadFile(configs); !strings.Contains(string(list), "  - ../../autark8s/configs/openbao\n") {
		t.Errorf("the configs layer does not list the alerts:\n%s", list)
	}
}

func TestAddComponentRefusesWhatWouldNotWork(t *testing.T) {
	root := clusterWithLayers(t, editedKustomization)
	path := filepath.Join(root, "kubernetes", "a", "controllers", "kustomization.yaml")
	if err := writeNew(topology.ClusterFile(root, "c"), []byte("name: c\n")); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string][3]string{
		"an unknown component":        {"a", "infra:nope", `no component "infra:nope"`},
		"a cluster the project lacks": {"d", "infra:external-secrets", "the project has no cluster d"},
		"a cluster with no folder":    {"c", "infra:external-secrets", "the project has no kubernetes folder for cluster c"},
		"a cluster with no data disk": {"b", "infra:openbao", "no node of b has a data disk"},
	} {
		if c[0] == "b" {
			if err := writeNew(filepath.Join(root, "kubernetes", "b", "controllers", "kustomization.yaml"), []byte(editedKustomization)); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := AddComponent(root, c[0], c[1]); err == nil || !strings.Contains(err.Error(), c[2]) {
			t.Errorf("%s: got %v, want %q", name, err, c[2])
		}
	}
	if raw, _ := os.ReadFile(path); string(raw) != editedKustomization {
		t.Error("a refused run changed the file")
	}
}

func TestAddComponentWritesNothingWhenALayerCannotTakeItsEntries(t *testing.T) {
	for what, c := range map[string]struct{ layer, content, component, want string }{
		"no controllers kustomization": {"controllers", "", "infra:cloudnative-pg", "no such file"},
		"no apps kustomization":        {"apps", "", "app:zot", "no such file"},
		"resources that is not a list": {"controllers", "resources: x\n", "infra:cloudnative-pg", "resources is not a list"},
		"a file of only a comment":     {"controllers", "# later\n", "infra:cloudnative-pg", "is not a kustomization"},
	} {
		root := clusterWithLayers(t, editedKustomization)
		withConfigs(t, root)
		file := filepath.Join(root, "kubernetes", "a", c.layer, "kustomization.yaml")
		if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		if c.content != "" {
			if err := writeNew(file, []byte(c.content)); err != nil {
				t.Fatal(err)
			}
		}
		before := snapshot(t, root)
		if _, err := AddComponent(root, "a", c.component); err == nil || !strings.Contains(err.Error(), file) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %s and %q", what, err, file, c.want)
		}
		if !maps.Equal(before, snapshot(t, root)) {
			t.Errorf("%s: a refused run wrote to the project", what)
		}
	}
}

func TestAClustersKubernetesFolderPinsTheReleaseItIsGiven(t *testing.T) {
	root := tofuProject(t)
	digest := "sha256:" + strings.Repeat("ab", 32)
	k := KubernetesFolder{Cluster: "a", Artifact: "oci://registry.example.com/autark8s/kubernetes", Tag: "v0.1.0", Digest: digest}
	paths, err := addKubernetes(root, k)
	if err != nil || len(paths) != 7 {
		t.Fatalf("%v, %d files", err, len(paths))
	}
	raw, _ := os.ReadFile(filepath.Join(root, "kubernetes", "a", "a.autark8s.yaml"))
	for _, want := range []string{"  url: oci://registry.example.com/autark8s/kubernetes\n", "    tag: v0.1.0\n", "    digest: " + digest + "\n", "kind: ArtifactGenerator\n", "  path: ./kubernetes/autark8s/cluster\n"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("no %q", want)
		}
	}
	if strings.Contains(string(raw), "insecure") {
		t.Error("marks the registry insecure without being asked")
	}
	for name, change := range map[string]func(*KubernetesFolder){
		"an address that is not oci://": func(k *KubernetesFolder) { k.Artifact = "https://registry.example.com/x" },
		"no tag":                        func(k *KubernetesFolder) { k.Tag = "" },
		"a digest that is not sha256":   func(k *KubernetesFolder) { k.Digest = "abc" },
		"a cluster the topology lacks":  func(k *KubernetesFolder) { k.Cluster = "c" },
		"a cluster that has its folder": func(k *KubernetesFolder) {},
	} {
		bad := KubernetesFolder{Cluster: "a", Artifact: k.Artifact, Tag: k.Tag}
		if name != "a cluster that has its folder" {
			bad.Cluster = "b"
		}
		change(&bad)
		if _, err := addKubernetes(root, bad); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestAClustersKubernetesFolderTrustsOnlyTheReleaseWorkflowOfTheArtifactsRepository(t *testing.T) {
	root := tofuProject(t)
	k := KubernetesFolder{Cluster: "a", Artifact: "oci://ghcr.io/my.org/auto-k8s/kubernetes", Tag: "v0.1.0"}
	if _, err := addKubernetes(root, k); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(root, "kubernetes", "a", "a.autark8s.yaml"))
	var repo struct {
		Spec struct {
			Verify struct {
				Provider string `yaml:"provider"`
				Match    []struct {
					Issuer  string `yaml:"issuer"`
					Subject string `yaml:"subject"`
				} `yaml:"matchOIDCIdentity"`
			} `yaml:"verify"`
		} `yaml:"spec"`
	}
	if err := yaml.NewDecoder(bytes.NewReader(raw)).Decode(&repo); err != nil {
		t.Fatal(err)
	}
	v := repo.Spec.Verify
	if v.Provider != "cosign" || len(v.Match) != 1 {
		t.Fatalf("verify: %+v", v)
	}
	issuer, subject := regexp.MustCompile(v.Match[0].Issuer), regexp.MustCompile(v.Match[0].Subject)
	if !issuer.MatchString("https://token.actions.githubusercontent.com") || issuer.MatchString("https://token.actions.githubusercontentXcom") {
		t.Errorf("issuer %q", issuer)
	}
	workflow := "https://github.com/my.org/auto-k8s/.github/workflows/release.yaml@refs/"
	for _, ok := range []string{workflow + "tags/v0.1.0", workflow + "tags/v1.0.0-rc.1", workflow + "tags/v12.3.45"} {
		if !subject.MatchString(ok) {
			t.Errorf("subject %q refuses %s", subject, ok)
		}
	}
	for _, bad := range []string{
		"https://github.com/myXorg/auto-k8s/.github/workflows/release.yaml@refs/tags/v0.1.0",
		"https://github.com/my.org/auto-k8s-fork/.github/workflows/release.yaml@refs/tags/v0.1.0",
		"https://github.com/my.org/auto-k8s/.github/workflows/ci.yaml@refs/heads/main",
		workflow + "heads/feature",
		workflow + "heads/main",
		workflow + "tags/0.1.0",
		workflow + "tags/v1",
		workflow + "tags/v1.0.0-evil",
		workflow + "tags/v1.0.0-rc.1x",
		workflow + "tags/v1.0.0/x",
	} {
		if subject.MatchString(bad) {
			t.Errorf("subject %q accepts %s", subject, bad)
		}
	}
}

func TestAClustersKubernetesFolderVerifiesNoArtifactAtAnotherAddress(t *testing.T) {
	root := tofuProject(t)
	for cluster, artifact := range map[string]string{
		"a": "oci://registry.example.com/autark8s/kubernetes",
		"b": "oci://ghcr.io/a-h-i/autark8s/mirror/kubernetes",
	} {
		k := KubernetesFolder{Cluster: cluster, Artifact: artifact, Tag: "v0.1.0"}
		if _, err := addKubernetes(root, k); err != nil {
			t.Fatal(err)
		}
		raw, _ := os.ReadFile(filepath.Join(root, "kubernetes", cluster, cluster+".autark8s.yaml"))
		if strings.Contains(string(raw), "verify:") {
			t.Errorf("%s: writes a verify block", artifact)
		}
	}
}

func TestTheRunnersAndLGTMBringTheirAlertsIntoTheClustersMonitoringFolder(t *testing.T) {
	root := clusterWithLayers(t, editedKustomization)
	for _, layer := range []string{"configs", "apps"} {
		if err := writeNew(filepath.Join(root, "kubernetes", "a", layer, "kustomization.yaml"), []byte("apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources: []\n")); err != nil {
			t.Fatal(err)
		}
	}
	statesIngest(t, root, Ingest{Cluster: "a"})
	for _, name := range []string{"infra:actions-runner-controller", "app:arc-runners", "app:lgtm"} {
		if _, err := AddComponent(root, "a", name); err != nil {
			t.Fatal(name, err)
		}
	}
	monitoring := filepath.Join(root, "kubernetes", "a", "configs", "platform-monitoring")
	raw, err := os.ReadFile(filepath.Join(monitoring, "kustomization.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"  - lgtm\n", "  - path: arc-runners/volume-filling-up-patch.yaml\n    target:\n      kind: PrometheusRule\n      name: volumes\n      namespace: monitoring\n"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("no %q in:\n%s", want, raw)
		}
	}
	for _, file := range []string{"lgtm/hosts/kustomization.yaml", "lgtm/watchdog.yaml", "arc-runners/volume-filling-up-patch.yaml"} {
		if _, err := os.Stat(filepath.Join(monitoring, file)); err != nil {
			t.Error(err)
		}
	}
}

func TestTheGatewayComesWithTheClustersOwnFolder(t *testing.T) {
	root := clusterWithLayers(t, editedKustomization)
	if err := writeNew(filepath.Join(root, "kubernetes", "a", "configs", "kustomization.yaml"), []byte("apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources: []\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := AddComponent(root, "a", "infra:envoy-gateway"); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(root, "kubernetes", "a", "configs", "gateway", "kustomization.yaml"))
	if !strings.Contains(string(raw), "  - ../../../autark8s/configs/gateway\n") || !strings.Contains(string(raw), "envoyproxy-patch.yaml") {
		t.Errorf("the cluster's gateway folder:\n%s", raw)
	}
}

func TestAClustersTalosFolderHasAFolderPerPlaceAPatchCanGo(t *testing.T) {
	root := tofuProject(t)
	made, err := addTalos(root, "a")
	if err != nil {
		t.Fatal(err)
	}
	c, _ := topology.ReadCluster(root, "a")
	pools := c.Pools
	if len(pools) == 0 || len(made) != 4+len(pools) {
		t.Fatalf("%d folders for pools %v", len(made), pools)
	}
	if _, err := os.Stat(filepath.Join(root, "talos", "a", "patches", "pools", pools[0], ".gitkeep")); err != nil {
		t.Error(err)
	}
	if _, err := addTalos(root, "a"); !errors.Is(err, ErrExists) {
		t.Errorf("a second time: %v", err)
	}
	if _, err := addTalos(root, "none"); err == nil {
		t.Error("a cluster the topology lacks was accepted")
	}
}

func TestImageAutomationTurnsOnFluxsControllersInTheClustersEntry(t *testing.T) {
	root := tofuProject(t)
	k := KubernetesFolder{Cluster: "a", Artifact: "oci://registry.example.com/autark8s/kubernetes", Tag: "v0.1.0"}
	if _, err := addKubernetes(root, k); err != nil {
		t.Fatal(err)
	}
	entry := filepath.Join(root, "kubernetes", "a", "a.autark8s.yaml")
	before, _ := os.ReadFile(entry)
	added, err := AddComponent(root, "a", "infra:image-automation")
	if err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(entry)
	if want := string(before) + "  components:\n    - flux-system/image-automation\n"; string(after) != want {
		t.Errorf("the entry is:\n%s\nwant:\n%s", after, want)
	}
	if !slices.Contains(added.Changed, entry) {
		t.Errorf("does not report the entry as changed: %v", added.Changed)
	}
	again, err := AddComponent(root, "a", "infra:image-automation")
	if err != nil || len(again.Changed) != 0 {
		t.Errorf("a second add: %v, changed %v", err, again.Changed)
	}
	if twice, _ := os.ReadFile(entry); string(twice) != string(after) {
		t.Error("a second add changed the entry")
	}
}

func TestAddComponentKeepsTheModeOfTheFilesItEdits(t *testing.T) {
	root := clusterWithLayers(t, editedKustomization)
	withConfigs(t, root)
	existing := map[string]bool{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(path, ".yaml") {
			existing[path] = true
			err = os.Chmod(path, 0o600)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	added, err := AddComponent(root, "a", "infra:cloudnative-pg")
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, f := range added.Changed {
		if !existing[f] {
			continue
		}
		checked++
		if info, _ := os.Stat(f); info.Mode().Perm() != 0o600 {
			t.Errorf("%s: mode became %v", f, info.Mode().Perm())
		}
	}
	if checked == 0 {
		t.Error("no edited file existed before")
	}
}

func TestCheckFitsRefusesWhatARequirementOrNeedForbids(t *testing.T) {
	root := clusterWithLayers(t, editedKustomization)
	for _, layer := range []string{"configs", "apps"} {
		if err := writeNew(filepath.Join(root, "kubernetes", "a", layer, "kustomization.yaml"), []byte("apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources: []\n")); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]string{"app:arc-runners": "infra:actions-runner-controller", "infra:openbao": "infra:external-secrets"} {
		c, _ := component.Find(name)
		if err := checkFits(root, "a", c); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want a refusal naming %s", name, err, want)
		}
	}
	c, _ := component.Find("infra:envoy-gateway")
	if err := checkFits(root, "a", c); err != nil {
		t.Errorf("a component with no need was refused: %v", err)
	}
}

// withConfigs gives cluster a its configs layer a kustomization.yaml.
func withConfigs(t *testing.T, root string) {
	t.Helper()
	if err := writeNew(filepath.Join(root, "kubernetes", "a", "configs", "kustomization.yaml"), []byte("apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources:\n  - platform-monitoring\n")); err != nil {
		t.Fatal(err)
	}
}

// snapshot is every file under root with its content.
func snapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := os.ReadFile(path)
		files[path] = string(raw)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestAddComponentRefusesTheV01DNSComponentsAndChangesNothing(t *testing.T) {
	for _, name := range []string{
		"infra:external-dns:route53", "infra:external-dns:azure-dns",
		"infra:cert-manager:route53", "infra:cert-manager:azure-dns",
	} {
		t.Run(name, func(t *testing.T) {
			root := clusterWithLayers(t, editedKustomization)
			withConfigs(t, root)
			before := snapshot(t, root)
			_, err := AddComponent(root, "a", name)
			if err == nil {
				t.Fatal("added a component that left the catalogue")
			}
			for _, want := range []string{name, "`dns` in autark8s.yaml", "project/dns"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the refusal lacks %q: %v", want, err)
				}
			}
			if strings.Contains(err.Error(), "there are:") {
				t.Errorf("the refusal is the unknown-component one: %v", err)
			}
			if !maps.Equal(before, snapshot(t, root)) {
				t.Error("a refused add changed a file")
			}
		})
	}
}

func TestTheCatalogueDoesNotListRetiredComponents(t *testing.T) {
	for _, line := range Components() {
		for _, gone := range []string{"infra:external-dns", "infra:cert-manager:route53", "infra:cert-manager:azure-dns", "infra:cert-manager:selfsigned"} {
			if strings.HasPrefix(line, gone) {
				t.Errorf("the catalogue still lists %q", line)
			}
		}
	}
}

func TestAddComponentRefusesTheSelfSignedIssuerAndChangesNothing(t *testing.T) {
	root := clusterWithLayers(t, editedKustomization)
	withConfigs(t, root)
	before := snapshot(t, root)
	_, err := AddComponent(root, "a", "infra:cert-manager:selfsigned")
	if err == nil {
		t.Fatal("added retired infra:cert-manager:selfsigned")
	}
	for _, want := range []string{"infra:cert-manager:selfsigned", "certificates.issuers", "topology/clusters/a.yaml", "autark8s update"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal lacks %q: %v", want, err)
		}
	}
	if !maps.Equal(before, snapshot(t, root)) {
		t.Error("a refused add changed a file")
	}
}

func statesIngest(t *testing.T, root string, ingest Ingest) {
	t.Helper()
	if err := SetIngest(root, ingest); err != nil {
		t.Fatal(err)
	}
}

func TestAComponentGivesNoClusterItsWriter(t *testing.T) {
	for _, ingest := range []Ingest{{}, {Cluster: "b"}, {URL: "https://x.example.com"}} {
		for name, want := range map[string]string{
			"infra:alloy:write-local":  "autark8s observability set",
			"infra:alloy:write-remote": "autark8s observability set",
			"infra:alloy:traces":       "autark8s cluster signal add a traces",
			"app:lgtm":                 "autark8s observability set --cluster a",
		} {
			root := clusterWithLayers(t, editedKustomization)
			if ingest.Stated() {
				statesIngest(t, root, ingest)
			}
			before := snapshot(t, root)
			if _, err := AddComponent(root, "a", name); err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("%s with %+v: %v; want a refusal that names %s", name, ingest, err, want)
			}
			if !maps.Equal(before, snapshot(t, root)) {
				t.Errorf("%s changed a file", name)
			}
		}
	}
}
