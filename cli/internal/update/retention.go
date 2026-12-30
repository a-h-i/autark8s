// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// retention.go holds the v0.3.0 step that keeps every period telemetry is kept for, now that the project states them.

package update

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/prometheus/common/model"

	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/storepatch"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// KeepRetention keeps the periods in force in every LGTM of the project: it states those the platform had for one cluster by name in
// that cluster's topology file, and derives the periods. A person's own patches stay, and each period one sets is named with the key
// that states it. It writes nothing while TenantLists is stopped, whose folder it derives into. It stops before it changes anything while a patch would no longer build, or another period would come into force.
type KeepRetention struct{}

// retentionHeader names observability.retention in the header of autark8s.yaml.
var retentionHeader = RenameText{Path: projectFile, Pairs: [][2]string{{
	"and each host's is off.\n# trust.roots:",
	"and each host's is off.\n# observability.retention: how long LGTM keeps each signal, a Prometheus duration of a day or more: `clusters` for every cluster, `hosts` for the hosts. A cluster's own are `telemetry.retention` in its topology file.\n# trust.roots:",
}}}

// Continue looks again, once the person has settled what the stop named.
func (s KeepRetention) Continue(env Env) ([]string, error) { return s.Apply(env) }

// Apply states and derives the periods, and returns the files it changed.
func (KeepRetention) Apply(env Env) ([]string, error) {
	if _, err := os.Stat(filepath.Join(env.Root, projectFile)); os.IsNotExist(err) {
		return nil, nil
	}
	stacks, err := readStacks(env.Root)
	if err != nil || len(stacks) == 0 {
		return nil, err
	}
	ingest, err := project.ReadIngest(env.Root)
	if err != nil {
		return nil, err
	}
	k := retentionKeeper{root: env.Root, stacks: stacks}
	if k.clusters, err = topology.Clusters(env.Root); err != nil {
		return nil, err
	}
	if k.stated, err = entail.ReadPeriods(env.Root, topology.Cluster{}); err != nil {
		return nil, err
	}
	k.settle()
	files := k.addTopology()
	if len(k.stop.Files) > 0 {
		return nil, &k.stop
	}
	if ingest.Cluster != "" {
		if lists, _, err := planTenantMove(env, ingest); err != nil || len(lists.stop.Files) > 0 {
			return nil, err
		}
	}
	var changed []string
	for _, file := range slices.Sorted(maps.Keys(files)) {
		changed = append(changed, file)
		if err := os.WriteFile(filepath.Join(env.Root, file), files[file], 0o644); err != nil {
			return changed, err
		}
	}
	derived, err := entail.ForRetention(env.Root, ingest)
	if err != nil {
		return changed, err
	}
	changed = append(changed, derived.Paths()...)
	if err := derived.Write(context.Background(), tool.Env{}); err != nil {
		return changed, err
	}
	for _, line := range k.says {
		fmt.Fprintln(env.Out, line)
	}
	return changed, nil
}

// kept are periods by tenant and signal, as a store's values have them; the tenant "" is every tenant without its own.
type kept map[string]map[string]string

func (k kept) set(tenant, signal string, value any) {
	if value == nil {
		return
	}
	if k[tenant] == nil {
		k[tenant] = map[string]string{}
	}
	k[tenant][signal] = fmt.Sprint(value)
}

// of is the period in force of the tenant's signal, empty for none.
func (k kept) of(tenant, signal string) string {
	if own, ok := k[tenant][signal]; ok {
		return own
	}
	return k[""][signal]
}

// over is k laid over the periods below.
func (k kept) over(below kept) kept {
	out := kept{}
	for _, layer := range []kept{below, k} {
		for tenant, own := range layer {
			for signal, period := range own {
				out.set(tenant, signal, period)
			}
		}
	}
	return out
}

// lgtmStack is one LGTM of the project: the person's patches of its stores, and the periods.
type lgtmStack struct {
	cluster string
	// reached says a stated period reaches it.
	reached bool
	patches []storepatch.Patch
	broken  []brokenPatch
	tenants []string // those with an Alertmanager config
	before  kept     // in force until now
	own     kept     // that the patches still set
}

// brokenPatch is an operation of a patch that finds no path any more.
type brokenPatch struct{ file, op, path string }

