// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// tenant_lists.go holds the v0.3.0 step that moves the ingest's lists of its tenants to the folder `autark8s cluster sync` derives.

package update

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"text/template"

	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/kustomization"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/textfile"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// TenantLists takes the tenants a person listed by hand out of the ingest's LGTM: the generator of their Alertmanager configs,
// Grafana's list of them and their data sources, and each config nobody changed whose tenant autark8s derives. It then derives the
// folder that has them. Every other setting and comment stays. It stops before it changes anything while a list holds what the
// derived ones would lose.
type TenantLists struct{}

const (
	configsLabel = "autark8s.org/alertmanager-config"

	lgtmHeader = "the tenants' Grafana data sources\n# and each tenant's Alertmanager config. The Secrets below are examples to replace."
	// lgtmHeaderNow ends the first line of the header where lgtmHeader had a colon.
	lgtmHeaderNow = "`autark8s cluster sync` derives its tenants in generated/.\n# The Secrets below are examples to replace."

	fixedNameComment = "# Mimir's values name it, so it keeps a fixed name."
	grafanaHeader    = "# The cluster tenants Grafana queries (one per writer cluster, plus itself),\n# and each tenant's Alertmanager and rules as data sources."
)

// listComments are the comments the starters had beside the lists.
var listComments = []string{
	"# One Alertmanager per tenant: its API takes one tenant a request.",
	"# One Mimir per cluster tenant for listing its rules: the ruler takes one tenant a request.",
}

var (
	//go:embed snapshots/v0.3.0/tenant-config.yaml.tmpl
	listedConfigText string
	listedConfig     = template.Must(template.New("config").Delims("[[", "]]").Parse(listedConfigText))
)

// Continue looks again, once the person has settled what the stop named.
func (s TenantLists) Continue(env Env) ([]string, error) { return s.Apply(env) }

// Apply moves the lists of the project's own ingest, and returns the files it changed.
func (TenantLists) Apply(env Env) ([]string, error) {
	if _, err := os.Stat(filepath.Join(env.Root, projectFile)); os.IsNotExist(err) {
		return nil, nil
	}
	ingest, err := project.ReadIngest(env.Root)
	if err != nil || ingest.Cluster == "" {
		return nil, err
	}
	m, listed, err := planTenantMove(env, ingest)
	if err != nil {
		return nil, err
	}
	if !listed && len(m.stop.Files) == 0 {
		return nil, nil
	}
	if len(m.stop.Files) > 0 {
		return nil, &m.stop
	}
	return m.write()
}

// planTenantMove works out the move of the lists, and says whether there are any.
func planTenantMove(env Env, ingest project.Ingest) (m tenantMove, listed bool, err error) {
	m = tenantMove{env: env, ingest: ingest, folder: entail.LGTMFolder(ingest.Cluster)}
	if listed, err = m.read(); err != nil {
		return m, false, err
	}
	if listed {
		return m, true, m.settle()
	}
	return m, false, m.checkFolders(false)
}

// tenantMove is what the step read of the ingest's LGTM, and what it will do.
type tenantMove struct {
	env     Env
	ingest  project.Ingest
	folder  string // the ingest's LGTM, relative to the project's root
	own     string // its kustomization, relative to the project's root
	docs    []*yaml.Node
	patches []grafanaLists
	stop    Stop

	unchanged []string // the tenants whose config goes: the derived one takes its place
	toSlack   []string // the tenants whose unchanged config stays, as it sends to webhooks the project does not hold
	silent    []string // the tenants in unchanged without a filled Slack key

	hasSlack bool        // the project has the Slack file
	derived  entail.Plan // the derived folder, as it is once the lists are out
}

// grafanaLists is a patch file with Grafana's lists of the tenants.
type grafanaLists struct {
	entry string // as the kustomization lists it
	file  string // relative to the project's root
	docs  []*yaml.Node
	// empty says nothing is left in the file but the name of what it patches.
	empty bool
}

func (m *tenantMove) unsettled(file, why string, args ...any) {
	m.stop.Files = append(m.stop.Files, Unsettled{File: file, Kind: Rechecked, Why: fmt.Sprintf(why, args...)})
}

