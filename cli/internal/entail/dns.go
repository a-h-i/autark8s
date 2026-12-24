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
	"github.com/a-h-i/autark8s/cli/internal/release"
)

// dnsRunbook is the runbook that takes a cluster off dns.tf.
var dnsRunbook = release.DocsURL("") + "/runbooks/move-a-cluster-off-dns-tf/"

// DNSProvider is a DNS provider a cluster writes to through the ADI bridge: by external-dns, and by cert-manager's DNS-01 solver.
type DNSProvider struct {
	Name    string
	Driver  string
	Version string
	// Image is the repository of the driver's image, which the version tags; empty for a driver the platform publishes.
	Image string
	// Settings go to the driver as they are.
	Settings map[string]any
	// Zones are the zones the cluster writes at the provider.
	Zones []string
	// Names are the names the cluster's records stay under: a zone, or the cluster's part of a zone it shares with other
	// clusters. external-dns and the DNS-01 solver are limited to them.
	Names []string
}

const (
	// WriterFile is a provider's writer credentials in the cluster's controllers folder: a Secret dns-<provider> in external-dns.
	WriterFile = "dns-%s.sops.yaml"
	// TSIGFile is the bridge's TSIG keys, in both the controllers and the configs folder: a Secret adi-bridge-tsig.
	TSIGFile   = "adi-bridge-tsig.sops.yaml"
	tsigSecret = "adi-bridge-tsig"
	// bridgeNamespace holds the bridge, each external-dns and their Secrets.
	bridgeNamespace = "external-dns"
	instancePrefix  = "external-dns-"

	bridgeFile       = "bridge.yaml"
	bridgePatchFile  = "adi-bridge-patch.yaml"
	issuerPatchFile  = "clusterissuer-patch.yaml"
	instancePatch    = "helmrelease-patch.yaml"
	sockets          = "/run/adi"
	platformImage    = "ghcr.io/a-h-i/autark8s/adi-driver-"
	tsigAlgorithm    = "HMACSHA512"
	dnsSource        = "autark8s.yaml's dns, the cluster's topology and its writer files"
	bridgeNameserver = "adi-bridge.external-dns.svc.cluster.local:53"
)

// platformDrivers are the drivers whose images the platform publishes.
var platformDrivers = []string{"azure", "google", "rfc2136", "route53"}

// socketDir is the folder only the provider's driver and the bridge mount; the driver serves its socket in it.
func socketDir(provider string) string { return path.Join(sockets, provider) }

func socket(provider string) string { return path.Join(socketDir(provider), "adi.sock") }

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

type socketVolume struct {
	Name     string `yaml:"name"`
	EmptyDir struct {
		Medium    string `yaml:"medium"`
		SizeLimit string `yaml:"sizeLimit"`
	} `yaml:"emptyDir"`
}

func socketVolumeName(provider string) string { return "adi-socket-" + provider }

// driverSocketVolume is the provider's own socket folder, in memory.
func driverSocketVolume(provider string) socketVolume {
	v := socketVolume{Name: socketVolumeName(provider)}
	v.EmptyDir.Medium = "Memory"
	v.EmptyDir.SizeLimit = "1Mi"
	return v
}

func driverSocketMount(provider string) mount {
	return mount{Name: socketVolumeName(provider), MountPath: socketDir(provider)}
}

// tokenDir is where Kubernetes mounts the pod's ServiceAccount token in each container that mounts nothing there.
const tokenDir = "/var/run/secrets/kubernetes.io/serviceaccount"

const noTokenVolumeName = "adi-no-token"

// noTokenVolume is the empty folder a driver mounts over tokenDir.
func noTokenVolume() socketVolume {
	v := socketVolume{Name: noTokenVolumeName}
	v.EmptyDir.Medium = "Memory"
	v.EmptyDir.SizeLimit = "1Mi"
	return v
}

func noTokenMount() mount {
	return mount{Name: noTokenVolumeName, MountPath: tokenDir, ReadOnly: true}
}

func writerVolumeName(provider string) string { return "writer-" + provider }

// writerSecret is the Secret the provider's writer file holds.
func writerSecret(provider string) string { return "dns-" + provider }