// v02Values are the periods in the HelmReleases of the stores until v0.3.0, with what else entail.PlatformValues has.
func v02Values() map[string]any {
	period := func(key, text string) map[string]any { return map[string]any{key: text} }
	const metrics = "compactor_blocks_retention_period"
	values := entail.PlatformValues()
	spec := values["spec"].(map[string]any)["values"].(map[string]any)
	spec["mimir"] = map[string]any{"structuredConfig": map[string]any{"limits": period(metrics, "30d")}}
	spec["runtimeConfig"] = map[string]any{"overrides": map[string]any{
		"ci": period(metrics, "14d"), "hosts": period(metrics, "8760h"), "observability": period(metrics, "30d"),
	}}
	spec["loki"] = map[string]any{
		"limits_config": map[string]any{
			"retention_period": "720h",
			"retention_stream": []any{map[string]any{"selector": auditStreams, "priority": 1, "period": "8760h"}},
		},
		"runtimeConfig": map[string]any{"overrides": map[string]any{"ci": period("retention_period", "336h"), "hosts": period("retention_period", "8760h")}},
	}
	spec["tempo"].(map[string]any)["retention"] = "336h"
	return values
}

const auditStreams = `{log_type="audit"}`

// periodsIn are the periods in a store's HelmRelease.
func periodsIn(store string, release map[string]any) kept {
	out := kept{}
	values := func(keys ...string) any {
		return storepatch.At(release, append([]string{"spec", "values"}, keys...)...)
	}
	tenants := func(keys ...string) map[string]any {
		overrides, _ := values(keys...).(map[string]any)
		return overrides
	}
	switch store {
	case "mimir":
		const period = "compactor_blocks_retention_period"
		out.set("", "metrics", values("mimir", "structuredConfig", "limits", period))
		for tenant, own := range tenants("runtimeConfig", "overrides") {
			out.set(tenant, "metrics", storepatch.At(own, period))
		}
	case "loki":
		out.set("", "logs", values("loki", "limits_config", "retention_period"))
		out.set("", "audit", auditIn(values("loki", "limits_config", "retention_stream")))
		for tenant, own := range tenants("loki", "runtimeConfig", "overrides") {
			out.set(tenant, "logs", storepatch.At(own, "retention_period"))
			out.set(tenant, "audit", auditIn(storepatch.At(own, "retention_stream")))
		}
	case "tempo":
		out.set("", "traces", values("tempo", "retention"))
		for tenant, own := range tenants("tempo", "per_tenant_overrides") {
			out.set(tenant, "traces", storepatch.At(own, "compaction", "block_retention"))
		}
	}
	return out
}

// auditIn is the period of Loki's rules when the platform's is the only one, and else the rules.
func auditIn(rules any) any {
	if list, ok := rules.([]any); ok && len(list) == 1 && storepatch.At(list[0], "selector") == auditStreams {
		return storepatch.At(list[0], "period")
	}
	return rules
}

// readStacks reads every LGTM of the project.
func readStacks(root string) ([]lgtmStack, error) {
	all, reached, err := entail.LGTMStacks(root)
	if err != nil {
		return nil, err
	}
	var out []lgtmStack
	for _, cluster := range all {
		folder := entail.LGTMFolder(cluster)
		s := lgtmStack{cluster: cluster, reached: slices.Contains(reached, cluster), before: kept{}, own: kept{}}
		if s.patches, err = storepatch.Read(root, cluster, path.Join(folder, entail.Folder)); err != nil {
			return nil, err
		}
		configs, err := filepath.Glob(filepath.Join(root, folder, entail.OwnConfigs, "*.yaml"))
		if err != nil {
			return nil, err
		}
		for _, c := range configs {
			s.tenants = append(s.tenants, strings.TrimSuffix(filepath.Base(c), ".yaml"))
		}
		s.lay()
		out = append(out, s)
	}
	return out, nil
}

