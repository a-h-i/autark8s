// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package entail

import (
	"cmp"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/internal/kustomization"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// LegacyDNSRunbook is the v0.2 runbook that moves a cluster off dns.tf and v0.1 DNS entries.
var LegacyDNSRunbook = release.DocsURL("v0.2") + "/runbooks/move-a-cluster-off-dns-tf/"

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
	// TSIGFile is the bridge's TSIG keys, in both the controllers and the configs folder: a Secret adi-bridge-tsig.
	TSIGFile       = "adi-bridge-tsig.sops.yaml"
	tsigSecret     = "adi-bridge-tsig"
	instancePrefix = "external-dns-"

	bridgeFile       = "bridge.yaml"
	bridgePatchFile  = "adi-bridge-patch.yaml"
	issuersFile      = "clusterissuers.yaml"
	instancePatch    = "helmrelease-patch.yaml"
	domainFilters    = "/spec/values/domainFilters"
	sockets          = "/run/adi"
	platformImage    = "ghcr.io/a-h-i/autark8s/adi-driver-"
	tsigAlgorithm    = "HMACSHA512"
	dnsSource        = "autark8s.yaml's dns, the cluster's topology and its writer files"
	issuerSource     = "autark8s.yaml's certificates.issuers, dns, the cluster's topology and its writer files"
	bridgeNameserver = "adi-bridge.external-dns.svc.cluster.local:53"

	// LegacyIssuerPatchFile is the v0.2 JSON-patch file replaced by clusterissuers.yaml.
	LegacyIssuerPatchFile = "clusterissuer-patch.yaml"
)

// platformDrivers are the drivers whose images the platform publishes.
var platformDrivers = []string{"azure", "cloudflare", "google", "hetzner", "rfc2136", "route53"}

// PlatformDrivers are the names of the drivers that the platform publishes.
func PlatformDrivers() []string { return slices.Clone(platformDrivers) }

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

type memoryVolume struct {
	Name     string `yaml:"name"`
	EmptyDir struct {
		Medium    string `yaml:"medium"`
		SizeLimit string `yaml:"sizeLimit"`
	} `yaml:"emptyDir"`
}

func socketVolumeName(provider string) string { return "adi-socket-" + provider }

// emptyFolder is a small folder of the pod's own, in memory.
func emptyFolder(name string) memoryVolume {
	v := memoryVolume{Name: name}
	v.EmptyDir.Medium = "Memory"
	v.EmptyDir.SizeLimit = "1Mi"
	return v
}

func driverSocketMount(provider string) mount {
	return mount{Name: socketVolumeName(provider), MountPath: socketDir(provider)}
}

// tokenDir is where Kubernetes mounts the pod's ServiceAccount token in each container that mounts nothing there.
const tokenDir = "/var/run/secrets/kubernetes.io/serviceaccount"

// noTokenVolumeName names the empty folder a driver mounts over tokenDir.
const noTokenVolumeName = "adi-no-token"

func noTokenMount() mount {
	return mount{Name: noTokenVolumeName, MountPath: tokenDir, ReadOnly: true}
}

func writerVolumeName(provider string) string { return "writer-" + provider }