// read reads the kustomization of the ingest's LGTM, and says whether it makes the ConfigMap of the tenants' configs.
func (m *tenantMove) read() (bool, error) {
	m.own = path.Join(m.folder, filepath.Base(kustomization.File(filepath.Join(m.env.Root, m.folder))))
	var err error
	if m.docs, err = yamledit.Read(filepath.Join(m.env.Root, m.own)); os.IsNotExist(err) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	return len(m.docs) == 1 && len(m.docs[0].Content) == 1 && m.generator() != nil, nil
}

func (m *tenantMove) root() *yaml.Node { return m.docs[0].Content[0] }

// generator is the generator of the tenants' configs, or nil.
func (m *tenantMove) generator() *yaml.Node {
	for _, g := range items(yamledit.Get(m.root(), "configMapGenerator")) {
		if yamledit.Scalar(g, "name") == entail.ConfigsMap {
			return g
		}
	}
	return nil
}

// settle works out the move in memory, and notes what the derived lists would lose.
func (m *tenantMove) settle() error {
	tenants, err := entail.ReadTenants(m.env.Root, m.ingest.Cluster)
	if err != nil {
		return err
	}
	listed := m.takeGenerator()
	if err := m.settleConfigs(listed, tenants); err != nil {
		return err
	}
	if err := m.takeGrafanaLists(tenants); err != nil {
		return err
	}
	if err := m.checkFolders(true); err != nil {
		return err
	}
	return m.listDerived()
}

// listDerived lists the derived folder in place of what goes, and works out its files.
func (m *tenantMove) listDerived() error {
	list := entail.TenantsEntry.List
	if n := yamledit.Get(m.root(), list); n != nil && n.Kind != yaml.SequenceNode {
		m.unsettled(m.own, "`%s` is no list, and autark8s adds %s/ to it. Make it one, or take the key out", list, entail.Folder)
	}
	if len(m.stop.Files) > 0 {
		return nil
	}
	for _, p := range m.patches {
		if p.empty {
			kustomization.RemoveFrom(m.root(), kustomization.Entry{List: "patches", Value: p.entry}, kustomization.Entry{List: "patchesStrategicMerge", Value: p.entry})
		}
	}
	if !m.hasSlack {
		kustomization.RemoveFrom(m.root(), entail.SlackEntry)
	}
	if _, err := kustomization.AddTo(m.root(), m.own, []kustomization.Entry{entail.TenantsEntry}); err != nil {
		return err
	}
	var err error
	m.derived, err = entail.ForTenants(m.env.Root, m.ingest, m.unchanged)
	return err
}

// checkFolders notes each list of the tenants that the ingest's LGTM takes in from another file than its own kustomization and, when
// read says that the step read them, that kustomization's patches. Otherwise it notes only a generator of their configs.
func (m *tenantMove) checkFolders(read bool) error {
	top := filepath.Join(m.env.Root, m.folder)
	folders, err := kustomization.Folders(top)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, folder := range folders {
		if folder == filepath.Join(top, entail.Folder) {
			continue
		}
		file := kustomization.File(folder)
		docs, err := yamledit.Read(file)
		if os.IsNotExist(err) {
			continue
		} else if err != nil {
			return err
		}
		lists := []string{"resources", "patchesJson6902"}
		if folder != top {
			lists = append(lists, "patches", "patchesStrategicMerge")
			m.checkKustomization(m.relative(file), docs, read)
		}
		if !read {
			continue
		}
		for _, list := range lists {
			if err := m.checkListed(file, list, seen); err != nil {
				return err
			}
		}
	}
	return nil
}

// checkKustomization notes what a kustomization that LGTM takes in has itself of the tenants' lists.
func (m *tenantMove) checkKustomization(file string, docs []*yaml.Node, patches bool) {
	for _, doc := range docs {
		if len(doc.Content) == 0 {
			continue
		}
		root := doc.Content[0]
		for _, g := range items(yamledit.Get(root, "configMapGenerator")) {
			if yamledit.Scalar(g, "name") == entail.ConfigsMap {
				m.unsettled(file, "it makes %s, and the update reads only the generator in %s. Move it there, with its configs in %s/", entail.ConfigsMap, m.own, entail.OwnConfigs)
			}
		}
		if !patches {
			continue
		}
		for _, list := range []string{"patches", "patchesStrategicMerge", "patchesJson6902"} {
			for _, p := range items(yamledit.Get(root, list)) {
				if p.Kind == yaml.MappingNode {
					p = yamledit.Get(p, "patch")
				}
				if p != nil && strings.ContainsAny(p.Value, "\n{") && listsTenants(p) {
					m.elsewhere(file, namesIn(p))
				}
			}
		}
	}
}

