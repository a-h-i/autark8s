// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package entail

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/gitrepo"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

type metadata struct {
	Name        string            `yaml:"name"`
	Namespace   string            `yaml:"namespace,omitempty"`
	Labels      map[string]string `yaml:"labels,omitempty"`
	Annotations map[string]string `yaml:"annotations,omitempty"`
}

type configMap struct {
	APIVersion string   `yaml:"apiVersion"`
	Kind       string   `yaml:"kind"`
	Metadata   metadata `yaml:"metadata"`
	Data       any      `yaml:"data"`
}

func fluxConfigMap(name string, data any) configMap {
	return configMap{"v1", "ConfigMap", metadata{Name: name, Namespace: "flux-system"}, data}
}

func clusterVars(c topology.Cluster, d domain) any {
	return fluxConfigMap("cluster-vars", struct {
		Name   string `yaml:"CLUSTER_NAME"`
		CIDR   string `yaml:"NODE_CIDR"`
		Zone   string `yaml:"DNS_DOMAIN"`
		Email  string `yaml:"ACME_EMAIL,omitempty"`
		Issuer string `yaml:"CLUSTER_ISSUER,omitempty"`
	}{c.Name, c.NodeCIDR(), d.zone, d.acmeEmail, d.issuer})
}

func observabilityVars(url string) any {
	host, _, _ := strings.Cut(strings.TrimPrefix(url, "https://"), "/")
	return fluxConfigMap("observability-vars", struct {
		URL  string `yaml:"OBSERVABILITY_REMOTE_URL"`
		Host string `yaml:"OBSERVABILITY_REMOTE_HOST"`
	}{url, host})
}

// repoVars has the URL Flux syncs from, and the repository's HTTPS URL for what commits to it from a cluster.
func repoVars(url gitrepo.URL) any {
	return fluxConfigMap("repo-vars", struct {
		URL     string `yaml:"REPO_URL"`
		SyncURL string `yaml:"REPO_SYNC_URL"`
	}{url.HTTPS(), url.String()})
}

// quoted is a string written in double quotes.
type quoted string

func (q quoted) MarshalYAML() (any, error) {
	return &yaml.Node{Kind: yaml.ScalarNode, Style: yaml.DoubleQuotedStyle, Value: string(q)}, nil
}

// pools has one load-balancer pool per address block.
func pools(blocks []topology.AddressBlock) []any {
	type defaults struct {
		IP     quoted `yaml:"ip"`
		Prefix int    `yaml:"prefix"`
	}
	type spec struct {
		Type     string   `yaml:"type"`
		Defaults defaults `yaml:"defaultValues"`
	}
	var docs []any
	for _, b := range blocks {
		docs = append(docs, struct {
			APIVersion string   `yaml:"apiVersion"`
			Kind       string   `yaml:"kind"`
			Metadata   metadata `yaml:"metadata"`
			Spec       spec     `yaml:"spec"`
		}{"fluxcd.controlplane.io/v1", "ResourceSetInputProvider", metadata{
			Name:      fmt.Sprintf("lb-pool-%s-%d", strings.ReplaceAll(b.IP, ".", "-"), b.Prefix),
			Namespace: "flux-system",
			Labels:    map[string]string{"autark8s.org/resourceset": "lb-pools"},
		}, spec{"Static", defaults{quoted(b.IP), b.Prefix}}})
	}
	return docs
}

type patchEntry struct {
	Path string `yaml:"path"`
}

func generatedKustomization(withTopoLVM, withRoots bool, dns bridged, alloy alloyParts) any {
	k := struct {
		APIVersion         string           `yaml:"apiVersion"`
		Kind               string           `yaml:"kind"`
		Resources          []string         `yaml:"resources"`
		ConfigMapGenerator []generatorEntry `yaml:"configMapGenerator,omitempty"`
		Patches            []patchEntry     `yaml:"patches,omitempty"`
		Components         []string         `yaml:"components,omitempty"`
	}{APIVersion: "kustomize.config.k8s.io/v1beta1", Kind: "Kustomization", Resources: []string{}}
	if withTopoLVM {
		k.Resources, k.Patches = []string{topolvm, classesFile}, []patchEntry{{nodesFile}}
	}
	if withRoots {
		k.Resources = append(k.Resources, trustRoots, rootsFile)
	}
	resources, generators, patches := dnsKustomization(dns)
	k.Resources = append(k.Resources, resources...)
	k.ConfigMapGenerator, k.Patches = generators, append(k.Patches, patches...)
	if k.Components = alloy.components(); len(k.Components) > 0 {
		k.Resources = append(k.Resources, platformAlloy)
	}
	return k
}
