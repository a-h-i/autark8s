// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package component_test

import (
	"io/fs"
	"maps"
	"os"
	"path"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/component"
)

// notComponents are the platform's folders that no component offers on purpose, with the reason.
var notComponents = map[string]string{
	// In every new cluster.
	"configs/oidc-rbac":                    "every cluster binds the roles of people who sign in",
	"configs/platform-monitoring":          "every cluster has the platform's alerts",
	"configs/security":                     "every cluster has the platform's network policies",
	"controllers/cert-manager":             "every cluster runs it; other controllers get their certificates from it",
	"controllers/cilium":                   "every cluster runs it as its network",
	"controllers/gateway-api-crds":         "every cluster has the Gateway API's types",
	"controllers/kube-state-metrics":       "every cluster runs it for its metrics",
	"controllers/kubelet-csr-approver":     "every cluster runs it to approve its kubelets' certificates",
	"controllers/metrics-server":           "every cluster runs it for its metrics",
	"controllers/prometheus-operator-crds": "every cluster has the types of alert rules and monitors",

	// Written by cluster sync from the project.
	"configs/letsencrypt-dns01": "follows the project's dns and certificates.issuers",
	"configs/selfsigned-issuer": "retired in favor of certificates.issuers in topology/clusters/<cluster>.yaml; the artifact still holds it, and no cluster may list it",
	"controllers/adi-bridge":    "follows the project's dns and certificates.issuers",
	"controllers/alloy":         "follows the project's observability.ingest and the cluster's telemetry.signals",
	"controllers/external-dns":  "follows the project's dns",
	"controllers/topolvm":       "follows the data disks of the cluster's nodes",
	"controllers/trust-roots":   "follows the project's trust.roots",
}

// platformPaths are the paths under kubernetes/ that a cluster with the component takes from the platform.
func platformPaths(t *testing.T, c component.Component) []string {
	t.Helper()
	const cluster = "ci"
	var paths []string
	add := func(folder, entry string) {
		if p, ok := strings.CutPrefix(path.Join(cluster, folder, entry), "autark8s/"); ok {
			paths = append(paths, p)
		}
	}
	for folder, entries := range c.Entries {
		for _, e := range entries {
			add(folder, e.Value)
		}
	}
	for _, f := range c.Flux {
		paths = append(paths, path.Join("cluster", f))
	}
	for _, s := range c.Starters {
		files, err := s.Files(component.Project{Cluster: cluster, Clusters: []string{cluster}})
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		for name, raw := range files {
			if path.Base(name) != "kustomization.yaml" {
				continue
			}
			var k struct{ Resources, Components []string }
			if err := yaml.Unmarshal(raw, &k); err != nil {
				t.Fatalf("%s: %s/%s: %v", c.Name, s.To, name, err)
			}
			for _, entry := range slices.Concat(k.Resources, k.Components) {
				add(path.Join(s.To, path.Dir(name)), entry)
			}
		}
	}
	return paths
}

func TestTheComponentsAndThePlatformsFoldersAreInSync(t *testing.T) {
	platform := os.DirFS("../../../kubernetes")
	shipped := map[string]bool{}
	for _, layer := range []string{"controllers", "configs", "apps"} {
		entries, err := fs.ReadDir(platform, layer)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.IsDir() {
				shipped[path.Join(layer, e.Name())] = true
			}
		}
	}

	offeredBy := map[string]string{}
	for _, c := range component.List() {
		offers := false
		for _, p := range platformPaths(t, c) {
			if _, err := fs.Stat(platform, p); err != nil {
				t.Errorf("%s takes kubernetes/%s, which the platform does not ship", c.Name, p)
			}
			if parts := strings.Split(p, "/"); parts[0] != "cluster" {
				offers = true
				offeredBy[path.Join(parts[:2]...)] = c.Name
			}
		}
		if !offers {
			t.Errorf("%s takes no folder of the platform's controllers, configs or apps", c.Name)
		}
	}

	for _, folder := range slices.Sorted(maps.Keys(shipped)) {
		if offeredBy[folder] == "" && notComponents[folder] == "" {
			t.Errorf("no component offers kubernetes/%s: add it to a component, or to notComponents with the reason", folder)
		}
	}
	for _, folder := range slices.Sorted(maps.Keys(notComponents)) {
		if !shipped[folder] {
			t.Errorf("notComponents has kubernetes/%s, which the platform does not ship", folder)
		}
		if c := offeredBy[folder]; c != "" {
			t.Errorf("notComponents has kubernetes/%s, which %s offers", folder, c)
		}
	}
}