// checkListed notes the files in the kustomization's list that have Grafana's lists of the tenants.
func (m *tenantMove) checkListed(file, list string, seen map[string]bool) error {
	entries, err := kustomization.Values(file, list)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		listed := filepath.Join(filepath.Dir(file), entry)
		if info, err := os.Stat(listed); err != nil || !info.Mode().IsRegular() || seen[listed] {
			continue
		}
		seen[listed] = true
		docs, err := yamledit.Read(listed)
		if err != nil {
			return err
		}
		var names []string
		for _, doc := range docs {
			names = append(names, namesIn(doc)...)
		}
		if len(names) > 0 {
			m.elsewhere(m.relative(listed), slices.Compact(slices.Sorted(slices.Values(names))))
		}
	}
	return nil
}

func (m *tenantMove) elsewhere(file string, names []string) {
	m.unsettled(file, "it has %s, which the update takes only out of a patch file that %s lists. List the patch there instead", strings.Join(names, ", "), m.own)
}

// relative is the file by its path in the project.
func (m *tenantMove) relative(file string) string {
	rel, err := filepath.Rel(m.env.Root, file)
	if err != nil {
		return file
	}
	return filepath.ToSlash(rel)
}

// takeGenerator takes the generator out, and returns the tenants whose configs it lists.
func (m *tenantMove) takeGenerator() []string {
	g := m.generator()
	var tenants []string
	for key, value := range pairs(g) {
		switch key.Value {
		case "name":
		case "namespace":
			if value.Value != "lgtm" {
				m.unsettled(m.own, "the generator of %s is in the namespace %s, not lgtm. Correct it", entail.ConfigsMap, value.Value)
			}
		case "options":
			m.checkOptions(value)
		case "files":
			for _, f := range items(value) {
				tenant, ok := listedTenant(f)
				if !ok {
					m.unsettled(m.own, "the generator of %s lists %s, and autark8s reads only %s/<tenant>.yaml. Move the config there, and list it so", entail.ConfigsMap, written(f), entail.OwnConfigs)
					continue
				}
				tenants = append(tenants, tenant)
			}
		default:
			m.unsettled(m.own, "the generator of %s has %s, which its derived one has not. Take it out", entail.ConfigsMap, key.Value)
		}
	}
	m.checkComments(m.own, "the generator of "+entail.ConfigsMap, g)
	m.checkAnchors(m.own, "the generator of "+entail.ConfigsMap, g)

	generators := yamledit.Get(m.root(), "configMapGenerator")
	generators.Content = slices.DeleteFunc(generators.Content, func(n *yaml.Node) bool { return n == g })
	if len(generators.Content) == 0 {
		m.checkComments(m.own, "configMapGenerator", yamledit.Key(m.root(), "configMapGenerator"))
		m.checkAnchors(m.own, "configMapGenerator", generators)
		takeKey(m.root(), "configMapGenerator")
	}
	m.takeGeneratorOptions()
	return tenants
}

// checkOptions notes an option the derived generator does not set.
func (m *tenantMove) checkOptions(options *yaml.Node) {
	for key, value := range pairs(options) {
		switch {
		case key.Value == "disableNameSuffixHash" && value.Value == "true":
		case key.Value == "labels" && len(value.Content) == 2 && value.Content[0].Value == configsLabel && value.Content[1].Value == "true":
		default:
			m.unsettled(m.own, "the generator of %s has the option %s: %s, which its derived one has not. Take it out", entail.ConfigsMap, key.Value, written(value))
		}
	}
}

// takeGeneratorOptions takes the starter's options for all generators out once no generator is left to have them.
func (m *tenantMove) takeGeneratorOptions() {
	key, options := yamledit.Key(m.root(), "generatorOptions"), yamledit.Get(m.root(), "generatorOptions")
	if options == nil || len(options.Content) != 2 || options.Content[0].Value != "disableNameSuffixHash" {
		return
	}
	options.Content[0].HeadComment = without(options.Content[0].HeadComment, fixedNameComment)
	left := yamledit.Get(m.root(), "configMapGenerator") != nil || yamledit.Get(m.root(), "secretGenerator") != nil
	if !left && len(comments(key, options)) == 0 {
		takeKey(m.root(), "generatorOptions")
	}
}

