// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package entail

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/kustomization"
)

// DNSProvider is a DNS provider a cluster writes to through the ADI bridge: by external-dns, and by cert-manager's DNS-01 solver.
type DNSProvider struct {
	Name    string
	Driver  string
	Version string
	// Settings go to the driver as they are.
	Settings map[string]any
	// Zones are the zones the cluster writes at the provider.
	Zones []string
}

const (
	// WriterFile is a provider's writer credentials in the cluster's controllers folder: a Secret dns-<provider> in external-dns.
	WriterFile = "dns-%s.sops.yaml"
	// TSIGFile is the bridge's TSIG keys, in both the controllers and the configs folder: a Secret adi-bridge-tsig.
	TSIGFile   = "adi-bridge-tsig.sops.yaml"
	tsigSecret = "adi-bridge-tsig"

	bridgeFile       = "bridge.yaml"
	bridgePatchFile  = "adi-bridge-patch.yaml"
	issuerPatchFile  = "clusterissuer-patch.yaml"
	instancePatch    = "helmrelease-patch.yaml"
	sockets          = "/run/adi"
	driverImage      = "ghcr.io/a-h-i/autark8s/adi-driver-%s:%s"
	tsigAlgorithm    = "HMACSHA512"
	dnsSource        = "autark8s.yaml's dns, the cluster's topology and its writer files"
	bridgeNameserver = "adi-bridge.external-dns.svc.cluster.local:53"
)

func instanceFolder(provider string) string { return "external-dns-" + provider }

func socket(provider string) string { return path.Join(sockets, provider+".sock") }

func writerMount(provider string) string { return "/etc/adi-bridge/writers/" + provider }

// bridgeConfig is bridge.yaml: each provider, its driver, the driver's settings and its zones.
func bridgeConfig(providers []DNSProvider) any {
	type provider struct {
		Driver   string         `yaml:"driver"`
		Settings map[string]any `yaml:"settings"`
		Zones    []string       `yaml:"zones"`
	}
	config := struct {
		Providers map[string]provider `yaml:"providers"`
	}{map[string]provider{}}
	for _, p := range providers {
		settings := p.Settings
		if settings == nil {
			settings = map[string]any{}
		}
		config.Providers[p.Name] = provider{p.Driver, settings, p.Zones}
	}
	return config
}

type mount struct {
	Name      string `yaml:"name"`
	MountPath string `yaml:"mountPath"`
	ReadOnly  bool   `yaml:"readOnly,omitempty"`
}

type volume struct {
	Name   string `yaml:"name"`
	Secret struct {
		SecretName string `yaml:"secretName"`
	} `yaml:"secret"`
}

func writerVolume(provider string) volume {
	v := volume{Name: "writer-" + provider}
	v.Secret.SecretName = "dns-" + provider
	return v
}

func writerVolumeMount(provider string) mount {
	return mount{Name: "writer-" + provider, MountPath: writerMount(provider), ReadOnly: true}
}

// driverSidecar is the provider's driver, a native sidecar serving its socket in the pod's adi-sockets.
func driverSidecar(p DNSProvider) any {
	type capabilities struct {
		Drop []string `yaml:"drop"`
	}
	type securityContext struct {
		AllowPrivilegeEscalation bool         `yaml:"allowPrivilegeEscalation"`
		ReadOnlyRootFilesystem   bool         `yaml:"readOnlyRootFilesystem"`
		Capabilities             capabilities `yaml:"capabilities"`
	}
	type requests struct {
		CPU    string `yaml:"cpu"`
		Memory string `yaml:"memory"`
	}
	type probe struct {
		Exec struct {
			Command []string `yaml:"command"`
		} `yaml:"exec"`
		TimeoutSeconds int `yaml:"timeoutSeconds"`
	}
	var liveness probe
	liveness.Exec.Command = []string{"/usr/local/bin/autark8s-dns-" + p.Driver, "probe", "--socket", socket(p.Name)}
	liveness.TimeoutSeconds = 5
	return struct {
		Name            string          `yaml:"name"`
		Image           string          `yaml:"image"`
		RestartPolicy   string          `yaml:"restartPolicy"`
		Args            []string        `yaml:"args"`
		SecurityContext securityContext `yaml:"securityContext"`
		LivenessProbe   probe           `yaml:"livenessProbe"`
		Resources       struct {
			Requests requests `yaml:"requests"`
		} `yaml:"resources"`
		VolumeMounts []mount `yaml:"volumeMounts"`
	}{
		Name:            "driver-" + p.Name,
		Image:           fmt.Sprintf(driverImage, p.Driver, p.Version),
		RestartPolicy:   "Always",
		Args:            []string{"serve", "--socket", socket(p.Name)},
		SecurityContext: securityContext{false, true, capabilities{[]string{"ALL"}}},
		LivenessProbe:   liveness,
		Resources: struct {
			Requests requests `yaml:"requests"`
		}{requests{"5m", "64Mi"}},
		VolumeMounts: []mount{{Name: "adi-sockets", MountPath: sockets}},
	}
}