// lay lays the patches over the values until now and over those from now on.
func (s *lgtmStack) lay() {
	for _, store := range storepatch.Releases {
		was, is := v02Values(), entail.PlatformValues()
		for _, p := range s.patches {
			if p.Release != store {
				continue
			}
			var failedBefore, failed []storepatch.Operation
			was, failedBefore = p.Apply(was)
			is, failed = p.Apply(is)
			for _, op := range failed {
				if !slices.ContainsFunc(failedBefore, func(o storepatch.Operation) bool { return o.Op == op.Op && o.Path == op.Path }) {
					s.broken = append(s.broken, brokenPatch{p.File, op.Op, op.Path})
				}
			}
		}
		s.before = periodsIn(store, was).over(s.before)
		s.own = periodsIn(store, is).over(s.own)
	}
}

// after are the periods in force from now on where the project states these.
func (s lgtmStack) after(stated entail.Periods) kept {
	if !s.reached {
		stated = entail.Periods{}
	}
	in, below := stated.InForce(), kept{}
	for signal, period := range in.Clusters {
		below.set("", signal, period)
	}
	for tenant, own := range in.Tenants {
		for signal, period := range own {
			below.set(tenant, signal, period)
		}
	}
	return s.own.over(below)
}

// patchesOf are the files of the patches that set or take away a period of the signal.
func (s lgtmStack) patchesOf(signal string) []string {
	store := map[string]string{"metrics": "mimir", "logs": "loki", "audit": "loki", "traces": "tempo"}[signal]
	was := periodsIn(store, v02Values())
	var files []string
	for _, p := range s.patches {
		if p.Release != store || slices.Contains(files, p.File) {
			continue
		}
		patched, _ := p.Apply(v02Values())
		is := periodsIn(store, patched)
		for _, tenant := range slices.Collect(maps.Keys(is.over(was))) {
			if is[tenant][signal] != was[tenant][signal] {
				files = append(files, p.File)
				break
			}
		}
	}
	return files
}

// retentionKeeper works out what keeps the periods of every LGTM.
type retentionKeeper struct {
	root     string
	clusters []string // the project's
	stacks   []lgtmStack
	stated   entail.Periods // by the person
	add      map[string]topology.Retention
	stop     Stop
	says     []string
}

func (k *retentionKeeper) unsettled(file, why string, args ...any) {
	k.stop.Files = append(k.stop.Files, Unsettled{File: file, Kind: Rechecked, Why: fmt.Sprintf(why, args...)})
}

// settle works out the periods to state, and notes what stands in the way.
func (k *retentionKeeper) settle() {
	for _, s := range k.stacks {
		for _, b := range s.broken {
			k.unsettled(b.file, "%s", k.whyBroken(b))
		}
	}
	if len(k.stop.Files) > 0 {
		return
	}
	k.add = map[string]topology.Retention{}
	for _, s := range k.stacks {
		if s.reached {
			k.addFrom(s)
		}
	}
	stated := k.withAdded()
	for _, s := range k.stacks {
		reach := entail.Periods{}
		if s.reached {
			reach = stated
		}
		for _, r := range entail.Refused(s.patches, reach) {
			k.unsettled(r.File, "it %s", r.Why)
		}
		k.compare(s, s.after(stated))
		k.namePatches(s)
	}
}

// withAdded are the stated periods and those to add.
func (k *retentionKeeper) withAdded() entail.Periods {
	with := entail.Periods{Clusters: k.stated.Clusters, Tenants: maps.Clone(k.stated.Tenants)}
	for cluster, own := range k.add {
		all := topology.Retention{}
		maps.Copy(all, with.Tenants[cluster])
		maps.Copy(all, own)
		with.Tenants[cluster] = all
	}
	return with
}

// addFrom takes up each period of one of the project's clusters that only the platform's old values gave it.
func (k *retentionKeeper) addFrom(s lgtmStack) {
	after := s.after(k.stated)
	for _, cluster := range k.clusters {
		for signal, period := range s.before[cluster] {
			if k.stated.Tenants[cluster][signal] != "" || samePeriod(period, after.of(cluster, signal)) {
				continue
			}
			if d, err := topology.Period(period); err == nil {
				if k.add[cluster] == nil {
					k.add[cluster] = topology.Retention{}
				}
				k.add[cluster][signal] = inDays(d)
			}
		}
	}
}

