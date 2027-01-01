// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package entail

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"text/template"

	"github.com/a-h-i/autark8s/cli/internal/kustomization"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

const (
	// SlackFile holds a Slack webhook for each tenant, in the folder of the ingest's LGTM: the Secret lgtm/alertmanager-slack.
	SlackFile = "alertmanager-slack.sops.yaml"
	// OwnConfigs is the folder of the tenants' own Alertmanager configs, in the folder of the ingest's LGTM.
	OwnConfigs = "alertmanager"
	// ConfigsMap is the ConfigMap Mimir's Alertmanager reads the tenants' configs from.
	ConfigsMap = "alertmanager-configs"

	// GrafanaPatch is the patch that gives Grafana its lists of the tenants.
	GrafanaPatch = "grafana-patch.yaml"
	mimirGateway = "http://mimir-gateway.lgtm.svc.cluster.local"
)

var (
	// TenantsEntry lists the derived folder in the kustomization of the ingest's LGTM.
	TenantsEntry = kustomization.Entry{List: "components", Value: Folder, Comment: "The tenants' Alertmanager configs, Grafana's lists of them and how long the stores keep telemetry, written by `autark8s cluster sync`."}
	// SlackEntry lists the Slack file there, while the project has one.
	SlackEntry = kustomization.Entry{List: "resources", Value: SlackFile, Comment: "Each tenant's Slack incoming webhook URL, under a key named after the tenant."}

	// tenantName is a name that can be the key of a ConfigMap, a tenant of Mimir and an entry of Grafana's list.
	tenantName = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9._-]*$`)

	//go:embed alertmanager-config.yaml.tmpl
	configText     string
	configTemplate = template.Must(template.New("config").Delims("[[", "]]").Parse(configText))
)

// Tenants is what a person is told about the ingest's tenants; the zero value is nothing.
type Tenants struct {
	// Ingest is the ingest's cluster.
	Ingest string
	// Nowhere are the tenants without a config of their own, while there is no Slack file: their alerts are sent nowhere.
	Nowhere []string
	// Slack is the file of the Slack webhooks, relative to the project's root.
	Slack string
	// Leaving are the tenants the plan takes out of the derived folder.
	Leaving []string
	// Unfilled are the tenants whose Slack key is empty.
	Unfilled []string
	// Unknown are the Slack keys that are no tenant's.
	Unknown []string
}

// LGTMFolder is the folder of the cluster's LGTM, relative to the project's root.
func LGTMFolder(cluster string) string { return path.Join("kubernetes", cluster, "apps", "lgtm") }

// TenantSet are the tenants of the project's own ingest.
type TenantSet struct {
	// All are every tenant, by name.
	All []string
	// Clusters are the tenants Grafana queries as clusters: all but the hosts.
	Clusters []string
	// Own are the tenants with an Alertmanager config of their own.
	Own []string
	// Derived are the tenants without regard to Own: the ingest's cluster, those that state signals, and the hosts.
	Derived []string
}

// ReadTenants reads who the tenants of the ingest's cluster are.
func ReadTenants(root, ingest string) (TenantSet, error) {
	p := newPlan(root)
	p.ingest.Cluster = ingest
	return p.tenants()
}

// tenants are those of the plan's ingest.
func (p *Plan) tenants() (TenantSet, error) {
	root, ingest := p.root, p.ingest.Cluster
	clusters := []string{ingest}
	entries, err := topology.EntryFiles(root)
	if err != nil {
		return TenantSet{}, err
	}
	for _, e := range entries {
		c, there, err := p.stated(e.Cluster)
		if err != nil {
			return TenantSet{}, err
		}
		if !there {
			continue
		}
		signals, err := c.Signals()
		if err != nil {
			return TenantSet{}, err
		}
		if len(signals) > 0 {
			clusters = append(clusters, e.Cluster)
		}
	}
	own, err := configsIn(root, path.Join(LGTMFolder(ingest), OwnConfigs))
	if err != nil {
		return TenantSet{}, err
	}
	derived := sorted(append(clusters, project.HostsUser))
	for _, name := range own {
		if name != project.HostsUser {
			clusters = append(clusters, name)
		}
	}
	return TenantSet{All: sorted(append(clusters, project.HostsUser)), Clusters: sorted(clusters), Own: own, Derived: derived}, nil
}

// sorted is a sorted copy of names, each once.
func sorted(names []string) []string { return slices.Compact(slices.Sorted(slices.Values(names))) }

// configsIn are the tenants with a config in the folder; hidden files are an editor's.
func configsIn(root, folder string) ([]string, error) {
	files, err := os.ReadDir(filepath.Join(root, folder))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var names []string
	for _, f := range files {
		name, isConfig := strings.CutSuffix(f.Name(), ".yaml")
		if !isConfig || f.IsDir() || strings.HasPrefix(name, ".") {
			continue
		}
		if !tenantName.MatchString(name) {
			return nil, fmt.Errorf("%s: %q can't be a tenant: name the file after the tenant, with letters, digits, dots, dashes and underscores", path.Join(folder, f.Name()), name)
		}
		names = append(names, name)
	}
	return names, nil
}

// ForTenants compares the derived folder of the ingest's LGTM with the whole project, as it is without the configs of their own of the
// tenants in without. It leaves the kustomization of LGTM to the caller, and changes nothing.
func ForTenants(root string, ingest project.Ingest, without []string) (Plan, error) {
	p := newPlan(root)
	p.ingest = ingest
	tenants, err := p.tenants()
	if err != nil {
		return p, err
	}
	keys, err := SlackKeys(root, ingest.Cluster)
	if err != nil {
		return p, err
	}
	tenants.Own = slices.DeleteFunc(tenants.Own, func(t string) bool { return slices.Contains(without, t) })
	if p.periods, err = ReadPeriods(root); err != nil {
		return p, err
	}
	return p, p.deriveTenants(tenants, keys)
}

// receives says whether the ingest is a cluster of the project that runs LGTM, or is about to.
func receives(root string, ingest project.Ingest, about bool) (bool, error) {
	if ingest.Cluster == "" || about {
		return ingest.Cluster != "", nil
	}
	return project.RunsLGTM(root, ingest.Cluster)
}

// planTenants brings the derived folder of the ingest's LGTM in line with the whole project.
func (p *Plan) planTenants() error {
	lgtm, err := receives(p.root, p.ingest, p.passwords.receives)
	if err != nil || !lgtm {
		return err
	}
	own := ownKustomization(p.root, p.ingest.Cluster)
	there := exists(filepath.Join(p.root, own))
	if !there && !p.passwords.receives {
		return nil
	}
	if err := refuseListedTenants(p.root, own); err != nil {
		return err
	}
	tenants, err := p.tenants()
	if err != nil {
		return err
	}
	keys, err := SlackKeys(p.root, p.ingest.Cluster)
	if err != nil {
		return err
	}
	p.noteSlack(tenants, keys)
	if err := p.deriveTenants(tenants, keys); err != nil {
		return err
	}
	return p.listDerived(own, keys != nil)
}

// deriveTenants compares the files of the derived folder with what the tenants and the filled Slack keys make of them.
func (p *Plan) deriveTenants(tenants TenantSet, keys map[string]bool) error {
	generated := path.Join(LGTMFolder(p.ingest.Cluster), Folder)
	files, err := derivedFiles(p.root, p.ingest.Cluster, tenants, keys, p.periods)
	if err != nil {
		return err
	}
	for _, f := range files {
		if err := p.compare(path.Join(generated, f.name), f.content); err != nil {
			return err
		}
	}
	before, err := configsIn(p.root, path.Join(generated, OwnConfigs))
	if err != nil {
		return err
	}
	for _, tenant := range before {
		if !slices.Contains(tenants.All, tenant) {
			p.Tenants.Leaving = append(p.Tenants.Leaving, tenant)
			if err := p.compare(path.Join(generated, configFile(tenant)), nil); err != nil {
				return err
			}
		}
	}
	return nil
}

// listDerived lists the derived folder in the person's kustomization, and the Slack file while it is there.
func (p *Plan) listDerived(own string, slack bool) error {
	if err := p.listFolder(own); err != nil {
		return err
	}
	if slack {
		return p.addEntries(own, SlackEntry)
	}
	return p.removeEntry(own, SlackEntry)
}

// listFolder lists the derived folder in the person's kustomization of LGTM.
func (p *Plan) listFolder(own string) error {
	return p.addEntries(own, TenantsEntry)
}

// SlackKeys are the keys of the Slack file of the cluster's LGTM, each with whether it is filled; nil without the file. It needs no
// age key.
func SlackKeys(root, cluster string) (map[string]bool, error) {
	rel := path.Join(LGTMFolder(cluster), SlackFile)
	raw, err := os.ReadFile(filepath.Join(root, rel))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	s, err := parseSecret(rel, raw)
	if err != nil {
		return nil, err
	}
	keys := map[string]bool{}
	for _, values := range []map[string]string{s.StringData, s.Data} {
		for key := range values {
			keys[key] = s.value(key) != ""
		}
	}
	return keys, nil
}

func (p *Plan) noteSlack(tenants TenantSet, keys map[string]bool) {
	p.Tenants.Ingest = p.ingest.Cluster
	if keys == nil {
		p.Tenants.Nowhere = slices.DeleteFunc(slices.Clone(tenants.All), func(t string) bool { return slices.Contains(tenants.Own, t) })
	}
	p.Tenants.Slack = path.Join(LGTMFolder(p.ingest.Cluster), SlackFile)
	for key, filled := range keys {
		switch {
		case !slices.Contains(tenants.All, key):
			p.Tenants.Unknown = append(p.Tenants.Unknown, key)
		case !filled && !slices.Contains(tenants.Own, key):
			p.Tenants.Unfilled = append(p.Tenants.Unfilled, key)
		}
	}
	slices.Sort(p.Tenants.Unknown)
	slices.Sort(p.Tenants.Unfilled)
}

// derivedFile is a file of the derived folder, by its path in it.
type derivedFile struct {
	name    string
	content []byte
}

func configFile(tenant string) string { return path.Join(OwnConfigs, tenant+".yaml") }

// derivedSource is what the header of a derived file says it comes from.
const derivedSource = "the project's clusters"

// derivedFiles are all files of the derived folder, the component that lists the others last.
func derivedFiles(root, ingest string, tenants TenantSet, slack map[string]bool, stated Periods) ([]derivedFile, error) {
	configs, err := tenantConfigs(root, ingest, tenants, slack)
	if err != nil {
		return nil, err
	}
	grafana, err := render(derivedSource, []any{grafanaPatch(tenants)})
	if err != nil {
		return nil, err
	}
	retention, err := renderRetention(stated)
	if err != nil {
		return nil, err
	}
	names := make([]string, len(configs))
	for i, c := range configs {
		names[i] = c.name
	}
	list, err := render(derivedSource, []any{derivedComponent(names, []string{GrafanaPatch, RetentionPatch})})
	if err != nil {
		return nil, err
	}
	return append(configs, derivedFile{GrafanaPatch, grafana}, derivedFile{RetentionPatch, retention}, derivedFile{"kustomization.yaml", list}), nil
}

// tenantConfigs are the tenants' Alertmanager configs: a tenant's own with LF line ends, or one that sends to Slack when its key is filled
// and nowhere otherwise.
func tenantConfigs(root, ingest string, tenants TenantSet, slack map[string]bool) ([]derivedFile, error) {
	var out []derivedFile
	for _, tenant := range tenants.All {
		var content []byte
		var err error
		if slices.Contains(tenants.Own, tenant) {
			content, err = os.ReadFile(filepath.Join(root, LGTMFolder(ingest), configFile(tenant)))
			content = yamledit.WithLF(content)
		} else {
			content, err = derivedConfig(tenant, tenant == ingest, slack[tenant])
		}
		if err != nil {
			return nil, err
		}
		out = append(out, derivedFile{configFile(tenant), content})
	}
	return out, nil
}

// derivedConfig is the Alertmanager config of a tenant without one of its own. self is the ingest's own tenant, whose Watchdog feeds
// the dead man's switch.
func derivedConfig(tenant string, self, slack bool) ([]byte, error) {
	var out bytes.Buffer
	err := configTemplate.Execute(&out, struct {
		Tenant      string
		Self, Slack bool
	}{tenant, self, slack})
	return out.Bytes(), err
}

// derivedComponent is the kustomization of the derived folder with these files of configs and patches.
func derivedComponent(configs, patches []string) any {
	type options struct {
		DisableNameSuffixHash bool              `yaml:"disableNameSuffixHash"`
		Labels                map[string]string `yaml:"labels"`
	}
	type generator struct {
		Name      string   `yaml:"name"`
		Namespace string   `yaml:"namespace"`
		Options   options  `yaml:"options"`
		Files     []string `yaml:"files"`
	}
	var made []generator
	if len(configs) > 0 {
		made = []generator{{ConfigsMap, "lgtm", options{true, map[string]string{"autark8s.org/alertmanager-config": "true"}}, configs}}
	}
	var listed []map[string]string
	for _, p := range patches {
		listed = append(listed, map[string]string{"path": p})
	}
	return struct {
		APIVersion string              `yaml:"apiVersion"`
		Kind       string              `yaml:"kind"`
		Patches    []map[string]string `yaml:"patches"`
		ConfigMaps []generator         `yaml:"configMapGenerator,omitempty"`
	}{"kustomize.config.k8s.io/v1alpha1", "Component", listed, made}
}

// The keys of Grafana's values that the derived folder states.
const (
	TenantListEnv       = "OBSERVABILITY_CLUSTER_TENANTS"
	AlertSourcesFile    = "alertmanagers.yaml"
	RuleSourcesFile     = "mimir-rules.yaml"
	tenantHeader        = "X-Scope-OrgID"
	sourcesAPIVersion   = 1
	alertmanagerPerName = "Alertmanager (%s)"
	rulesPerName        = "Mimir rules (%s)"
)

// DataSource is a data source of Grafana's that asks for one tenant.
type DataSource struct {
	Name   string            `yaml:"name"`
	UID    string            `yaml:"uid"`
	Type   string            `yaml:"type"`
	URL    string            `yaml:"url"`
	JSON   any               `yaml:"jsonData"`
	Secure map[string]string `yaml:"secureJsonData"`
}

// AlertSources are the data sources of the tenants' alerts: Alertmanager's API takes one tenant a request.
func AlertSources(tenants TenantSet) []DataSource {
	type settings struct {
		Implementation string `yaml:"implementation"`
		Managed        bool   `yaml:"handleGrafanaManagedAlerts"`
		Header         string `yaml:"httpHeaderName1"`
	}
	var out []DataSource
	for _, t := range tenants.All {
		out = append(out, DataSource{fmt.Sprintf(alertmanagerPerName, t), "alertmanager-" + t, "alertmanager", mimirGateway,
			settings{"mimir", false, tenantHeader}, map[string]string{"httpHeaderValue1": t}})
	}
	return out
}

// RuleSources are the data sources of the clusters' rules: the ruler takes one tenant a request.
func RuleSources(tenants TenantSet) []DataSource {
	type settings struct {
		Header   string `yaml:"httpHeaderName1"`
		Type     string `yaml:"prometheusType"`
		Manage   bool   `yaml:"manageAlerts"`
		Interval string `yaml:"timeInterval"`
	}
	var out []DataSource
	for _, t := range tenants.Clusters {
		out = append(out, DataSource{fmt.Sprintf(rulesPerName, t), "mimir-rules-" + t, "prometheus", mimirGateway + "/prometheus",
			settings{tenantHeader, "Mimir", true, "60s"}, map[string]string{"httpHeaderValue1": t}})
	}
	return out
}

// grafanaPatch gives Grafana the clusters it queries, and each tenant's data sources; a pruned one goes when its tenant does.
func grafanaPatch(tenants TenantSet) any {
	type sources struct {
		APIVersion  int          `yaml:"apiVersion"`
		Prune       bool         `yaml:"prune"`
		DataSources []DataSource `yaml:"datasources"`
	}
	type values struct {
		Env         map[string]string  `yaml:"env"`
		DataSources map[string]sources `yaml:"datasources"`
	}
	type spec struct {
		Values values `yaml:"values"`
	}
	return struct {
		APIVersion string            `yaml:"apiVersion"`
		Kind       string            `yaml:"kind"`
		Metadata   map[string]string `yaml:"metadata"`
		Spec       spec              `yaml:"spec"`
	}{"helm.toolkit.fluxcd.io/v2", "HelmRelease", map[string]string{"name": "grafana", "namespace": "lgtm"}, spec{values{
		map[string]string{TenantListEnv: strings.Join(tenants.Clusters, "|")},
		map[string]sources{
			AlertSourcesFile: {sourcesAPIVersion, true, AlertSources(tenants)},
			RuleSourcesFile:  {sourcesAPIVersion, true, RuleSources(tenants)},
		},
	}}}
}

// CheckTenants refuses a project whose ingest still lists its tenants by hand, which `autark8s update` moves. It reads the project alone.
func CheckTenants(root string, ingest project.Ingest) error {
	lgtm, err := receives(root, ingest, false)
	if err != nil || !lgtm {
		return err
	}
	return refuseListedTenants(root, ownKustomization(root, ingest.Cluster))
}

// refuseListedTenants refuses a project whose own kustomization of LGTM still makes the ConfigMap of the tenants' configs.
func refuseListedTenants(root, own string) error {
	if !exists(filepath.Join(root, own)) {
		return nil
	}
	k, err := readOverlay(filepath.Join(root, path.Dir(own)))
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(k.ConfigMaps, func(g generator) bool { return g.Name == ConfigsMap }) {
		return nil
	}
	folder := path.Dir(own)
	return fmt.Errorf("this project lists its ingest's tenants by hand: %s makes %s, which `autark8s cluster sync` now derives in %s/%s\n"+
		"run `autark8s update`; it changes nothing on a project that is on this release already, which you move by hand:\n"+
		"  take the generator of %s out of %s;\n"+
		"  take %s, %s and %s out of %s/%s;\n"+
		"  delete each file of %s/%s that you did not change: one that stays is the tenant's own config, and wins;\n"+
		"  then run `autark8s cluster sync <cluster> --files-only`",
		own, ConfigsMap, folder, Folder, ConfigsMap, own, TenantListEnv, AlertSourcesFile, RuleSourcesFile, folder, GrafanaPatch, folder, OwnConfigs)
}