// bridgePatch gives the bridge's Deployment a driver sidecar and the writer's credentials for each provider.
func bridgePatch(providers []DNSProvider) any {
	type container struct {
		Name         string  `yaml:"name"`
		VolumeMounts []mount `yaml:"volumeMounts"`
	}
	type podSpec struct {
		InitContainers []any       `yaml:"initContainers"`
		Containers     []container `yaml:"containers"`
		Volumes        []volume    `yaml:"volumes"`
	}
	spec := podSpec{Containers: []container{{Name: "adi-bridge"}}}
	for _, p := range providers {
		spec.InitContainers = append(spec.InitContainers, driverSidecar(p))
		spec.Containers[0].VolumeMounts = append(spec.Containers[0].VolumeMounts, writerVolumeMount(p.Name))
		spec.Volumes = append(spec.Volumes, writerVolume(p.Name))
	}
	type template struct {
		Spec podSpec `yaml:"spec"`
	}
	return struct {
		APIVersion string   `yaml:"apiVersion"`
		Kind       string   `yaml:"kind"`
		Metadata   metadata `yaml:"metadata"`
		Spec       struct {
			Template template `yaml:"template"`
		} `yaml:"spec"`
	}{"apps/v1", "Deployment", metadata{Name: "adi-bridge", Namespace: "external-dns"}, struct {
		Template template `yaml:"template"`
	}{template{spec}}}
}

type jsonPatch struct {
	Op    string `yaml:"op"`
	Path  string `yaml:"path"`
	Value any    `yaml:"value"`
}

// instancePatches make one external-dns serve one provider, through the bridge beside it and the provider's driver.
func instancePatches(p DNSProvider) []jsonPatch {
	return []jsonPatch{
		{"add", "/spec/values/initContainers", []any{driverSidecar(p)}},
		{"add", "/spec/values/provider/webhook/args/-", "--provider=" + p.Name},
		{"add", "/spec/values/provider/webhook/extraVolumeMounts/-", writerVolumeMount(p.Name)},
		{"add", "/spec/values/extraVolumes/-", writerVolume(p.Name)},
		{"replace", "/spec/values/domainFilters", p.Zones},
		{"replace", "/spec/values/txtOwnerId", "${CLUSTER_NAME}-" + p.Name},
	}
}

// instanceKustomization is one provider's external-dns: the platform's instance, its adi Component and the patches.
func instanceKustomization(provider string) any {
	type target struct {
		Kind string `yaml:"kind"`
		Name string `yaml:"name"`
	}
	type patch struct {
		Path   string `yaml:"path"`
		Target target `yaml:"target"`
	}
	return struct {
		APIVersion string   `yaml:"apiVersion"`
		Kind       string   `yaml:"kind"`
		Resources  []string `yaml:"resources"`
		Components []string `yaml:"components"`
		NameSuffix string   `yaml:"nameSuffix"`
		Patches    []patch  `yaml:"patches"`
	}{
		APIVersion: "kustomize.config.k8s.io/v1beta1", Kind: "Kustomization",
		Resources:  []string{"../" + platform + "/controllers/external-dns/instance"},
		Components: []string{"../" + platform + "/controllers/external-dns/provider/adi"},
		NameSuffix: "-" + provider,
		Patches:    []patch{{instancePatch, target{"HelmRelease", "external-dns"}}},
	}
}

