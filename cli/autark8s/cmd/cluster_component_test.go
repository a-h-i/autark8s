// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"bytes"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

const (
	ciTopology = "name: ci\nid: 1\nrequirements: { data: internal }\ntalos_version: v1.15.0\nkubernetes_version: v1.37.4\nextensions: []\n" +
		"api_hostname: api.ci.example.com\nhosts: [a]\nnode_pools:\n  controlplane:\n    role: controlplane\n    nodes:\n" +
		"      ci-1: { host: a, vcpu: 1, cpu_pool: shared, cpu_shares: 1024, memory_mib: 1024, storage_pool: vms, system_disk_gib: 10, ip_last_octet: 10 }\n"
	ciControllers = "# Ours.\nkind: Kustomization\nresources:\n  - our-operator # keep\npatches:\n  - path: ours.yaml\n    target: { kind: Deployment }\n"
	ciConfigs     = "kind: Kustomization\nresources: []\n"
	ciEntry       = "kind: OCIRepository\nspec: { ref: { tag: v0.1.0 } }\n---\nkind: Kustomization\nmetadata: { name: autark8s }\nspec:\n  path: ./kubernetes/autark8s/cluster\n"
)

// componentProject has the cluster ci with an own operator and patch, and with a Flux entry.
func componentProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for file, text := range map[string]string{
		"autark8s.yaml":                                "{}\n",
		"topology/clusters/ci.yaml":                    ciTopology,
		"kubernetes/ci/controllers/kustomization.yaml": ciControllers,
		"kubernetes/ci/configs/kustomization.yaml":     ciConfigs,
		"kubernetes/ci/ci.autark8s.yaml":               ciEntry,
	} {
		writeFile(t, filepath.Join(root, file), text)
	}
	return root
}

// yamlDocuments is the data of every document of a YAML text.
func yamlDocuments(t *testing.T, text string) []any {
	t.Helper()
	var all []any
	decoder := yaml.NewDecoder(bytes.NewReader([]byte(text)))
	for {
		var document any
		if err := decoder.Decode(&document); errors.Is(err, io.EOF) {
			return all
		} else if err != nil {
			t.Fatalf("%v:\n%s", err, text)
		}
		all = append(all, document)
	}
}

func TestComponentAddGivesTheClustersFilesTheEntriesAndKeepsTheirData(t *testing.T) {
	const layers = "kubernetes/ci/"
	for name, c := range map[string]struct {
		want map[string]string // the files it changes, each with its data afterwards
		out  string
	}{
		"infra:cloudnative-pg": {
			map[string]string{
				layers + "controllers/kustomization.yaml": "kind: Kustomization\nresources: [our-operator, ../../autark8s/controllers/cloudnative-pg]\npatches: [{ path: ours.yaml, target: { kind: Deployment } }]\n",
				layers + "configs/kustomization.yaml":     "kind: Kustomization\nresources: [../../autark8s/configs/cloudnative-pg]\n",
			},
			"\nci: 1 change\n\n 1. Component infra:cloudnative-pg, in kubernetes/ci/\n      configs/kustomization.yaml: lists it\n      controllers/kustomization.yaml: lists it\n\n" +
				"changed " + layers + "configs/kustomization.yaml\nchanged " + layers + "controllers/kustomization.yaml\n" +
				"next: commit and push, and Flux applies it\n",
		},
		"infra:image-automation": {
			map[string]string{
				layers + "configs/kustomization.yaml": "kind: Kustomization\nresources: [../../autark8s/configs/image-automation, flux-image-automation.sops.yaml]\n",
				layers + "ci.autark8s.yaml":           ciEntry + "  components: [flux-system/image-automation]\n",
			},
			"\nci: 1 change\n\n 1. Component infra:image-automation, in kubernetes/ci/\n      configs/kustomization.yaml: lists it\n      ci.autark8s.yaml: lists it\n\n" +
				"changed " + layers + "configs/kustomization.yaml\nchanged " + layers + "ci.autark8s.yaml\n" +
				"before you push:\n" +
				"  add     kubernetes/ci/configs/flux-image-automation.sops.yaml: the Secret flux-system/flux-image-automation, with githubAppID githubAppInstallationID githubAppPrivateKey\n" +
				"  a secret's file, with empty values to fill in: autark8s secret new <file> <key>... --k8s-secret <namespace>/<name>\n" +
				"next: commit and push, and Flux applies it\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := componentProject(t)
			want := projectTree(t, root)
			for file, text := range c.want {
				want[filepath.Join(root, file)] = text
			}
			add := []string{"--project", root, "cluster", "component", "add", "ci", name, "--apply"}
			if out, err := run(t, add...); err != nil || out != c.out {
				t.Errorf("%v, printed:\n%s\nwant:\n%s", err, out, c.out)
			}
			got := projectTree(t, root)
			sameData(t, root, got, want)
			if out, err := run(t, add...); err != nil || out != "ci already has "+name+"\n" {
				t.Errorf("a second time: %v, printed %q", err, out)
			}
			if !maps.Equal(got, projectTree(t, root)) {
				t.Error("a second time changed a file")
			}
		})
	}
}