func writerVolume(provider string) volume {
	v := volume{Name: writerVolumeName(provider)}
	v.Secret.SecretName = writerSecret(provider)
	return v
}

func writerVolumeMount(provider string) mount {
	return mount{Name: writerVolumeName(provider), MountPath: writerMount(provider), ReadOnly: true}
}

// driverSidecar is the provider's driver, a native sidecar serving its socket in a folder that no other driver mounts.
func driverSidecar(p DNSProvider, more ...mount) any {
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
	binary := "/usr/local/bin/autark8s-dns-" + p.Driver
	var liveness probe
	liveness.Exec.Command = []string{binary, "probe", "--socket", socket(p.Name)}
	liveness.TimeoutSeconds = 5
	return struct {
		Name            string          `yaml:"name"`
		Image           string          `yaml:"image"`
		RestartPolicy   string          `yaml:"restartPolicy"`
		Command         []string        `yaml:"command"`
		Args            []string        `yaml:"args"`
		SecurityContext securityContext `yaml:"securityContext"`
		LivenessProbe   probe           `yaml:"livenessProbe"`
		Resources       struct {
			Requests requests `yaml:"requests"`
		} `yaml:"resources"`
		VolumeMounts []mount `yaml:"volumeMounts"`
	}{
		Name:            "driver-" + p.Name,
		Image:           cmp.Or(p.Image, platformImage+p.Driver) + ":" + p.Version,
		RestartPolicy:   "Always",
		Command:         []string{binary},
		Args:            []string{"serve", "--socket", socket(p.Name)},
		SecurityContext: securityContext{false, true, capabilities{[]string{"ALL"}}},
		LivenessProbe:   liveness,
		Resources: struct {
			Requests requests `yaml:"requests"`
		}{requests{"5m", "64Mi"}},
		VolumeMounts: append([]mount{driverSocketMount(p.Name)}, more...),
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
		Volumes        []any       `yaml:"volumes"`
	}
	spec := podSpec{Containers: []container{{Name: "adi-bridge"}}}
	for _, p := range providers {
		spec.InitContainers = append(spec.InitContainers, driverSidecar(p))
		spec.Containers[0].VolumeMounts = append(spec.Containers[0].VolumeMounts, writerVolumeMount(p.Name), driverSocketMount(p.Name))
		spec.Volumes = append(spec.Volumes, writerVolume(p.Name), driverSocketVolume(p.Name))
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
	}{"apps/v1", "Deployment", metadata{Name: "adi-bridge", Namespace: bridgeNamespace}, struct {
		Template template `yaml:"template"`
	}{template{spec}}}
}

type jsonPatch struct {
	Op    string `yaml:"op"`
	Path  string `yaml:"path"`
	Value any    `yaml:"value"`
}

// instancePatches make one external-dns serve one provider, through the bridge beside it and the provider's driver.
func instancePatches(p DNSProvider, all []DNSProvider) []jsonPatch {
	patches := []jsonPatch{
		{"add", "/spec/values/initContainers", []any{driverSidecar(p, noTokenMount())}},
		{"add", "/spec/values/provider/webhook/args/-", "--provider=" + p.Name},
		{"add", "/spec/values/provider/webhook/extraVolumeMounts/-", writerVolumeMount(p.Name)},
		{"add", "/spec/values/provider/webhook/extraVolumeMounts/-", driverSocketMount(p.Name)},
		{"add", "/spec/values/extraVolumes/-", writerVolume(p.Name)},
		{"add", "/spec/values/extraVolumes/-", driverSocketVolume(p.Name)},
		{"add", "/spec/values/extraVolumes/-", noTokenVolume()},
		{"replace", "/spec/values/domainFilters", p.Names},
		{"replace", "/spec/values/txtOwnerId", Owner("${CLUSTER_NAME}", p.Name)},
		{"add", "/spec/values/txtPrefix", OwnerPrefix},
		{"add", "/spec/values/extraArgs/-", "--txt-wildcard-replacement=" + OwnerWildcard},
	}
	if lower := lowerZones(p, all); len(lower) > 0 {
		patches = append(patches, jsonPatch{"add", "/spec/values/excludeDomains", lower})
	}
	return patches
}

