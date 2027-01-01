// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package entail

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/kustomization"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/storepatch"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// RetentionPatch is the patch in the derived folder that gives the platform's input `retention` the periods the project states.
const RetentionPatch = "retention-patch.yaml"

// Periods are how long signals are kept: for every tenant, and for those with periods of their own.
type Periods struct {
	Clusters topology.Retention            `yaml:"clusters,omitempty"`
	Tenants  map[string]topology.Retention `yaml:"tenants,omitempty"`
}

// platformPeriods are the periods of the platform's input, kubernetes/apps/lgtm/retention/input.yaml.
var platformPeriods = Periods{
	Clusters: topology.Retention{"metrics": "30d", "logs": "720h", "traces": "336h", "audit": "8760h"},
	Tenants:  map[string]topology.Retention{topology.HostsTenant: {"metrics": "8760h", "logs": "8760h", "audit": "8760h"}},
}

// over is p laid over the periods below.
func (p Periods) over(below Periods) Periods {
	out := Periods{Clusters: topology.Retention{}, Tenants: map[string]topology.Retention{}}
	for _, layer := range []Periods{below, p} {
		maps.Copy(out.Clusters, layer.Clusters)
		for tenant, own := range layer.Tenants {
			if out.Tenants[tenant] == nil {
				out.Tenants[tenant] = topology.Retention{}
			}
			maps.Copy(out.Tenants[tenant], own)
		}
	}
	return out
}

func (p Periods) states() bool { return len(p.Clusters)+len(p.Tenants) > 0 }

// InForce are the periods in force where the project states p.
func (p Periods) InForce() Periods { return p.over(platformPeriods) }

// Of is the period in force of the tenant's signal, as it is written.
func (p Periods) Of(tenant, signal string) string {
	if own := p.Tenants[tenant][signal]; own != "" {
		return own
	}
	return p.Clusters[signal]
}

// StatedBy is the period in force for the tenant's signal where the project states p, and who states it: the cluster, the project or
// the platform. An empty tenant is every cluster without a period of its own.
func (p Periods) StatedBy(tenant, signal string) (time.Duration, string) {
	by := "platform"
	switch {
	case tenant == topology.HostsTenant:
		if p.Tenants[tenant][signal] != "" {
			by = "project"
		}
	case p.Tenants[tenant][signal] != "":
		by = "cluster"
	case p.Clusters[signal] != "":
		by = "project"
	}
	return length(p.InForce().Of(tenant, signal)), by
}

// Retention is what a person is told about how long telemetry is kept; the zero value is nothing.
type Retention struct {
	// Shorter are the periods the plan makes shorter, by tenant and signal.
	Shorter []Shorter
	// Stacks are the clusters whose stores the periods in Shorter are of.
	Stacks []string
	// Unread are the derived files that can't be read, so that no period in them is compared.
	Unread []string
	// Unapplied says the project states periods and none of its clusters runs LGTM.
	Unapplied bool
	// Unreached are the clusters whose LGTM the stated periods don't reach, as it has no folder of its own.
	Unreached []string
	// Unsent are the signals each cluster has a period for and does not send.
	Unsent map[string][]string
	// Passed are the patches of Tempo's defaults or its tenant "*", each with the clusters it does not reach.
	Passed map[string][]string
}

// Shorter is a period that becomes shorter. An empty tenant is every one without a period of its own.
type Shorter struct {
	Tenant, Signal string
	From, To       time.Duration
}

// ReadPeriods reads the periods the project states.
func ReadPeriods(root string) (Periods, error) { return readPeriods(root, os.ReadFile) }

// readPeriods is ReadPeriods with the files' content taken from read.
func readPeriods(root string, read topology.Reader) (Periods, error) {
	raw, err := read(filepath.Join(root, project.File))
	if err != nil {
		return Periods{}, err
	}
	settings, err := yamledit.Parse(raw)
	if err != nil {
		return Periods{}, fmt.Errorf("%s: %w", project.File, err)
	}
	clusters, hosts, err := project.ParseRetention(settings.Docs()[0])
	if err != nil {
		return Periods{}, err
	}
	names, err := topology.Clusters(root)
	if err != nil {
		return Periods{}, err
	}
	var all []topology.Cluster
	for _, name := range names {
		c, err := topology.ReadClusterFrom(read, root, name)
		if err != nil {
			return Periods{}, err
		}
		all = append(all, c)
	}
	return periodsOf(clusters, hosts, all)
}