// listedTenant is the tenant whose config the generator's entry is.
func listedTenant(entry *yaml.Node) (string, bool) {
	key, file, named := strings.Cut(entry.Value, "=")
	if !named {
		key, file = path.Base(entry.Value), entry.Value
	}
	tenant, isConfig := strings.CutSuffix(key, ".yaml")
	return tenant, entry.Kind == yaml.ScalarNode && isConfig && path.Clean(file) == path.Join(entail.OwnConfigs, key)
}

// settleConfigs sorts the tenants' configs: one nobody changed goes when the derived one says the same, and any other stays.
func (m *tenantMove) settleConfigs(listed []string, tenants entail.TenantSet) error {
	configs := path.Join(m.folder, entail.OwnConfigs)
	for _, t := range listed {
		if !slices.Contains(tenants.Own, t) {
			m.unsettled(m.own, "the generator of %s lists %s/%s.yaml, which is not there. Put it back, or take it out of the list", entail.ConfigsMap, entail.OwnConfigs, t)
		}
	}
	keys, err := entail.SlackKeys(m.env.Root, m.ingest.Cluster)
	if err != nil {
		return err
	}
	inOwn, err := kustomization.Has(filepath.Join(m.env.Root, m.own), []kustomization.Entry{{List: "resources", Value: entail.SlackFile}})
	if err != nil {
		return err
	}
	m.hasSlack = keys != nil
	if keys != nil && !inOwn {
		m.unsettled(m.own, "%s is in the folder and not in the list `resources`, where autark8s puts it from this release on. List it, or move the file out of the folder", entail.SlackFile)
		return nil
	}
	for _, t := range tenants.Own {
		raw, err := textfile.Read(filepath.Join(m.env.Root, configs, t+".yaml"))
		if err != nil {
			return err
		}
		var starter bytes.Buffer
		if err := listedConfig.Execute(&starter, struct {
			Tenant string
			Self   bool
		}{t, t == m.ingest.Cluster}); err != nil {
			return err
		}
		untouched := bytes.Equal(raw, starter.Bytes()) && slices.Contains(tenants.Derived, t)
		switch {
		case !slices.Contains(listed, t) && !untouched:
			m.unsettled(path.Join(configs, t+".yaml"), "no list names this config, and from this release on each file there is a tenant's. List it in %s, or move it out of the folder", m.own)
		case untouched && keys == nil:
			m.toSlack = append(m.toSlack, t)
		case untouched:
			m.unchanged = append(m.unchanged, t)
			if !keys[t] {
				m.silent = append(m.silent, t)
			}
		}
	}
	return nil
}

// takeGrafanaLists takes the tenants out of each patch of Grafana.
func (m *tenantMove) takeGrafanaLists(tenants entail.TenantSet) error {
	for _, p := range items(yamledit.Get(m.root(), "patches")) {
		if inline := yamledit.Get(p, "patch"); inline != nil && listsTenants(inline) {
			m.unsettled(m.own, "a patch written in place lists the tenants (%s). Move it to %s", strings.Join(namesIn(inline), ", "), entail.GrafanaPatch)
		}
		if file := yamledit.Scalar(p, "path"); file != "" {
			if err := m.takeGrafanaPatch(p, file, tenants); err != nil {
				return err
			}
		}
	}
	for _, p := range items(yamledit.Get(m.root(), "patchesStrategicMerge")) {
		if listsTenants(p) {
			m.unsettled(m.own, "a patch written in place lists the tenants (%s). Move it to %s", strings.Join(namesIn(p), ", "), entail.GrafanaPatch)
		} else if err := m.takeGrafanaPatch(p, p.Value, tenants); err != nil {
			return err
		}
	}
	return nil
}