// solverPatches add a DNS-01 solver for each provider, through the bridge, for the provider's zones.
func solverPatches(providers []DNSProvider) []jsonPatch {
	type secretRef struct {
		Name string `yaml:"name"`
		Key  string `yaml:"key"`
	}
	type rfc2136 struct {
		Nameserver    string    `yaml:"nameserver"`
		TSIGKeyName   string    `yaml:"tsigKeyName"`
		TSIGAlgorithm string    `yaml:"tsigAlgorithm"`
		TSIGSecret    secretRef `yaml:"tsigSecretSecretRef"`
	}
	type solver struct {
		Selector struct {
			DNSZones []string `yaml:"dnsZones"`
		} `yaml:"selector"`
		DNS01 struct {
			RFC2136 rfc2136 `yaml:"rfc2136"`
		} `yaml:"dns01"`
	}
	var patches []jsonPatch
	for _, p := range providers {
		var s solver
		s.Selector.DNSZones = p.Zones
		s.DNS01.RFC2136 = rfc2136{bridgeNameserver, p.Name, tsigAlgorithm, secretRef{tsigSecret, p.Name}}
		patches = append(patches, jsonPatch{"add", "/spec/acme/solvers/-", s})
	}
	return patches
}

type generatorEntry struct {
	Name      string   `yaml:"name"`
	Namespace string   `yaml:"namespace"`
	Files     []string `yaml:"files"`
}

// dnsKustomization adds the bridge, each provider's external-dns and bridge.yaml to the controllers' generated kustomization.
func dnsKustomization(providers []DNSProvider) (resources []string, generators []generatorEntry, patches []patchEntry) {
	if len(providers) == 0 {
		return nil, nil, nil
	}
	resources = []string{platform + "/controllers/external-dns/common", platform + "/controllers/adi-bridge"}
	for _, p := range providers {
		resources = append(resources, instanceFolder(p.Name))
	}
	return resources, []generatorEntry{{"adi-bridge", "external-dns", []string{bridgeFile}}}, []patchEntry{{bridgePatchFile}}
}

// configsKustomization is the configs' generated kustomization: the DNS-01 issuer with a solver for each provider, or
// nothing for a cluster with none.
func configsKustomization(providers []DNSProvider) any {
	type target struct {
		Kind string `yaml:"kind"`
		Name string `yaml:"name"`
	}
	type patch struct {
		Path   string `yaml:"path"`
		Target target `yaml:"target"`
	}
	type kustomization struct {
		APIVersion string   `yaml:"apiVersion"`
		Kind       string   `yaml:"kind"`
		Resources  []string `yaml:"resources"`
		Components []string `yaml:"components,omitempty"`
		Patches    []patch  `yaml:"patches,omitempty"`
	}
	if len(providers) == 0 {
		return kustomization{APIVersion: "kustomize.config.k8s.io/v1beta1", Kind: "Kustomization", Resources: []string{}}
	}
	return kustomization{
		APIVersion: "kustomize.config.k8s.io/v1beta1", Kind: "Kustomization",
		Resources:  []string{platform + "/configs/letsencrypt-dns01"},
		Components: []string{platform + "/configs/letsencrypt-dns01/provider/adi"},
		Patches:    []patch{{issuerPatchFile, target{"ClusterIssuer", "letsencrypt-dns01"}}},
	}
}

// written are the providers whose writer file the cluster's controllers folder holds, and the names of those it lacks.
func written(rootFolder string, providers []DNSProvider) ([]DNSProvider, []string) {
	var with []DNSProvider
	var without []string
	for _, p := range providers {
		if exists(path.Join(rootFolder, fmt.Sprintf(WriterFile, p.Name))) {
			with = append(with, p)
		} else {
			without = append(without, p.Name)
		}
	}
	slices.SortFunc(with, func(a, b DNSProvider) int { return cmp.Compare(a.Name, b.Name) })
	return with, without
}