// periodsOf are the periods stated for all clusters together, for the hosts, and by each cluster for itself.
func periodsOf(clusters, hosts topology.Retention, all []topology.Cluster) (Periods, error) {
	p := Periods{Clusters: clusters, Tenants: map[string]topology.Retention{}}
	if len(hosts) > 0 {
		p.Tenants[topology.HostsTenant] = hosts
	}
	for _, c := range all {
		own, err := c.Retention()
		if err != nil {
			return p, err
		}
		if len(own) > 0 {
			p.Tenants[c.Name] = own
		}
	}
	return p, nil
}

// forInput are the stated periods as the platform's input takes them. A tenant whose audit is kept as long as the clusters' is given
// the clusters' own text, as the template gives any other text a rule of its own.
func (p Periods) forInput() Periods {
	out := p.over(Periods{})
	if traces := out.Clusters["traces"]; traces != "" {
		out.Clusters["traces"] = goDuration(traces)
	}
	audit := out.InForce().Clusters["audit"]
	for tenant, own := range out.InForce().Tenants {
		if own["audit"] == "" || own["audit"] == audit || length(own["audit"]) != length(audit) {
			continue
		}
		if out.Tenants[tenant] == nil {
			out.Tenants[tenant] = topology.Retention{}
		}
		out.Tenants[tenant]["audit"] = audit
	}
	return out
}

// ownRules are the tenants that need an audit rule of their own.
func (p Periods) ownRules() []string {
	in := p.InForce()
	return slices.DeleteFunc(slices.Sorted(maps.Keys(in.Tenants)), func(tenant string) bool {
		return length(in.Of(tenant, "audit")) == length(in.Clusters["audit"])
	})
}