func TestComponentAddListsWhatItWouldWriteAndWaitsForApply(t *testing.T) {
	const list = "      apps/kustomization.yaml: lists it\n"
	for name, c := range map[string]struct{ folder, lines string }{
		"a new folder of starter files": {"", "      apps/zot/: 7 starter files, yours to edit\n" + list},
		"a folder that is there":        {"kubernetes/ci/apps/zot/mine.yaml", list},
	} {
		t.Run(name, func(t *testing.T) {
			root := componentProject(t)
			writeFile(t, filepath.Join(root, "kubernetes/ci/apps/kustomization.yaml"), "kind: Kustomization\nresources: []\n")
			if c.folder != "" {
				writeFile(t, filepath.Join(root, c.folder), "{}\n")
			}
			before := projectTree(t, root)
			out, err := run(t, "--project", root, "cluster", "component", "add", "ci", "app:zot")
			want := "\nci: 1 change\n\n 1. Component app:zot, in kubernetes/ci/\n" + c.lines + "\ndry run: nothing changed; pass --apply to make the change\n"
			if err != nil || out != want {
				t.Errorf("%v, printed:\n%s\nwant:\n%s", err, out, want)
			}
			if !maps.Equal(before, projectTree(t, root)) {
				t.Error("changed the project without --apply")
			}
		})
	}
}

// sameData fails for each path that only one of the trees has, or whose YAML holds other data.
func sameData(t *testing.T, root string, got, want map[string]string) {
	t.Helper()
	for path := range got {
		if _, ok := want[path]; !ok {
			t.Errorf("created %s", strings.TrimPrefix(path, root))
		}
	}
	for path, text := range want {
		if data := yamlDocuments(t, got[path]); !reflect.DeepEqual(data, yamlDocuments(t, text)) {
			t.Errorf("%s holds %v, want:\n%s", strings.TrimPrefix(path, root), data, text)
		}
	}
}

func TestTheOIDCKubeconfigOfTheNamedClusterIsPrinted(t *testing.T) {
	root := componentProject(t)
	writeFile(t, filepath.Join(root, "topology/clusters/other.yaml"), strings.NewReplacer("name: ci", "name: other", "api.ci.", "api.other.").Replace(ciTopology))
	writeFile(t, filepath.Join(root, "talos/oidc.yaml"), "issuer_url: https://issuer.example.com\nclient_id: clusters\n")
	writeFile(t, filepath.Join(root, "talos/ci/kubernetes-ca.crt"), "the CA\n")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	out, err := run(t, "--project", root, "cluster", "kubeconfig", "ci", "--oidc")
	if err != nil {
		t.Fatal(err)
	}
	path, isExport := strings.CutPrefix(strings.TrimSpace(out), "export KUBECONFIG=")
	raw, err := os.ReadFile(path)
	if err != nil || !isExport {
		t.Fatalf("%v, printed %q", err, out)
	}
	var config struct {
		Clusters []struct{ Cluster struct{ Server string } }
	}
	if err := yaml.Unmarshal(raw, &config); err != nil {
		t.Fatal(err)
	}
	if len(config.Clusters) != 1 || config.Clusters[0].Cluster.Server != "https://api.ci.example.com:6443" {
		t.Errorf("the kubeconfig is for %+v", config.Clusters)
	}
}

func TestTheTalosconfigOfTheNamedClusterIsPrinted(t *testing.T) {
	root := componentProject(t)
	tooltest.RuntimeDir(t)
	writeFile(t, filepath.Join(root, "talos/ci/secrets.sops.yaml"), "{}\n")
	stubTool(t, "sops", "#!/bin/sh\ncase \"$*\" in "+tooltest.TalosCA(t)+" *) exit 1 ;; esac\n")
	out, err := run(t, "--project", root, "cluster", "talosconfig", "ci")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(strings.TrimSpace(out))
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Context  string
		Contexts map[string]struct{ Endpoints, Nodes []string }
	}
	if err := yaml.Unmarshal(raw, &config); err != nil {
		t.Fatal(err)
	}
	c := config.Contexts["ci"]
	if config.Context != "ci" || !slices.Equal(c.Endpoints, []string{"api.ci.example.com"}) || !slices.Equal(c.Nodes, []string{"10.32.1.10"}) {
		t.Errorf("the talosconfig is for %+v", config)
	}
}

