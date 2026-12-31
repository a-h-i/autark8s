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
	facade "github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/storepatch"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// KeepRetention keeps the periods in force in every LGTM of the project: it states those the platform had for one cluster by name in
// that cluster's topology file, and derives the periods. A person's own patches stay, and each period one sets is named. It writes
// nothing while TenantLists is stopped, whose folder it derives into. It stops before it changes anything at a patch that would no longer
// build, or that takes away a period of the platform's.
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
	if k.stated, err = entail.ReadPeriods(env.Root); err != nil {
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
		if _, err := files[file].Save(); err != nil {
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
	for _, of := range []string{tenant, ""} {
		if period, ok := k[of][signal]; ok {
			return period
		}
	}
	if signal == "audit" {
		return k.of(tenant, "logs") // Without a rule, Loki keeps the audit log as any other.
	}
	return ""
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
	broken  map[string][]storepatch.Operation // those that find no path any more, by the patch's file
	before  kept                              // in force until now
	own     kept                              // that the patches still set
}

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
		s := lgtmStack{cluster: cluster, reached: slices.Contains(reached, cluster), broken: map[string][]storepatch.Operation{}, before: kept{}, own: kept{}}
		if s.patches, err = storepatch.Read(root, path.Join(folder, entail.Folder), path.Join("kubernetes", cluster, "apps")); err != nil {
			return nil, err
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
					s.broken[p.File] = append(s.broken[p.File], op)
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
			// The template gives a tenant no audit rule of its own while its audit is kept as long as the clusters'.
			if signal != "audit" || !samePeriod(period, in.Clusters[signal]) {
				below.set(tenant, signal, period)
			}
		}
	}
	return s.own.over(below)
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
		for _, file := range slices.Sorted(maps.Keys(s.broken)) {
			k.unsettled(file, "%s", whyBroken(s.broken[file]))
		}
	}
	if len(k.stop.Files) > 0 {
		return
	}
	k.add = map[string]topology.Retention{}
	for _, s := range k.stacks {
		k.addFrom(s)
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
		k.nameTakenAway(s, s.after(stated))
		k.namePatches(s)
	}
	if len(k.says) > 0 {
		k.says = append(k.says, "The patches named here win while they are there. "+whereStated)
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
			if !s.reached {
				k.unsettled(path.Join("kubernetes", s.cluster, "apps/kustomization.yaml"), "it runs LGTM without a kustomization of its own in %s/, so no stated period reaches it, and the %s of %s would no longer be kept for %s. Make that folder, with ../../../autark8s/apps/lgtm under its `resources`, and list the folder here",
					entail.LGTMFolder(s.cluster), signal, cluster, period)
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

// whereStated says where a project states its periods.
const whereStated = "How long telemetry is kept is stated in the project now: for one cluster under telemetry.retention in topology/clusters/<name>.yaml, for every cluster under observability.retention.clusters and for the hosts under observability.retention.hosts in " + projectFile

// retentionPage shows how a patch sets what is no period.
const retentionPage = "https://autark8s.org/docs/latest/project/settings/#observabilityretention"

// whyBroken says what to do about operations that find no path any more. Which period or key keeps what one set is the person's to say.
func whyBroken(ops []storepatch.Operation) string {
	var periods, others []string
	for _, op := range ops {
		if name := fmt.Sprintf("`%s %s`", op.Op, op.Path); isOfPeriod(op) {
			periods = append(periods, name)
		} else {
			others = append(others, name)
		}
	}
	why := "LGTM would not build with it, as the platform's HelmRelease no longer has the periods"
	if len(periods) > 0 {
		why += fmt.Sprintf(". No path any more for %s. %s. Take that out of the patch, and state the periods you want there", strings.Join(periods, " and "), whereStated)
	}
	if len(others) > 0 {
		why += fmt.Sprintf(". No path any more for %s. %s shows how a patch sets that", strings.Join(others, " and "), retentionPage)
	}
	return why
}

// isOfPeriod says whether an operation that finds no path any more is about a period. All that the HelmReleases lost are periods, so
// one that takes something away is.
func isOfPeriod(op storepatch.Operation) bool {
	keys := []string{"compactor_blocks_retention_period", "retention_period", "period", "retention"}
	return op.Op == "remove" || op.Op == "move" || slices.Contains(keys, path.Base(op.Path))
}

// nameTakenAway notes each patch that takes away a period of the platform's, which now holds from below the patch.
func (k *retentionKeeper) nameTakenAway(s lgtmStack, after kept) {
	for _, p := range s.patches {
		patched, _ := p.Apply(v02Values())
		is := periodsIn(p.Release, patched)
		for tenant, own := range periodsIn(p.Release, v02Values()) {
			for signal := range own {
				gone := is[tenant][signal] == "" && s.before[tenant][signal] == ""
				stated := k.stated.Tenants[tenant][signal] != "" || tenant != topology.HostsTenant && k.stated.Clusters[signal] != ""
				if gone && !stated && !samePeriod(s.before.of(tenant, signal), after.of(tenant, signal)) {
					k.unsettled(p.File, "it takes away the platform's period for the %s of %s, which would hold again from this version on. %s. State the period you want there, or take that out of the patch", signal, inName(tenant), whereStated)
				}
			}
		}
	}
}

// namePatches names each period that a patch of the person's own goes on setting.
func (k *retentionKeeper) namePatches(s lgtmStack) {
	for _, p := range s.patches {
		patched, _ := p.Apply(entail.PlatformValues())
		sets := periodsIn(p.Release, patched)
		for _, tenant := range slices.Sorted(maps.Keys(sets)) {
			for _, signal := range slices.Sorted(maps.Keys(sets[tenant])) {
				k.says = append(k.says, fmt.Sprintf("left %s as it is: it sets how long %s keeps the %s of %s, %s", p.File, s.cluster, signal, inName(tenant), inWords(sets[tenant][signal])))
			}
		}
	}
}

// addTopology is each cluster with the periods to state added and not saved, by its topology file's path in the project.
func (k *retentionKeeper) addTopology() map[string]*facade.Cluster {
	files := map[string]*facade.Cluster{}
	p := facade.Open(k.root)
	for cluster, own := range k.add {
		file := filepath.ToSlash(topology.ClusterFile("", cluster))
		c, err := p.Cluster(cluster)
		if err == nil {
			err = c.AddRetention(own)
		}
		if err == nil {
			err = c.Check()
		}
		if err != nil {
			var lines []string
			for _, signal := range slices.Sorted(maps.Keys(own)) {
				lines = append(lines, signal+": "+own[signal])
			}
			why := strings.TrimSpace(strings.TrimPrefix(err.Error(), file+":"))
			k.unsettled(file, "%s. State the periods the platform had for %s yourself: telemetry.retention with { %s }", why, cluster, strings.Join(lines, ", "))
			continue
		}
		files[file] = c
	}
	return files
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
	if strings.HasPrefix(period, "[") {
		return "by rules of your own"
	}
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