// goDuration is the period as Go reads it, which has no days: Tempo takes its default so.
func goDuration(period string) string {
	if _, err := time.ParseDuration(period); err == nil {
		return period
	}
	d := length(period)
	switch {
	case d%time.Hour == 0:
		return fmt.Sprintf("%dh", d/time.Hour)
	case d%time.Second != 0:
		// A Prometheus duration has no fraction of a second.
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	return d.String()
}

// length is how long the period lasts; zero for what is none.
func length(period string) time.Duration {
	d, err := topology.Period(period)
	if err != nil {
		return 0
	}
	return d
}

// retentionPatch gives the platform's input the stated periods.
func retentionPatch(stated Periods) any {
	type spec struct {
		Values Periods `yaml:"defaultValues"`
	}
	return struct {
		APIVersion string            `yaml:"apiVersion"`
		Kind       string            `yaml:"kind"`
		Metadata   map[string]string `yaml:"metadata"`
		Spec       spec              `yaml:"spec"`
	}{"fluxcd.controlplane.io/v1", "ResourceSetInputProvider", map[string]string{"name": "retention", "namespace": "lgtm"}, spec{stated.forInput()}}
}

func renderRetention(stated Periods) ([]byte, error) {
	return render("observability.retention in "+project.File+" and telemetry.retention of the clusters", []any{retentionPatch(stated)})
}

// derivedPeriods are the periods in force by the derived folder of the cluster's LGTM, and whether they can be read: the platform's
// where there is no such file or it is no patch.
func (p *Plan) derivedPeriods(cluster string) (periods Periods, readable bool, err error) {
	raw, err := p.text(path.Join(LGTMFolder(cluster), Folder, RetentionPatch))
	if errors.Is(err, os.ErrNotExist) {
		return Periods{}.InForce(), true, nil
	} else if err != nil {
		return Periods{}, false, err
	}
	var patch struct {
		Spec struct {
			Values Periods `yaml:"defaultValues"`
		} `yaml:"spec"`
	}
	if decode(raw, &patch) != nil {
		return Periods{}.InForce(), false, nil
	}
	return patch.Spec.Values.InForce(), true, nil
}

// LGTMStacks are the clusters of the project that run LGTM, and those of them with the folder the periods are derived into.
func LGTMStacks(root string) (all, derived []string, err error) {
	entries, err := topology.EntryFiles(root)
	if err != nil {
		return nil, nil, err
	}
	for _, e := range entries {
		runs, err := project.RunsLGTM(root, e.Cluster)
		if err != nil {
			return nil, nil, err
		}
		if !runs {
			continue
		}
		all = append(all, e.Cluster)
		if exists(kustomization.File(filepath.Join(root, LGTMFolder(e.Cluster)))) {
			derived = append(derived, e.Cluster)
		}
	}
	return all, derived, nil
}

// planRetention works out the periods every LGTM of the project gets, and brings the derived folder of each in line but for the
// ingest's, which planTenants writes.
func (p *Plan) planRetention(used *model.Resolved) error {
	c := used.Cluster
	stated, err := periodsOf(used.Settings.ClusterRetention, used.Settings.HostRetention, used.Clusters)
	if err != nil {
		return err
	}
	p.periods = stated
	all, stacks, err := LGTMStacks(p.root)
	if err != nil {
		return err
	}
	if p.Stack.Listed {
		all, stacks = append(all, p.cluster), append(stacks, p.cluster)
	}
	p.Retention = notesOn(stated, all, stacks)
	if own := stated.Tenants[c.Name]; own != nil && !p.Alloy.ByHand {
		if p.Retention.Unsent, err = unsent(c, own); err != nil {
			return err
		}
	}
	if err := p.checkEveryStack(all, stacks); err != nil {
		return err
	}
	for _, stack := range stacks {
		// A stack that was never listed has no data that a shorter period deletes.
		isNew := p.Stack.Listed && stack == p.cluster && !exists(filepath.Join(p.root, LGTMFolder(stack), Folder, RetentionPatch))
		if !isNew {
			if err := p.noteShorter(stack); err != nil {
				return err
			}
		}
		if stack == p.ingest.Cluster {
			continue
		}
		if err := p.deriveStack(stack); err != nil {
			return err
		}
	}
	return nil
}

// checkEveryStack is checkStorePatches for all clusters that run LGTM, by those of them with a derived folder, which the periods reach.
func (p *Plan) checkEveryStack(all, derived []string) error {
	for _, stack := range all {
		reach := Periods{}
		if slices.Contains(derived, stack) {
			reach = p.periods
		}
		if err := p.checkStorePatches(stack, reach); err != nil {
			return err
		}
	}
	return nil
}

// ForStatedRetention plans the changes in files, which state a period or take one out, with the derived folder of every LGTM of the
// project. It refuses what a sync refuses of a person's patches, and changes nothing yet.
func ForStatedRetention(root string, files *model.Files, ingest project.Ingest) (Plan, error) {
	p := ForFiles(root, files)
	p.ingest = ingest
	var err error
	if p.periods, err = readPeriods(root, files.Text); err != nil {
		return p, err
	}
	all, stacks, err := LGTMStacks(root)
	if err != nil {
		return p, err
	}
	p.Retention = notesOn(p.periods, all, stacks)
	p.Retention.Unapplied = len(all) == 0
	if err := p.checkEveryStack(all, stacks); err != nil {
		return p, err
	}
	for _, stack := range stacks {
		if stack == ingest.Cluster {
			if err := refuseListedTenants(root, ownKustomization(root, stack)); err != nil {
				return p, err
			}
		}
		if err := p.noteShorter(stack); err != nil {
			return p, err
		}
	}
	return p, p.deriveStacks(stacks)
}

// ForRetention brings the periods in the derived folder of every LGTM of the project in line with what is stated, and changes
// nothing yet. It does not look at a person's patches.
func ForRetention(root string, ingest project.Ingest) (Plan, error) {
	p := newPlan(root)
	p.ingest = ingest
	var err error
	if p.periods, err = ReadPeriods(root); err != nil {
		return p, err
	}
	_, stacks, err := LGTMStacks(root)
	if err != nil {
		return p, err
	}
	return p, p.deriveStacks(stacks)
}

// deriveStacks brings the derived folder of each LGTM in line with the plan's periods, and that of the ingest's with the tenants too.
func (p *Plan) deriveStacks(stacks []string) error {
	for _, stack := range stacks {
		if stack != p.ingest.Cluster {
			if err := p.deriveStack(stack); err != nil {
				return err
			}
			continue
		}
		tenants, err := ReadTenants(p.root, stack)
		if err != nil {
			return err
		}
		keys, err := SlackKeys(p.root, stack)
		if err != nil {
			return err
		}
		if err := p.deriveTenants(tenants, keys); err != nil {
			return err
		}
		if err := p.listFolder(ownKustomization(p.root, stack)); err != nil {
			return err
		}
	}
	return nil
}

// ownKustomization is the person's kustomization of the cluster's LGTM, relative to the project's root.
func ownKustomization(root, cluster string) string {
	folder := LGTMFolder(cluster)
	return path.Join(folder, filepath.Base(kustomization.File(filepath.Join(root, folder))))
}

// notesOn says where stated periods have no effect, by the clusters that run LGTM and those of them with a derived folder.
func notesOn(stated Periods, all, derived []string) Retention {
	if !stated.states() {
		return Retention{}
	}
	return Retention{Unapplied: len(all) == 0, Unreached: slices.DeleteFunc(slices.Clone(all), func(c string) bool { return slices.Contains(derived, c) })}
}

// unsent are the signals the cluster has a period for and does not send.
func unsent(c topology.Cluster, own topology.Retention) (map[string][]string, error) {
	sends, err := c.Signals()
	if err != nil {
		return nil, err
	}
	names := slices.DeleteFunc(topology.SignalNames(), func(s string) bool { return own[s] == "" || slices.Contains(sends, s) })
	if len(names) == 0 {
		return nil, nil
	}
	return map[string][]string{c.Name: names}, nil
}

// RetentionNotes is what to say of the periods the project states, as its files are.
func RetentionNotes(root string) (Retention, error) {
	p := model.Open(root)
	settings, err := p.Settings()
	if err != nil {
		return Retention{}, err
	}
	forClusters, forHosts, err := settings.Retention()
	if err != nil {
		return Retention{}, err
	}
	names, err := p.Clusters()
	if err != nil {
		return Retention{}, err
	}
	clusters := map[string]topology.Cluster{}
	for _, name := range names {
		c, err := p.Cluster(name)
		if err != nil {
			return Retention{}, err
		}
		if clusters[name], err = c.Read("telemetry"); err != nil {
			return Retention{}, err
		}
	}
	stated, err := periodsOf(forClusters, forHosts, slices.Collect(maps.Values(clusters)))
	if err != nil {
		return Retention{}, err
	}
	all, derived, err := LGTMStacks(root)
	if err != nil {
		return Retention{}, err
	}
	notes := notesOn(stated, all, derived)
	notes.Unsent = map[string][]string{}
	for name, own := range stated.Tenants {
		if name == topology.HostsTenant {
			continue
		}
		if byHand, err := project.ListsAlloy(root, name); err != nil && !errors.Is(err, os.ErrNotExist) {
			return Retention{}, err
		} else if byHand {
			continue
		}
		of, err := unsent(clusters[name], own)
		if err != nil {
			return Retention{}, err
		}
		maps.Copy(notes.Unsent, of)
	}
	return notes, nil
}

// noteShorter notes each period that the plan makes shorter in the cluster's LGTM.
func (p *Plan) noteShorter(stack string) error {
	before, readable, err := p.derivedPeriods(stack)
	if err != nil {
		return err
	}
	if !readable {
		p.Retention.Unread = append(p.Retention.Unread, path.Join(LGTMFolder(stack), Folder, RetentionPatch))
	}
	tenants, err := topology.Clusters(p.root)
	if err != nil {
		return err
	}
	for _, folder := range []string{OwnConfigs, path.Join(Folder, OwnConfigs)} {
		names, err := configsIn(p.root, path.Join(LGTMFolder(stack), folder))
		if err != nil {
			return err
		}
		tenants = append(tenants, names...)
	}
	if p.cluster != "" {
		tenants = append(tenants, p.cluster)
	}
	tenants = slices.AppendSeq(tenants, maps.Keys(before.Tenants))
	after := p.periods.InForce()
	var shorter []Shorter
	for _, tenant := range sorted(tenants) {
		for _, signal := range topology.SignalNames() {
			from, to := length(before.Of(tenant, signal)), length(after.Of(tenant, signal))
			if to >= from || tenant == topology.HostsTenant && signal == "traces" {
				continue
			}
			shorter = append(shorter, Shorter{tenant, signal, from, to})
		}
	}
	// A writer of another project may have no Alertmanager config here, and so no name.
	for _, signal := range topology.SignalNames() {
		from, to := length(before.Clusters[signal]), length(after.Clusters[signal])
		shown := slices.ContainsFunc(shorter, func(s Shorter) bool {
			return s.Tenant != topology.HostsTenant && s.Signal == signal && s.From == from && s.To == to
		})
		if to < from && !shown {
			shorter = append(shorter, Shorter{"", signal, from, to})
		}
	}
	for _, s := range shorter {
		if !slices.Contains(p.Retention.Shorter, s) {
			p.Retention.Shorter = append(p.Retention.Shorter, s)
		}
	}
	if len(shorter) > 0 {
		p.Retention.Stacks = append(p.Retention.Stacks, stack)
	}
	return nil
}

// deriveStack brings the derived folder of an LGTM that is not the ingest's in line with the periods. What the folder has of tenants
// stays, as its stores still hold their data.
func (p *Plan) deriveStack(stack string) error {
	generated := path.Join(LGTMFolder(stack), Folder)
	tenants, err := configsIn(p.root, path.Join(generated, OwnConfigs))
	if err != nil {
		return err
	}
	var configs []string
	for _, t := range tenants {
		configs = append(configs, configFile(t))
	}
	patches := []string{RetentionPatch}
	if exists(filepath.Join(p.root, generated, GrafanaPatch)) {
		patches = []string{GrafanaPatch, RetentionPatch}
	}
	list, err := render(derivedSource, []any{derivedComponent(configs, patches)})
	if err != nil {
		return err
	}
	retention, err := renderRetention(p.periods)
	if err != nil {
		return err
	}
	for _, f := range []derivedFile{{RetentionPatch, retention}, {"kustomization.yaml", list}} {
		if err := p.compare(path.Join(generated, f.name), f.content); err != nil {
			return err
		}
	}
	return p.listFolder(ownKustomization(p.root, stack))
}

// checkStorePatches refuses what Refused has for the cluster's LGTM, and notes a patch of what Tempo holds every tenant to
// that does not reach a cluster. periods are those that reach the LGTM.
func (p *Plan) checkStorePatches(stack string, periods Periods) error {
	folders := []string{path.Join("kubernetes", stack, "apps")}
	if p.Stack.Listed && stack == p.cluster {
		folders = append(folders, LGTMFolder(stack))
	}
	patches, err := storepatch.Read(p.root, path.Join(LGTMFolder(stack), Folder), folders...)
	if err != nil {
		return err
	}
	if refused := Refused(patches, periods); len(refused) > 0 {
		return fmt.Errorf("%s %s", refused[0].File, refused[0].Why)
	}
	var traces []string
	for tenant, own := range periods.Tenants {
		if own["traces"] != "" {
			traces = append(traces, tenant)
		}
	}
	slices.Sort(traces)
	for _, patch := range patches {
		// Tempo reads the tenant's entry, or else that of the tenant "*", or else the defaults.
		everyones := sets(patch, "tempo", "overrides", "defaults") || sets(patch, "tempo", "per_tenant_overrides", "*")
		if patch.Release == "tempo" && len(traces) > 0 && everyones {
			if p.Retention.Passed == nil {
				p.Retention.Passed = map[string][]string{}
			}
			p.Retention.Passed[patch.File] = traces
		}
	}
	return nil
}

// RefusedPatch is a person's patch that the periods can't be derived beside, and why, as the rest of a sentence about it.
type RefusedPatch struct{ File, Why string }

// Refused are the patches that take a store's periods away, and those of Loki's default rules that a period would switch off for a
// tenant.
func Refused(patches []storepatch.Patch, periods Periods) []RefusedPatch {
	var out []RefusedPatch
	for _, store := range storepatch.Releases {
		if file := losesPeriods(patches, store); file != "" {
			out = append(out, RefusedPatch{file, fmt.Sprintf("takes the ConfigMap %[1]s-retention out of `spec.valuesFrom` of the HelmRelease %[1]s, which reads there how long it keeps telemetry. The chart's own period would hold: a day in Tempo, and for ever in Mimir and Loki. A list in a patch replaces the platform's, so put `{ kind: ConfigMap, name: %[1]s-retention }` first in yours", store)})
		}
	}
	rules := periods.ownRules()
	for _, patch := range patches {
		if patch.Release == "loki" && len(rules) > 0 && sets(patch, "loki", "limits_config", "retention_stream") {
			out = append(out, RefusedPatch{patch.File, whyOwnRules(rules, periods.InForce())})
		}
	}
	return out
}

// losesPeriods is the file of the patch after which the store's HelmRelease no longer reads its periods; empty when it does.
func losesPeriods(patches []storepatch.Patch, store string) string {
	name, file := store+"-retention", ""
	release := PlatformValues()
	release["spec"].(map[string]any)["valuesFrom"] = []any{map[string]any{"kind": "ConfigMap", "name": name}}
	for _, patch := range patches {
		if patch.Release != store {
			continue
		}
		release, _ = patch.Apply(release)
		from, _ := storepatch.At(release, "spec", "valuesFrom").([]any)
		reads := slices.ContainsFunc(from, func(entry any) bool {
			return storepatch.At(entry, "kind") == "ConfigMap" && storepatch.At(entry, "name") == name
		})
		if reads {
			file = ""
		} else if file == "" {
			file = patch.File
		}
	}
	return file
}

// PlatformValues are the parts of a store's HelmRelease that hold periods, as the platform has them: maps without a period.
func PlatformValues() map[string]any {
	return map[string]any{"spec": map[string]any{"values": map[string]any{
		"mimir":         map[string]any{"structuredConfig": map[string]any{"limits": map[string]any{}}},
		"runtimeConfig": map[string]any{"overrides": map[string]any{}},
		"loki":          map[string]any{"limits_config": map[string]any{}, "runtimeConfig": map[string]any{"overrides": map[string]any{}}},
		"tempo":         map[string]any{"overrides": map[string]any{"defaults": map[string]any{"metrics_generator": map[string]any{"processors": []any{"service-graphs", "span-metrics"}}}}},
	}}}
}

// sets says whether the patch changes the value at the path of the release's values.
func sets(patch storepatch.Patch, keys ...string) bool {
	at := append([]string{"spec", "values"}, keys...)
	was := storepatch.At(PlatformValues(), at...)
	patched, _ := patch.Apply(PlatformValues())
	return !reflect.DeepEqual(was, storepatch.At(patched, at...))
}

func whyOwnRules(tenants []string, periods Periods) string {
	var why []string
	for _, t := range tenants {
		key := "telemetry.retention.audit in topology/clusters/" + t + ".yaml"
		if t == topology.HostsTenant {
			key = "observability.retention.hosts.audit in " + project.File
		}
		why = append(why, fmt.Sprintf("  %s needs an audit rule of its own, as its audit is kept %s and the clusters' %s. State the clusters' period for it as %s, and put its own rules in your patch, under loki.runtimeConfig.overrides.%s.retention_stream",
			t, periods.Of(t, "audit"), periods.Clusters["audit"], key, t))
	}
	return fmt.Sprintf("changes Loki's default retention rules, and a tenant with a rule of its own does not read those: your rules would not hold for %s\n%s",
		strings.Join(tenants, ", "), strings.Join(why, "\n"))
}