// compare notes each period that would change in the LGTM, but for those the person states.
func (k *retentionKeeper) compare(s lgtmStack, after kept) {
	known := slices.Concat([]string{"", topology.HostsTenant}, k.clusters, s.tenants)
	tenants := slices.AppendSeq(slices.Clone(known), maps.Keys(s.before))
	slices.Sort(tenants)
	for _, tenant := range slices.Compact(tenants) {
		for _, signal := range topology.SignalNames() {
			was, is := s.before.of(tenant, signal), after.of(tenant, signal)
			stated := k.stated.Tenants[tenant][signal] != "" || tenant != topology.HostsTenant && k.stated.Clusters[signal] != ""
			if stated || samePeriod(was, is) || tenant == topology.HostsTenant && signal == "traces" {
				continue
			}
			if tenant != "" && s.before[tenant][signal] == "" && after[tenant][signal] == "" {
				continue // As every tenant's, which is noted once.
			}
			// A tenant that only the platform's old values name may not be there, and loses nothing by a longer period.
			if slices.Contains(known, tenant) || shorter(is, was) {
				k.noteChange(s, tenant, signal, was, is)
			}
		}
	}
}

func (k *retentionKeeper) noteChange(s lgtmStack, tenant, signal, was, is string) {
	files := s.patchesOf(signal)
	outside := tenant != "" && k.key(tenant, signal) == ""
	switch {
	case outside && shorter(is, was):
		for _, file := range files {
			k.unsettled(file, "with it %s would keep the %s of %s %s from this version on, not %s, and delete what is older: the platform no longer has a period for %s, which is no cluster of this project. In the patch, set %s to %s, or to a shorter period if that data may go",
				s.cluster, signal, tenant, inWords(is), inWords(was), tenant, overrideOf(tenant, signal), was)
		}
	case outside:
		k.says = append(k.says, fmt.Sprintf("%s is no cluster of this project, and the platform no longer has periods for it: %s keeps its %s %s, not %s. A patch of your own can set another",
			tenant, s.cluster, signal, inWords(is), inWords(was)))
	case !s.reached:
		k.unsettled(path.Join("kubernetes", s.cluster, "apps/kustomization.yaml"), "it runs LGTM without a kustomization of its own in %s/, so no stated period reaches it, and the %s of %s would be kept %s, not %s. Make that folder, with ../../../autark8s/apps/lgtm under its `resources`, and list the folder here",
			entail.LGTMFolder(s.cluster), signal, tenant, inWords(is), inWords(was))
	default:
		for _, file := range files {
			k.unsettled(file, "with it %s keeps the %s of %s %s, and from this version on %s, as the platform's period now lies under the patch. %s",
				s.cluster, signal, inName(tenant), inWords(was), inWords(is), k.stateIt(tenant, signal, was))
		}
	}
}

// stateIt says how to state the period.
func (k *retentionKeeper) stateIt(tenant, signal, period string) string {
	if _, err := topology.Period(period); err != nil {
		return fmt.Sprintf("State one as %s, such as 100y for what is never to go", k.key(tenant, signal))
	}
	return fmt.Sprintf("State %s as %s", period, k.key(tenant, signal))
}

// key is the setting that states the tenant's period, empty for a tenant that is none of the project's.
func (k *retentionKeeper) key(tenant, signal string) string {
	switch {
	case tenant == "":
		return "observability.retention.clusters." + signal + " in " + projectFile
	case tenant == topology.HostsTenant:
		return "observability.retention.hosts." + signal + " in " + projectFile
	case slices.Contains(k.clusters, tenant):
		return "telemetry.retention." + signal + " in topology/clusters/" + tenant + ".yaml"
	}
	return ""
}

// whyBroken says what to do about an operation that finds no path any more.
func (k *retentionKeeper) whyBroken(b brokenPatch) string {
	why := fmt.Sprintf("its operation `%s %s` finds no such path any more, as the platform's HelmRelease no longer has the periods, and LGTM would not build. Take it out", b.op, b.path)
	tenant, signals := "", []string(nil)
	steps := strings.Split(strings.TrimPrefix(b.path, "/"), "/")
	if i := slices.Index(steps, "overrides"); i >= 0 && i+1 < len(steps) {
		tenant = steps[i+1]
	}
	switch {
	case strings.Contains(b.path, "retention_stream"):
		signals = []string{"audit"}
	case strings.Contains(b.path, "retention_period") && strings.Contains(b.path, "/loki/"), strings.Contains(b.path, "/loki/runtimeConfig/"):
		signals = []string{"logs"}
	case strings.Contains(b.path, "/tempo/"):
		signals = []string{"traces"}
	default:
		signals = []string{"metrics"}
	}
	key := k.key(tenant, signals[0])
	if key == "" {
		return why
	}
	why += fmt.Sprintf(", and state the period it sets as %s", key)
	if tenant == "ci" {
		why += ". Without one, this update states the 14 days the platform had for ci"
	}
	return why
}