// refuseMissingWriters refuses a writer file the cluster's controllers kustomization lists that is gone.
func refuseMissingWriters(root, own string) error {
	values, err := kustomization.Values(filepath.Join(root, own), "resources")
	if err != nil {
		return err
	}
	for _, v := range values {
		if ok, _ := path.Match(fmt.Sprintf(WriterFile, "*"), path.Clean(v)); ok && !exists(filepath.Join(root, path.Dir(own), v)) {
			return fmt.Errorf("%s lists %s, which doesn't exist: remove it there to stop writing to that provider, or restore the file", own, v)
		}
	}
	return nil
}

// platformDNS are the platform's parts the generated kustomizations list once a cluster writes DNS through the bridge,
// which its own kustomizations must not list too.
var platformDNS = []struct{ list, entry string }{
	{"resources", "../../autark8s/controllers/external-dns"},
	{"resources", "../../autark8s/controllers/adi-bridge"},
	{"components", "../../autark8s/controllers/external-dns/provider/adi"},
	{"components", "../../autark8s/controllers/external-dns/provider/route53"},
	{"components", "../../autark8s/controllers/external-dns/provider/azure-dns"},
}

var platformIssuer = []struct{ list, entry string }{
	{"resources", "../../autark8s/configs/letsencrypt-dns01"},
	{"components", "../../autark8s/configs/letsencrypt-dns01/provider/adi"},
	{"components", "../../autark8s/configs/letsencrypt-dns01/provider/route53"},
	{"components", "../../autark8s/configs/letsencrypt-dns01/provider/azure-dns"},
}

// compareDNSLists refuses what the cluster's own kustomizations list that the generated ones would list too, and notes
// the files they must list: the writers' and the TSIG keys in controllers, the generated folder and the keys in configs.
func (p *Plan) compareDNSLists(controllers, configs string, providers []DNSProvider) error {
	if len(providers) == 0 {
		return nil
	}
	for _, own := range []struct {
		file  string
		parts []struct{ list, entry string }
	}{{controllers, platformDNS}, {configs, platformIssuer}} {
		file := own.file
		for _, part := range own.parts {
			listed, err := lists(filepath.Join(p.root, file), part.list, part.entry)
			if err != nil {
				return err
			}
			if listed {
				return fmt.Errorf("%s lists %s under %s, which the cluster's DNS providers in autark8s.yaml bring: remove it there, as %s lists it", file, part.entry, part.list, Folder)
			}
		}
	}
	if !exists(filepath.Join(p.root, configs)) {
		return fmt.Errorf("no %s: `autark8s cluster add` makes a cluster's Kubernetes folder", configs)
	}
	want := map[string][]kustomization.Entry{
		configs:     {generatedEntry, {List: "resources", Value: TSIGFile, Comment: "The ADI bridge's TSIG keys, for the DNS-01 solvers."}},
		controllers: {{List: "resources", Value: TSIGFile, Comment: "The ADI bridge's TSIG keys."}},
	}
	for _, d := range providers {
		want[controllers] = append(want[controllers], kustomization.Entry{List: "resources", Value: fmt.Sprintf(WriterFile, d.Name), Comment: "The credentials external-dns and the ADI bridge write " + d.Name + " with."})
	}
	for file, entries := range want {
		for _, e := range entries {
			listed, err := lists(filepath.Join(p.root, file), e.List, e.Value)
			if err != nil {
				return err
			}
			if !listed && !slices.ContainsFunc(p.lists[file], func(have kustomization.Entry) bool { return have.Value == e.Value }) {
				p.lists[file] = append(p.lists[file], e)
			}
		}
	}
	return nil
}

// removeInstances removes the external-dns folders of providers the cluster no longer writes to.
func (p *Plan) removeInstances(generated string, providers []DNSProvider) error {
	entries, err := os.ReadDir(filepath.Join(p.root, generated))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	for _, e := range entries {
		name, ok := strings.CutPrefix(e.Name(), "external-dns-")
		if !ok || !e.IsDir() || slices.ContainsFunc(providers, func(d DNSProvider) bool { return d.Name == name }) {
			continue
		}
		for _, file := range []string{"kustomization.yaml", instancePatch} {
			if err := p.compare(path.Join(generated, e.Name(), file), nil); err != nil {
				return err
			}
		}
	}
	return nil
}