// lowerZones are the zones other providers hold below the names p writes under.
func lowerZones(p DNSProvider, all []DNSProvider) []string {
	var lower []string
	for _, q := range all {
		if q.Name == p.Name {
			continue
		}
		for _, zone := range q.Zones {
			if slices.ContainsFunc(p.Names, func(n string) bool { return strings.HasSuffix(zone, "."+n) }) && !slices.Contains(lower, zone) {
				lower = append(lower, zone)
			}
		}
	}
	slices.Sort(lower)
	return lower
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
		s.Selector.DNSZones = p.Names
		s.DNS01.RFC2136 = rfc2136{bridgeNameserver, p.Name, tsigAlgorithm, secretRef{tsigSecret, p.Name}}
		patches = append(patches, jsonPatch{"add", "/spec/acme/solvers/-", s})
	}
	return patches
}

type generatorEntry struct {
	Name      string           `yaml:"name"`
	Namespace string           `yaml:"namespace"`
	Files     []string         `yaml:"files"`
	Options   generatorOptions `yaml:"options"`
}

type generatorOptions struct {
	Annotations map[string]string `yaml:"annotations"`
}

// dnsKustomization adds the bridge, each provider's external-dns and bridge.yaml to the controllers' generated
// kustomization; with no provider, only the bridge's namespace, while the cluster's own Secrets there are listed.
func dnsKustomization(b bridged) (resources []string, generators []generatorEntry, patches []patchEntry) {
	common := platform + "/controllers/external-dns/common"
	if len(b.providers) == 0 {
		if b.secretsListed {
			return []string{common}, nil, nil
		}
		return nil, nil, nil
	}
	resources = []string{common, platform + "/controllers/adi-bridge"}
	for _, p := range b.providers {
		resources = append(resources, instancePrefix+p.Name)
	}
	// The ConfigMap's name hashes bridge.yaml as written, so Flux substitutes nothing in it.
	unsubstituted := generatorOptions{map[string]string{"kustomize.toolkit.fluxcd.io/substitute": "disabled"}}
	return resources, []generatorEntry{{"adi-bridge", bridgeNamespace, []string{bridgeFile}, unsubstituted}}, []patchEntry{{bridgePatchFile}}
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

// bridged is what the cluster's DNS bridge serves, and what its own kustomizations still list of it.
type bridged struct {
	// all are the providers the cluster states zones at, written or not: each instance leaves them the zones below its own.
	all []DNSProvider
	// providers are those the cluster writes to whose writer file its controllers folder holds, by name.
	providers []DNSProvider
	// secretsListed says the controllers list the TSIG keys: the bridge's namespace stays while they do.
	secretsListed bool
	// configsListed says the configs list their generated kustomization, which stays, empty, while they do.
	configsListed bool
}

// planDNS finds the providers the bridge serves, their TSIG keys, and the entries the cluster's own kustomizations lack,
// and refuses what they list that the bridge brings or that is gone.
func (p *Plan) planDNS(controllers, configs string, dns []DNSProvider) (bridged, error) {
	var b bridged
	own, ownConfigs := path.Join(controllers, "kustomization.yaml"), path.Join(configs, "kustomization.yaml")
	if err := refuseMissingWriters(p.root, own); err != nil {
		return b, err
	}
	b.all = dns
	b.providers, p.Unwritten = written(filepath.Join(p.root, controllers), dns)
	for _, d := range b.providers {
		if d.Version == "" || d.Version == "dev" {
			return b, fmt.Errorf("the %s driver reports the version %q, whose image no cluster can pull: install a released driver", d.Driver, d.Version)
		}
		if d.Image == "" && !slices.Contains(platformDrivers, d.Driver) {
			return b, fmt.Errorf("dns.providers.%s.image is missing: the platform publishes no image of the %s driver, so name the repository of yours, without a tag", d.Name, d.Driver)
		}
	}
	var err error
	if p.tsig, err = readTSIG(p.root, controllers, configs, b.providers); err != nil {
		return b, err
	}
	if len(b.providers) > 0 {
		if err := p.refuseOwnDNS(own, ownConfigs); err != nil {
			return b, err
		}
		if err := p.noteDNSEntries(own, ownConfigs, b.providers); err != nil {
			return b, err
		}
	}
	if b.secretsListed, err = lists(filepath.Join(p.root, own), "resources", TSIGFile); err != nil {
		return b, err
	}
	b.configsListed, err = lists(filepath.Join(p.root, ownConfigs), "resources", Folder)
	return b, err
}

// dnsFiles are the files the bridge's providers entail, in the controllers' and the configs' generated folders.
func dnsFiles(generated, configsGenerated string, b bridged) []entailed {
	none := len(b.providers) == 0
	files := []entailed{
		{path.Join(generated, bridgeFile), dnsSource, []any{bridgeConfig(b.providers)}, none},
		{path.Join(generated, bridgePatchFile), dnsSource, []any{bridgePatch(b.providers)}, none},
		{path.Join(configsGenerated, "kustomization.yaml"), dnsSource, []any{configsKustomization(b.providers)}, none && !b.configsListed},
		{path.Join(configsGenerated, issuerPatchFile), dnsSource, []any{solverPatches(b.providers)}, none},
	}
	for _, d := range b.providers {
		files = append(files, instanceFiles(generated, d, b.all)...)
	}
	return files
}

// instanceFiles are one provider's external-dns.
func instanceFiles(generated string, d DNSProvider, all []DNSProvider) []entailed {
	instance := path.Join(generated, instancePrefix+d.Name)
	return []entailed{
		{path.Join(instance, "kustomization.yaml"), dnsSource, []any{instanceKustomization(d.Name)}, false},
		{path.Join(instance, instancePatch), dnsSource, []any{instancePatches(d, all)}, false},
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

// listEntry is an entry of one of a kustomization's lists.
type listEntry struct{ list, entry string }

// platformDNS are the platform's parts the generated kustomizations list once a cluster writes DNS through the bridge,
// which its own kustomizations must not list too; a prefix stands for each provider's Component.
var (
	platformDNS = []listEntry{
		{"resources", "../../autark8s/controllers/external-dns"},
		{"resources", "../../autark8s/controllers/adi-bridge"},
		{"components", "../../autark8s/controllers/external-dns/provider/"},
	}
	platformIssuer = []listEntry{
		{"resources", "../../autark8s/configs/letsencrypt-dns01"},
		{"components", "../../autark8s/configs/letsencrypt-dns01/provider/"},
	}
)

// refuseOwnDNS refuses what the cluster's own kustomizations list that the generated ones bring.
func (p *Plan) refuseOwnDNS(controllers, configs string) error {
	for _, own := range []struct {
		file  string
		parts []listEntry
	}{{controllers, platformDNS}, {configs, platformIssuer}} {
		for _, part := range own.parts {
			values, err := kustomization.Values(filepath.Join(p.root, own.file), part.list)
			if errors.Is(err, os.ErrNotExist) {
				continue
			} else if err != nil {
				return err
			}
			for _, v := range values {
				if v = path.Clean(v); v == path.Clean(part.entry) || strings.HasSuffix(part.entry, "/") && strings.HasPrefix(v, part.entry) {
					return fmt.Errorf("%s lists %s under %s, which the cluster's DNS providers in autark8s.yaml bring: remove it there, as %s lists it; a cluster still on v0.1's external-dns keeps its entries until its records move, so remove its writer file instead, as %s says", own.file, v, part.list, Folder, dnsRunbook)
				}
			}
		}
	}
	return nil
}

// noteDNSEntries notes the files the cluster's own kustomizations must list: the writers' and the TSIG keys in
// controllers, the generated folder and the keys in configs.
func (p *Plan) noteDNSEntries(controllers, configs string, providers []DNSProvider) error {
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
	for _, file := range []string{controllers, configs} {
		for _, e := range want[file] {
			listed, err := lists(filepath.Join(p.root, file), e.List, e.Value)
			if err != nil {
				return err
			}
			if !listed {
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
		name, ok := strings.CutPrefix(e.Name(), instancePrefix)
		if !ok || !e.IsDir() || slices.ContainsFunc(providers, func(d DNSProvider) bool { return d.Name == name }) {
			continue
		}
		for _, f := range instanceFiles(generated, DNSProvider{Name: name}, nil) {
			if err := p.compare(f.path, nil); err != nil {
				return err
			}
		}
	}
	return nil
}