// takeGrafanaPatch takes the tenants out of the patch file entry, which the kustomization lists in the node listed.
func (m *tenantMove) takeGrafanaPatch(listed *yaml.Node, entry string, tenants entail.TenantSet) error {
	rel := path.Join(m.folder, entry)
	if i := slices.IndexFunc(m.patches, func(l grafanaLists) bool { return l.file == rel }); i >= 0 {
		m.checkEntry(m.patches[i], listed)
		return nil
	}
	docs, err := yamledit.Read(filepath.Join(m.env.Root, rel))
	if os.IsNotExist(err) {
		if listed.Kind == yaml.MappingNode {
			m.unsettled(m.own, "it lists the patch %s, which is not there. Put it back, or take it out of the list", entry)
		}
		return nil
	} else if err != nil {
		return err
	}
	if !slices.ContainsFunc(docs, listsTenants) {
		return nil
	}
	lists := grafanaLists{entry: entry, file: rel, docs: docs}
	for _, doc := range docs {
		if len(doc.Content) == 0 {
			continue
		}
		root := doc.Content[0]
		values := yamledit.Get(yamledit.Get(root, "spec"), "values")
		m.takeTenantList(rel, values, tenants)
		m.takeSources(rel, values, entail.AlertSourcesFile, entail.AlertSources(tenants))
		m.takeSources(rel, values, entail.RuleSourcesFile, entail.RuleSources(tenants))
		if left := namesIn(root); len(left) > 0 {
			m.unsettled(rel, "it has %s where the update can't read it. Take it out: autark8s derives it", strings.Join(left, ", "))
		}
		// The header of a file belongs to the document or to its first key.
		for _, n := range []*yaml.Node{doc, root, first(root)} {
			if n != nil {
				n.HeadComment = without(n.HeadComment, grafanaHeader)
			}
		}
		lists.empty = len(docs) == 1 && saysNothing(doc)
	}
	m.checkEntry(lists, listed)
	m.patches = append(m.patches, lists)
	return nil
}

// checkEntry notes what a person wrote on the entry, in the node listed, of a patch file that goes.
func (m *tenantMove) checkEntry(patch grafanaLists, listed *yaml.Node) {
	if patch.empty {
		m.checkComments(m.own, "the patch "+patch.entry, listed)
		m.checkAnchors(m.own, "the patch "+patch.entry, listed)
	}
}

// takeTenantList takes Grafana's list of the clusters out of its environment.
func (m *tenantMove) takeTenantList(file string, values *yaml.Node, tenants entail.TenantSet) {
	env := yamledit.Get(values, "env")
	key, list := yamledit.Key(env, entail.TenantListEnv), yamledit.Get(env, entail.TenantListEnv)
	if list == nil {
		return
	}
	if list.Kind != yaml.ScalarNode {
		return
	}
	for _, t := range strings.Split(list.Value, "|") {
		switch t = strings.TrimSpace(t); {
		case t == "" || slices.Contains(tenants.Clusters, t):
		case t == project.HostsUser:
			m.unsettled(file, "%s has %s, the tenant of the hosts, and Grafana lists only clusters there. Take it out of the list", entail.TenantListEnv, t)
		default:
			m.unsettled(file, "%s has %s, which no config of the ingest and no cluster that sends to it is for. Take it out of the list, or give it a config in %s/%s.yaml", entail.TenantListEnv, t, path.Join(m.folder, entail.OwnConfigs), t)
		}
	}
	m.checkComments(file, entail.TenantListEnv, key, list)
	m.checkAnchors(file, entail.TenantListEnv, list)
	takeKey(env, entail.TenantListEnv)
	m.takeEmpty(file, values, "env")
}

// takeSources takes a list of data sources out when the derived one has each of them as it is.
func (m *tenantMove) takeSources(file string, values *yaml.Node, name string, derived []entail.DataSource) {
	all := yamledit.Get(values, "datasources")
	key, list := yamledit.Key(all, name), yamledit.Get(all, name)
	if list == nil || list.Kind != yaml.MappingNode {
		return
	}
	for k, value := range pairs(list) {
		switch {
		case k.Value == "apiVersion" && value.Value == "1", k.Value == "prune" && value.Value == "true":
		case k.Value == "datasources" && value.Kind == yaml.SequenceNode:
			for _, source := range value.Content {
				if !isDerived(source, derived) {
					m.unsettled(file, "%s has the data source %q (uid %s), which is not one autark8s derives as it is there. Move it to a list of your own beside %s under a uid of its own, or undo the change to it",
						name, yamledit.Scalar(source, "name"), yamledit.Scalar(source, "uid"), name)
				}
			}
		default:
			m.unsettled(file, "%s has %s: %s, which the derived list has not. Move it to a list of your own beside it", name, k.Value, written(value))
		}
	}
	m.checkComments(file, name, key, list)
	m.checkAnchors(file, name, list)
	takeKey(all, name)
	m.takeEmpty(file, values, "datasources")
}