func TestATalosconfigWithOtherRolesLeavesTheAdminsAsItIs(t *testing.T) {
	root := componentProject(t)
	tooltest.RuntimeDir(t)
	writeFile(t, filepath.Join(root, "talos/ci/secrets.sops.yaml"), "{}\n")
	stubTool(t, "sops", "#!/bin/sh\ncase \"$*\" in "+tooltest.TalosCA(t)+" *) exit 1 ;; esac\n")
	mint := func(role string) string {
		t.Helper()
		out, err := run(t, "--project", root, "cluster", "talosconfig", "ci", "--role", role)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(out)
	}
	admin := mint("os:admin")
	before, err := os.ReadFile(admin)
	if err != nil {
		t.Fatal(err)
	}
	for role, want := range map[string]string{
		"os:etcd:backup":        "talosconfig-etcd-backup",
		"os:reader,os:operator": "talosconfig-reader+operator",
		"os:admin, os:reader":   "talosconfig-admin+reader",
	} {
		path := mint(role)
		if path != filepath.Join(filepath.Dir(admin), want) {
			t.Errorf("--role %q wrote %s, not %s beside %s", role, path, want, admin)
		}
		if _, err := os.Stat(path); err != nil {
			t.Error(err)
		}
	}
	if after, err := os.ReadFile(admin); err != nil || !bytes.Equal(before, after) {
		t.Errorf("the admin's talosconfig changed: %v", err)
	}
}

func TestAClusterCommandRefusesAFaultInWhatItUsesAndWarnsOfAnother(t *testing.T) {
	root := componentProject(t)
	writeFile(t, filepath.Join(root, "talos/oidc.yaml"), "issuer_url: https://issuer.example.com\nclient_id: clusters\n")
	writeFile(t, filepath.Join(root, "talos/ci/kubernetes-ca.crt"), "the CA\n")
	writeFile(t, filepath.Join(root, "topology/clusters/ci.yaml"), strings.Replace(ciTopology, "ip_last_octet: 10", "ip_last_octet: 1", 1))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	const warning = "warning: this command does not use what is wrong in topology/clusters/ci.yaml: run `autark8s check`\n"
	for _, args := range [][]string{{"kubeconfig", "ci", "--oidc"}, {"component", "add", "ci", "infra:cloudnative-pg"}} {
		if out, err := run(t, append([]string{"--project", root, "cluster"}, args...)...); err != nil || !strings.HasPrefix(out, warning) {
			t.Errorf("%s: %v, printed:\n%s", args[0], err, out)
		}
	}
	const refusal = "topology/clusters/ci.yaml:\n  - at '/node_pools/controlplane/nodes/ci-1/ip_last_octet': minimum: got 1, want 10"
	before := projectTree(t, root)
	for _, args := range [][]string{{"kubeconfig", "ci"}, {"talosconfig", "ci"}, {"upgrade", "ci"}, {"bootstrap", "ci"}, {"patch", "add", "ci", "sysctls"}, {"component", "add", "ci", "infra:openbao"}} {
		if _, err := run(t, append([]string{"--project", root, "cluster"}, args...)...); err == nil || err.Error() != refusal {
			t.Errorf("%s: got %v, want %s", args[0], err, refusal)
		}
	}
	if !maps.Equal(before, projectTree(t, root)) {
		t.Error("a refused command changed the project")
	}
}

func TestAPatchIsRefusedForAnyFaultInTheTopologyFile(t *testing.T) {
	root := componentProject(t)
	writeFile(t, filepath.Join(root, "topology/clusters/ci.yaml"), ciTopology+"max_pods: 0\n")
	before := projectTree(t, root)
	const refusal = "topology/clusters/ci.yaml:\n  - at '/max_pods': minimum: got 0, want 1"
	if _, err := run(t, "--project", root, "cluster", "patch", "add", "ci", "sysctls"); err == nil || err.Error() != refusal {
		t.Errorf("got %v, want %s", err, refusal)
	}
	if !maps.Equal(before, projectTree(t, root)) {
		t.Error("a refused patch changed the project")
	}
}

func TestAComponentIsRefusedForAnUnknownFieldOfTheTopologyFile(t *testing.T) {
	root := componentProject(t)
	writeFile(t, filepath.Join(root, "topology/clusters/ci.yaml"), ciTopology+"telemetri: {}\n")
	before := projectTree(t, root)
	const refusal = "topology/clusters/ci.yaml:\n  - at '': additional properties 'telemetri' not allowed"
	if out, err := run(t, "--project", root, "cluster", "component", "add", "ci", "infra:cloudnative-pg"); err == nil || err.Error() != refusal || out != "" {
		t.Errorf("got %v, want %s; printed:\n%s", err, refusal, out)
	}
	if !maps.Equal(before, projectTree(t, root)) {
		t.Error("a refused component changed the project")
	}
}