// namePatches names each period that a patch of the person's own goes on setting, with the key that states it.
func (k *retentionKeeper) namePatches(s lgtmStack) {
	for _, signal := range topology.SignalNames() {
		for _, file := range s.patchesOf(signal) {
			for _, tenant := range slices.Sorted(maps.Keys(s.own)) {
				period, set := s.own[tenant][signal]
				if !set || !s.sets(file, tenant, signal) {
					continue
				}
				line := fmt.Sprintf("left %s as it is: it sets how long %s keeps the %s of %s, %s", file, s.cluster, signal, inName(tenant), inWords(period))
				if key := k.key(tenant, signal); key != "" {
					line += ". A project states that as " + key + " now, and the patch wins while it is there"
				}
				k.says = append(k.says, line)
			}
		}
	}
}

// sets says whether a patch in the file sets the tenant's period.
func (s lgtmStack) sets(file, tenant, signal string) bool {
	return slices.ContainsFunc(s.patches, func(p storepatch.Patch) bool {
		if p.File != file {
			return false
		}
		patched, _ := p.Apply(entail.PlatformValues())
		_, set := periodsIn(p.Release, patched)[tenant][signal]
		return set
	})
}

// addTopology is each topology file with the periods to state in it, by its path in the project.
func (k *retentionKeeper) addTopology() map[string][]byte {
	files := map[string][]byte{}
	for cluster, own := range k.add {
		file := path.Join("topology/clusters", cluster+".yaml")
		raw, err := os.ReadFile(filepath.Join(k.root, file))
		if err == nil {
			raw, err = topology.AddRetention(raw, own)
		}
		if err != nil {
			var lines []string
			for _, signal := range slices.Sorted(maps.Keys(own)) {
				lines = append(lines, signal+": "+own[signal])
			}
			k.unsettled(file, "%s. State the periods the platform had for %s yourself: telemetry.retention with { %s }", err, cluster, strings.Join(lines, ", "))
			continue
		}
		files[file] = raw
	}
	return files
}

// overrideOf is where a store's HelmRelease has a tenant's period, below spec.values.
func overrideOf(tenant, signal string) string {
	if signal == "metrics" {
		return "runtimeConfig.overrides." + tenant + ".compactor_blocks_retention_period"
	}
	return "loki.runtimeConfig.overrides." + tenant + ".retention_period"
}

// shorter says whether a is a shorter period than b; none and zero are for ever.
func shorter(a, b string) bool {
	x, xOK := lengthOf(a)
	y, yOK := lengthOf(b)
	return xOK && yOK && x != 0 && (y == 0 || x < y)
}

// samePeriod says whether two periods last as long; no period and zero are both for ever.
func samePeriod(a, b string) bool {
	x, xOK := lengthOf(a)
	y, yOK := lengthOf(b)
	return a == b || xOK && yOK && x == y
}

// lengthOf is how long a store's period lasts, zero for ever, and whether it is one.
func lengthOf(text string) (time.Duration, bool) {
	if text == "" {
		return 0, true
	}
	d, err := model.ParseDuration(text)
	return time.Duration(d), err == nil
}

// inDays is the period in days when it is a whole number of them.
func inDays(d time.Duration) string {
	if day := 24 * time.Hour; d%day == 0 {
		return fmt.Sprintf("%dd", d/day)
	}
	return model.Duration(d).String()
}

func inWords(period string) string {
	if samePeriod(period, "") {
		return "for ever"
	}
	return "for " + period
}

func inName(tenant string) string {
	if tenant == "" {
		return "every tenant without a period of its own"
	}
	return tenant
}