// takeEmpty takes the mapping at key out once it is empty.
func (m *tenantMove) takeEmpty(file string, parent *yaml.Node, key string) {
	if v := yamledit.Get(parent, key); v != nil && len(v.Content) == 0 {
		m.checkComments(file, key, yamledit.Key(parent, key), v)
		m.checkAnchors(file, key, v)
		takeKey(parent, key)
	}
}

// isDerived says whether the data source is one of the derived ones, with the same settings.
func isDerived(source *yaml.Node, derived []entail.DataSource) bool {
	var have any
	if source.Decode(&have) != nil {
		return false
	}
	return slices.ContainsFunc(derived, func(d entail.DataSource) bool {
		raw, err := yamledit.Marshal(d)
		if err != nil {
			return false
		}
		text, err := yamledit.Parse(raw)
		var want any
		return err == nil && text.Docs()[0].Decode(&want) == nil && reflect.DeepEqual(have, want)
	})
}

// checkComments notes a comment of the person's in a part that goes.
func (m *tenantMove) checkComments(file, part string, nodes ...*yaml.Node) {
	for _, c := range comments(nodes...) {
		m.unsettled(file, "%s goes, and your comment %q is in it. Move the comment or take it out", part, c)
	}
}

// checkAnchors notes an anchor in a part that goes, which the rest of the file may use.
func (m *tenantMove) checkAnchors(file, part string, n *yaml.Node) {
	if n.Anchor != "" {
		m.unsettled(file, "%s goes, and the YAML anchor &%s is in it. Write out what uses the anchor", part, n.Anchor)
	}
	for _, c := range n.Content {
		m.checkAnchors(file, part, c)
	}
}

// write makes the changes settle worked out, and says what stays the person's. The kustomization comes last: while it makes the
// ConfigMap of the configs, the step is not done, and runs again.
func (m *tenantMove) write() ([]string, error) {
	var changed []string
	save := func(rel string, docs []*yaml.Node) error {
		out, err := yamledit.Encode(docs)
		if err != nil {
			return err
		}
		changed = append(changed, rel)
		return os.WriteFile(filepath.Join(m.env.Root, rel), out, 0o644)
	}
	remove := func(rel string) error {
		changed = append(changed, rel)
		return os.Remove(filepath.Join(m.env.Root, rel))
	}
	if err := m.derived.Write(context.Background(), tool.Env{}); err != nil {
		return nil, err
	}
	changed = append(changed, m.derived.Paths()...)
	for _, p := range m.patches {
		if p.empty {
			if err := remove(p.file); err != nil {
				return changed, err
			}
		} else if err := save(p.file, p.docs); err != nil {
			return changed, err
		}
	}
	configs := path.Join(m.folder, entail.OwnConfigs)
	for _, t := range m.unchanged {
		if err := remove(path.Join(configs, t+".yaml")); err != nil {
			return changed, err
		}
	}
	// Fails while the folder holds a config of the person's.
	_ = os.Remove(filepath.Join(m.env.Root, configs))

	for _, n := range []*yaml.Node{m.docs[0], m.root(), first(m.root())} {
		n.HeadComment = strings.Replace(n.HeadComment, " LGTM stack: "+lgtmHeader, " LGTM stack. "+lgtmHeaderNow, 1)
	}
	if err := save(m.own, m.docs); err != nil {
		return changed, err
	}
	m.say()
	slices.Sort(changed)
	return slices.Compact(changed), nil
}

// say names what the person has to know: the configs that stay theirs, and the tenants whose alerts go nowhere.
func (m *tenantMove) say() {
	configs, slack := path.Join(m.folder, entail.OwnConfigs), path.Join(m.folder, entail.SlackFile)
	for _, t := range m.toSlack {
		fmt.Fprintf(m.env.Out, "kept %s/%s.yaml as the config of its own of %s: it sends to a Slack webhook, and the project has no %s to derive that from\n", configs, t, t, slack)
	}
	for _, t := range m.silent {
		fmt.Fprintf(m.env.Out, "the alerts of %s go nowhere: %s has no Slack webhook under the key %s. Fill it in with `sops edit %s`, and run `autark8s cluster sync %s`\n", t, slack, t, slack, m.ingest.Cluster)
	}
}