func writerVolume(provider string) volume {
	v := volume{Name: writerVolumeName(provider)}
	v.Secret.SecretName = project.DNSWriterSecret(provider)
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
		spec.Volumes = append(spec.Volumes, writerVolume(p.Name), emptyFolder(socketVolumeName(p.Name)))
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
	}{"apps/v1", "Deployment", metadata{Name: "adi-bridge", Namespace: project.DNSNamespace}, struct {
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
		{"add", "/spec/values/extraVolumes/-", emptyFolder(socketVolumeName(p.Name))},
		{"add", "/spec/values/extraVolumes/-", emptyFolder(noTokenVolumeName)},
		{"replace", domainFilters, p.Names},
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

// DNS01Solver is one cert-manager RFC 2136 DNS-01 solver entry pointing at the ADI bridge.
type DNS01Solver struct {
	Selector struct {
		DNSZones []string `yaml:"dnsZones"`
	} `yaml:"selector"`
	DNS01 struct {
		RFC2136 struct {
			Nameserver    string `yaml:"nameserver"`
			TSIGKeyName   string `yaml:"tsigKeyName"`
			TSIGAlgorithm string `yaml:"tsigAlgorithm"`
			TSIGSecret    struct {
				Name string `yaml:"name"`
				Key  string `yaml:"key"`
			} `yaml:"tsigSecretSecretRef"`
		} `yaml:"rfc2136"`
	} `yaml:"dns01"`
}

// dns01Solvers builds one DNS-01 solver per written provider, through the ADI bridge, for the provider's names.
func dns01Solvers(providers []DNSProvider) []DNS01Solver {
	solvers := make([]DNS01Solver, 0, len(providers))
	for _, p := range providers {
		var s DNS01Solver
		s.Selector.DNSZones = p.Names
		r := &s.DNS01.RFC2136
		r.Nameserver = bridgeNameserver
		r.TSIGKeyName = p.Name
		r.TSIGAlgorithm = tsigAlgorithm
		r.TSIGSecret.Name = tsigSecret
		r.TSIGSecret.Key = p.Name
		solvers = append(solvers, s)
	}
	return solvers
}

// CheckIssuers refuses a cluster that lists an issuer which the project does not have. It reads no file.
func CheckIssuers(c topology.Cluster, declared project.Certificates) error {
	names, err := c.CertificateIssuers()
	if err != nil {
		return err
	}
	for _, name := range names {
		if err := declared.CheckIssuer(name); err != nil {
			return fmt.Errorf("topology/clusters/%s.yaml: certificates.issuers: %w", c.Name, err)
		}
	}
	return nil
}

// selectIssuers are the cluster's issuers of those the project declares, and whether it lists selfsigned.
func selectIssuers(c topology.Cluster, all project.Certificates) (project.Certificates, bool, error) {
	names, err := c.CertificateIssuers()
	if err != nil {
		return project.Certificates{}, false, err
	}
	if err := CheckIssuers(c, all); err != nil {
		return project.Certificates{}, false, err
	}
	selected := project.Certificates{Issuers: map[string]project.CertificateIssuer{}}
	var selfSigned bool
	for _, name := range names {
		if name == project.ReservedIssuer {
			selfSigned = true
			continue
		}
		selected.Issuers[name] = all.Issuers[name]
	}
	return selected, selfSigned, nil
}

// clusterIssuerDocs builds ClusterIssuer manifests for active ACME issuers (when solvers exist) and/or selfsigned, sorted by name.
func clusterIssuerDocs(certs project.Certificates, solvers []DNS01Solver, selfSigned bool) []any {
	type secretRef struct {
		Name string `yaml:"name"`
	}
	type acme struct {
		Server              string        `yaml:"server"`
		Email               string        `yaml:"email,omitempty"`
		CABundle            string        `yaml:"caBundle,omitempty"`
		PrivateKeySecretRef secretRef     `yaml:"privateKeySecretRef"`
		Solvers             []DNS01Solver `yaml:"solvers"`
	}
	type acmeSpec struct {
		ACME acme `yaml:"acme"`
	}
	type selfSignedSpec struct {
		SelfSigned struct{} `yaml:"selfSigned"`
	}
	var names []string
	if len(solvers) > 0 {
		for _, name := range certs.Names() {
			if certs.Issuers[name].ACME != nil {
				names = append(names, name)
			}
		}
	}
	if selfSigned {
		names = append(names, project.ReservedIssuer)
	}
	slices.Sort(names)
	var docs []any
	for _, name := range names {
		if name == project.ReservedIssuer {
			docs = append(docs, struct {
				APIVersion string         `yaml:"apiVersion"`
				Kind       string         `yaml:"kind"`
				Metadata   metadata       `yaml:"metadata"`
				Spec       selfSignedSpec `yaml:"spec"`
			}{
				APIVersion: "cert-manager.io/v1",
				Kind:       "ClusterIssuer",
				Metadata:   metadata{Name: project.ReservedIssuer},
			})
			continue
		}
		a := certs.Issuers[name].ACME
		var caBundle string
		if len(a.CABundle) > 0 {
			caBundle = base64.StdEncoding.EncodeToString(a.CABundle)
		}
		docs = append(docs, struct {
			APIVersion string   `yaml:"apiVersion"`
			Kind       string   `yaml:"kind"`
			Metadata   metadata `yaml:"metadata"`
			Spec       acmeSpec `yaml:"spec"`
		}{
			APIVersion: "cert-manager.io/v1",
			Kind:       "ClusterIssuer",
			Metadata:   metadata{Name: name},
			Spec: acmeSpec{ACME: acme{
				Server:              a.Server,
				Email:               a.Email,
				CABundle:            caBundle,
				PrivateKeySecretRef: secretRef{Name: name + "-account"},
				Solvers:             solvers,
			}},
		})
	}
	return docs
}

// RenderClusterIssuers renders configs/generated/clusterissuers.yaml as cluster sync writes it.
func RenderClusterIssuers(certs project.Certificates, solvers []DNS01Solver, selfSigned bool) ([]byte, error) {
	return render(issuerSource, clusterIssuerDocs(certs, solvers, selfSigned))
}

// RenderConfigsKustomization renders configs/generated/kustomization.yaml as cluster sync writes it.
func RenderConfigsKustomization(hasIssuers, hasACMESolvers bool) ([]byte, error) {
	return render(dnsSource, []any{configsKustomization(hasIssuers, hasACMESolvers)})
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

// dnsKustomization adds each provider's external-dns and bridge.yaml, plus the RFC 2136 bridge when solvers exist;
// with no provider, only the bridge's namespace remains while the cluster's own Secrets there are listed.
func dnsKustomization(b bridged) (resources []string, generators []generatorEntry, patches []patchEntry) {
	common := platform + "/controllers/external-dns/common"
	if len(b.providers) == 0 {
		if b.secretsListed {
			return []string{common}, nil, nil
		}
		return nil, nil, nil
	}
	resources = []string{common}
	if b.hasACMESolvers {
		resources = append(resources, platform+"/controllers/adi-bridge")
		patches = []patchEntry{{bridgePatchFile}}
	}
	for _, p := range b.providers {
		resources = append(resources, instancePrefix+p.Name)
	}
	// The ConfigMap's name hashes bridge.yaml as written, so Flux substitutes nothing in it.
	unsubstituted := generatorOptions{map[string]string{"kustomize.toolkit.fluxcd.io/substitute": "disabled"}}
	return resources, []generatorEntry{{"adi-bridge", project.DNSNamespace, []string{bridgeFile}, unsubstituted}}, patches
}

// configsKustomization is the configs' generated kustomization: rendered ClusterIssuers (and ADI policy when ACME
// solvers are active), or empty otherwise.
func configsKustomization(hasIssuers, hasACMESolvers bool) any {
	type kustomization struct {
		APIVersion string   `yaml:"apiVersion"`
		Kind       string   `yaml:"kind"`
		Resources  []string `yaml:"resources"`
		Components []string `yaml:"components,omitempty"`
	}
	if !hasIssuers {
		return kustomization{APIVersion: "kustomize.config.k8s.io/v1beta1", Kind: "Kustomization", Resources: []string{}}
	}
	k := kustomization{
		APIVersion: "kustomize.config.k8s.io/v1beta1", Kind: "Kustomization",
		Resources: []string{issuersFile},
	}
	if hasACMESolvers {
		k.Components = []string{platform + "/configs/letsencrypt-dns01/provider/adi"}
	}
	return k
}

// bridged is what the cluster's DNS bridge serves, and what its own kustomizations still list of it.
type bridged struct {
	// all are the providers the cluster states zones at, written or not: each instance leaves them the zones below its own.
	all []DNSProvider
	// providers are those the cluster writes to whose writer file its controllers folder holds, by name.
	providers []DNSProvider
	// certs holds the cluster's selected ACME issuers.
	certs project.Certificates
	// selfSigned says the cluster selected the predefined selfsigned issuer.
	selfSigned bool
	// hasACMESolvers says the cluster has both written DNS providers and selected ACME issuers.
	hasACMESolvers bool
	// hasIssuers says the cluster renders at least one ClusterIssuer (ACME and/or selfsigned).
	hasIssuers bool
	// secretsListed says the controllers list the TSIG keys or a writer file: the bridge's namespace stays while they do.
	secretsListed bool
	// configsListed says the configs list their generated kustomization, which stays, empty, while they do.
	configsListed bool
}

// planDNS finds the providers the bridge serves, their TSIG keys, and the entries the cluster's own kustomizations lack,
// takes out the line of a writer file that is gone, and refuses what they list that the bridge brings. stated are the project's
// DNS providers.
func (p *Plan) planDNS(controllers, configs string, dns []DNSProvider, stated map[string]project.DNSProvider, selectedACME project.Certificates, selfSigned bool) (bridged, error) {
	var b bridged
	own, ownConfigs := path.Join(controllers, "kustomization.yaml"), path.Join(configs, "kustomization.yaml")
	writersListed, err := p.unlistGoneWriters(own, stated)
	if err != nil {
		return b, err
	}
	b.all = dns
	b.certs = selectedACME
	b.selfSigned = selfSigned
	if b.providers, p.Unwritten, err = p.written(controllers, dns); err != nil {
		return b, err
	}
	if p.StoppedDNS, err = p.stoppedDNS(path.Join(controllers, Folder), b.providers, b.all); err != nil {
		return b, err
	}
	p.HasACMEIssuers = len(selectedACME.Issuers) > 0
	b.hasACMESolvers = len(b.providers) > 0 && p.HasACMEIssuers
	b.hasIssuers = b.hasACMESolvers || selfSigned
	if len(b.all) == 0 && p.HasACMEIssuers {
		p.WaitingACMEIssuers = selectedACME.Names()
	}
	for _, d := range b.providers {
		if d.Version == "" || d.Version == "dev" {
			return b, fmt.Errorf("the %s driver reports the version %q, whose image no cluster can pull: install a released driver", d.Driver, d.Version)
		}
		if d.Image == "" && !slices.Contains(platformDrivers, d.Driver) {
			return b, fmt.Errorf("dns.providers.%s.image is missing: the platform publishes no image of the %s driver, so name the repository of yours, without a tag", d.Name, d.Driver)
		}
	}
	if b.hasACMESolvers {
		tsig, err := readTSIG(p.root, controllers, configs, b.providers)
		if err != nil {
			return b, err
		}
		p.tsig = append(p.tsig, tsig)
	}
	if len(b.providers) > 0 {
		if b.hasACMESolvers {
			if err := p.refuseOwnBridge(own); err != nil {
				return b, err
			}
		}
		if err := p.noteDNSEntries(own, ownConfigs, b.providers, b.hasACMESolvers, b.hasIssuers); err != nil {
			return b, err
		}
	} else if b.hasIssuers {
		if err := p.noteConfigsGenerated(ownConfigs); err != nil {
			return b, err
		}
	}
	tsigListed, err := p.listed(own, "resources", TSIGFile)
	if err != nil {
		return b, err
	}
	b.secretsListed = tsigListed || writersListed
	b.configsListed, err = p.listed(ownConfigs, "resources", Folder)
	return b, err
}

// dnsFiles are the files the bridge's providers and selected issuers entail, in the controllers' and configs' generated folders.
func dnsFiles(generated, configsGenerated string, b bridged) []entailed {
	noProviders := len(b.providers) == 0
	noACMESolvers := !b.hasACMESolvers
	noIssuers := !b.hasIssuers
	files := []entailed{
		{path.Join(generated, bridgeFile), dnsSource, []any{bridgeConfig(b.providers)}, noProviders},
		{path.Join(generated, bridgePatchFile), dnsSource, []any{bridgePatch(b.providers)}, noACMESolvers},
		{path.Join(configsGenerated, "kustomization.yaml"), dnsSource, []any{configsKustomization(b.hasIssuers, b.hasACMESolvers)}, noIssuers && !b.configsListed},
		{path.Join(configsGenerated, issuersFile), issuerSource, clusterIssuerDocs(b.certs, dns01Solvers(b.providers), b.selfSigned), noIssuers},
		{path.Join(configsGenerated, LegacyIssuerPatchFile), dnsSource, nil, true},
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

// written are the providers whose writer file the plan leaves in the cluster's controllers folder, and the names of the others.
func (p *Plan) written(controllers string, providers []DNSProvider) (with []DNSProvider, without []string, err error) {
	for _, provider := range providers {
		there, err := p.holds(path.Join(controllers, fmt.Sprintf(project.DNSWriterFile, provider.Name)))
		if err != nil {
			return nil, nil, err
		}
		if there {
			with = append(with, provider)
		} else {
			without = append(without, provider.Name)
		}
	}
	slices.SortFunc(with, func(a, b DNSProvider) int { return cmp.Compare(a.Name, b.Name) })
	return with, without, nil
}

// holds says whether the plan leaves a file at rel.
func (p *Plan) holds(rel string) (bool, error) {
	_, err := p.text(rel)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// unlistGoneWriters takes the line of each writer file that is gone out of the cluster's controllers kustomization, and says whether
// one that is there is listed. It refuses the line of a missing file that no provider in stated has: sync never writes such a line.
func (p *Plan) unlistGoneWriters(own string, stated map[string]project.DNSProvider) (listed bool, err error) {
	raw, err := p.text(own)
	if err != nil {
		return false, err
	}
	values, err := kustomization.ValuesText(filepath.Join(p.root, own), raw, "resources")
	if err != nil {
		return false, err
	}
	writers := map[string]bool{}
	for name := range stated {
		writers[fmt.Sprintf(project.DNSWriterFile, name)] = true
	}
	for _, v := range values {
		if ok, _ := path.Match(fmt.Sprintf(project.DNSWriterFile, "*"), path.Clean(v)); !ok {
			continue
		}
		there, err := p.holds(path.Join(path.Dir(own), v))
		if err != nil {
			return false, err
		}
		switch {
		case there:
			listed = true
		case !writers[path.Clean(v)]:
			return false, fmt.Errorf("%s lists %s, which doesn't exist, for a DNS provider that %s does not state: remove it there, or restore the file", own, v, project.File)
		default:
			if err := p.removeEntry(own, kustomization.Entry{List: "resources", Value: v}); err != nil {
				return false, err
			}
		}
	}
	return listed, nil
}

// stoppedDNS are the names that an external-dns in the generated folder writes, and that none of the providers' does. all are
// the providers the cluster states zones at.
func (p *Plan) stoppedDNS(generated string, providers, all []DNSProvider) ([]string, error) {
	files, err := filepath.Glob(filepath.Join(p.root, generated, instancePrefix+"*", instancePatch))
	if err != nil {
		return nil, err
	}
	var stopped []string
	for _, file := range files {
		raw, err := p.files.Text(file)
		if err != nil {
			return nil, err
		}
		for _, name := range writtenNames(raw) {
			if !servedByAny(providers, all, name) && !slices.Contains(stopped, name) {
				stopped = append(stopped, name)
			}
		}
	}
	return stopped, nil
}

// writtenNames are the names that an external-dns's patches limit it to. A file that is no such list names none, and is written anew.
func writtenNames(raw []byte) []string {
	var patches []struct {
		Path  string    `yaml:"path"`
		Value yaml.Node `yaml:"value"`
	}
	if yaml.Unmarshal(raw, &patches) != nil {
		return nil
	}
	var names []string
	for _, patch := range patches {
		if patch.Path == domainFilters && patch.Value.Decode(&names) != nil {
			return nil
		}
	}
	return names
}

// servedByAny says whether one of the providers' external-dns writes the name: it leaves the zones below its own to the others of all.
func servedByAny(providers, all []DNSProvider, name string) bool {
	in := func(zone string) bool { return name == zone || strings.HasSuffix(name, "."+zone) }
	return slices.ContainsFunc(providers, func(p DNSProvider) bool {
		return slices.ContainsFunc(p.Names, in) && !slices.ContainsFunc(lowerZones(p, all), in)
	})
}

// listEntry is an entry of one of a kustomization's lists.
type listEntry struct{ list, entry string }

// platformExternalDNS, platformBridge, and platformIssuer are the platform parts that generated kustomizations
// bring once a cluster writes DNS (and, for the bridge and issuer, declares ACME issuers); a prefix stands for each
// provider's Component.
var (
	platformExternalDNS = []listEntry{
		{"resources", "../../autark8s/controllers/external-dns"},
		{"components", "../../autark8s/controllers/external-dns/provider/"},
	}
	platformBridge = []listEntry{
		{"resources", "../../autark8s/controllers/adi-bridge"},
	}
	platformIssuer = []listEntry{
		{"resources", "../../autark8s/configs/letsencrypt-dns01"},
		{"components", "../../autark8s/configs/letsencrypt-dns01/provider/"},
	}
)

type ownedList struct {
	file  string
	parts []listEntry
}

func legacyLists(controllers, configs string) []ownedList {
	return []ownedList{
		{controllers, platformExternalDNS},
		{configs, platformIssuer},
	}
}

func findListedEntry(root string, ownLists []ownedList) (file, list, entry string, err error) {
	for _, own := range ownLists {
		for _, part := range own.parts {
			values, err := kustomization.Values(filepath.Join(root, own.file), part.list)
			if errors.Is(err, os.ErrNotExist) {
				continue
			} else if err != nil {
				return "", "", "", err
			}
			for _, v := range values {
				if v = path.Clean(v); v == path.Clean(part.entry) || strings.HasSuffix(part.entry, "/") && strings.HasPrefix(v, part.entry) {
					return own.file, part.list, v, nil
				}
			}
		}
	}
	return "", "", "", nil
}

// HasLegacyDNSEntry reports whether a cluster's own kustomizations still list retired v0.1 DNS entries.
func HasLegacyDNSEntry(root, cluster string) (bool, error) {
	kdir := filepath.ToSlash(topology.KubernetesDir("", cluster))
	_, _, entry, err := findListedEntry(root, legacyLists(
		path.Join(kdir, "controllers", "kustomization.yaml"),
		path.Join(kdir, "configs", "kustomization.yaml"),
	))
	return entry != "", err
}

// refuseLegacyDNS unconditionally refuses retired v0.1 DNS entries in a cluster's own kustomizations.
func (p *Plan) refuseLegacyDNS(cluster, controllers, configs string) error {
	file, list, entry, err := findListedEntry(p.root, legacyLists(controllers, configs))
	if err != nil || entry == "" {
		return err
	}
	return fmt.Errorf("%s lists %s under %s, which was retired in v0.3.0: move the cluster on the last v0.2 release following %s (or remove the v0.1 entries and run `autark8s cluster sync %s --files-only`)", file, entry, list, LegacyDNSRunbook, cluster)
}

// refuseOwnBridge refuses adi-bridge in the cluster's own controllers kustomization when generated renders it.
func (p *Plan) refuseOwnBridge(controllers string) error {
	file, list, entry, err := findListedEntry(p.root, []ownedList{{controllers, platformBridge}})
	if err != nil || entry == "" {
		return err
	}
	return fmt.Errorf("%s lists %s under %s, which the cluster's DNS providers in autark8s.yaml bring: remove it there, as %s lists it", file, entry, list, Folder)
}

// noteConfigsGenerated ensures the cluster's configs kustomization exists and lists generated.
func (p *Plan) noteConfigsGenerated(configs string) error {
	if !exists(filepath.Join(p.root, configs)) {
		return fmt.Errorf("no %s: `autark8s cluster add` makes a cluster's Kubernetes folder", configs)
	}
	listed, err := p.listed(configs, generatedEntry.List, generatedEntry.Value)
	if err != nil {
		return err
	}
	if !listed {
		p.lists[configs] = append(p.lists[configs], generatedEntry)
	}
	return nil
}

// noteDNSEntries notes the files the cluster's own kustomizations must list: the writers' in controllers, generated
// in configs when any ClusterIssuer renders, and TSIG keys when ACME DNS-01 solvers are rendered.
func (p *Plan) noteDNSEntries(controllers, configs string, providers []DNSProvider, hasACMESolvers, hasIssuers bool) error {
	want := map[string][]kustomization.Entry{}
	if hasIssuers {
		if !exists(filepath.Join(p.root, configs)) {
			return fmt.Errorf("no %s: `autark8s cluster add` makes a cluster's Kubernetes folder", configs)
		}
		want[configs] = []kustomization.Entry{generatedEntry}
	}
	if hasACMESolvers {
		want[configs] = append(want[configs], kustomization.Entry{List: "resources", Value: TSIGFile, Comment: "The ADI bridge's TSIG keys, for the DNS-01 solvers."})
		want[controllers] = []kustomization.Entry{{List: "resources", Value: TSIGFile, Comment: "The ADI bridge's TSIG keys."}}
	}
	for _, d := range providers {
		want[controllers] = append(want[controllers], kustomization.Entry{List: "resources", Value: fmt.Sprintf(project.DNSWriterFile, d.Name), Comment: "The credentials external-dns and the ADI bridge write " + d.Name + " with."})
	}
	for _, file := range []string{controllers, configs} {
		for _, e := range want[file] {
			listed, err := p.listed(file, e.List, e.Value)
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
