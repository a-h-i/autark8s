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
	"regexp"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/kustomization"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/printable"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

const (
	// CredentialFile is the credential a cluster's Alloy writes to the ingest with, in its controllers folder: the Secret
	// alloy/alloy-ingest.
	CredentialFile = model.CredentialFile

	platformAlloy  = platform + "/controllers/alloy"
	alloyNamespace = "alloy"

	settingsFolder    = "kubernetes/settings"
	settingsGenerated = settingsFolder + "/" + Folder
	ingestVarsFile    = "observability-vars.yaml"
)

// alloyNames are the objects of the platform's Alloy that a patch can name without a namespace.
var alloyNames = []string{"alloy", "alloy-node", "alloy-rules"}

var credentialEntry = kustomization.Entry{List: "resources", Value: CredentialFile, Comment: "The credential Alloy writes to the observability cluster with."}

// Alloy is what a person is told about a cluster's Alloy; the zero value is nothing.
type Alloy struct {
	// ByHand says the cluster's own kustomization lists Alloy or a part of it, so none is derived for it.
	ByHand bool
	// HandSignals are the signals it lists there, separated by commas.
	HandSignals string
	// Lacks is the credential file, relative to the project's root, that the cluster needs before it runs Alloy.
	Lacks string
	// NoSignals says the project has an ingest, and the cluster's topology file does not say what it sends there.
	NoSignals bool
	// NoLGTM says the cluster is the ingest, sends signals and does not run LGTM yet, whose stores its Alloy writes to.
	NoLGTM bool
	// NoCluster is the ingest's cluster while the project does not have it.
	NoCluster string
	// Removed says the plan takes the cluster's derived Alloy away.
	Removed bool
	// RemovedHostRules says that Alloy also synced the hosts' alert rules, as the ingest's own does.
	RemovedHostRules bool
}

// alloyParts are what the generated kustomization lists of Alloy; without a writer it lists none.
type alloyParts struct {
	signals []string
	writer  string // write/local or write/remote
}

func (a alloyParts) components() []string {
	if a.writer == "" {
		return nil
	}
	var out []string
	for _, s := range a.signals {
		out = append(out, platformAlloy+"/signals/"+s)
	}
	return append(out, platformAlloy+"/"+a.writer)
}

// writerOf is the writer the ingest gives a cluster that sends the signals, or the credential file it lacks for one. Both are
// empty for a cluster that sends nothing, and for the ingest's own until lgtm says it runs LGTM. For the project's own ingest, a
// file without a password is no credential.
func writerOf(root, cluster string, signals []string, ingest project.Ingest, lgtm bool) (writer, lacks string, err error) {
	w := clusterWriter(cluster)
	switch {
	case !ingest.Stated() || len(signals) == 0:
		return "", "", nil
	case ingest.Cluster == cluster && !lgtm:
		return "", "", nil
	case ingest.Cluster == cluster:
		return "write/local", "", nil
	case !exists(filepath.Join(root, w.file)):
		return "", w.file, nil
	case ingest.Cluster != "":
		if none, err := lacksPassword(root, w); err != nil || none {
			return "", w.file, err
		}
	}
	return "write/remote", "", nil
}

// AlloyOf is what keeps the cluster from the Alloy its topology and the ingest would give it; it plans no change.
func AlloyOf(root string, c topology.Cluster, ingest project.Ingest) (Alloy, error) {
	signals, err := c.Signals()
	if err != nil {
		return Alloy{}, err
	}
	byHand, err := project.ListsAlloy(root, c.Name)
	if err != nil {
		return Alloy{}, err
	}
	if byHand {
		listed, err := handSignals(filepath.Join(root, "kubernetes", c.Name, "controllers"))
		return Alloy{ByHand: true, HandSignals: listed}, err
	}
	lgtm, err := receives(root, ingest, false)
	if err != nil {
		return Alloy{}, err
	}
	_, lacks, err := writerOf(root, c.Name, signals, ingest, lgtm)
	return Alloy{Lacks: lacks, NoSignals: ingest.Stated() && !c.StatesSignals(), NoLGTM: waitsForLGTM(c.Name, signals, ingest, lgtm)}, err
}

// waitsForLGTM says whether the cluster would run Alloy if it ran LGTM: it is the ingest and sends signals.
func waitsForLGTM(cluster string, signals []string, ingest project.Ingest, lgtm bool) bool {
	return ingest.Cluster == cluster && len(signals) > 0 && !lgtm
}

// planAlloy derives the cluster's Alloy from the ingest and its signals, and lists its credential in the cluster's own
// kustomization while the remote writer reads it. It refuses to leave the cluster's own additions to Alloy without one.
func (p *Plan) planAlloy(controllers string, c topology.Cluster, ingest project.Ingest) (alloyParts, error) {
	signals, err := c.Signals()
	if err != nil {
		return alloyParts{}, err
	}
	if ingest.Cluster != "" {
		if _, err := os.Stat(topology.ClusterFile(p.root, ingest.Cluster)); errors.Is(err, os.ErrNotExist) {
			p.Alloy.NoCluster = ingest.Cluster
		} else if err != nil {
			return alloyParts{}, err
		}
	}
	if p.Alloy.ByHand, err = project.ListsAlloy(p.root, c.Name); err != nil {
		return alloyParts{}, err
	}
	if p.Alloy.ByHand {
		p.Alloy.HandSignals, err = handSignals(filepath.Join(p.root, controllers))
		if err != nil {
			return alloyParts{}, err
		}
		return alloyParts{}, CheckAdditions(p.root, c, ingest, p.Alloy)
	}
	p.Alloy.NoSignals = ingest.Stated() && !c.StatesSignals()
	lgtm, err := receives(p.root, ingest, p.passwords.receives)
	if err != nil {
		return alloyParts{}, err
	}
	p.Alloy.NoLGTM = waitsForLGTM(c.Name, signals, ingest, lgtm)
	parts := alloyParts{signals: signals}
	if parts.writer, p.Alloy.Lacks, err = writerOf(p.root, c.Name, signals, ingest, lgtm); err != nil {
		return parts, err
	}
	p.planPassword(c.Name, &parts)
	if err := CheckAdditions(p.root, c, ingest, p.Alloy); err != nil {
		return parts, err
	}
	if parts.writer == "" {
		if err := p.noteRemoval(controllers); err != nil {
			return parts, err
		}
	}
	own := path.Join(controllers, "kustomization.yaml")
	listed, err := p.listed(own, credentialEntry.List, CredentialFile)
	switch {
	case err != nil:
		return parts, err
	case parts.writer == "write/remote" && !listed:
		p.lists[own] = append(p.lists[own], credentialEntry)
	case parts.writer != "write/remote" && listed:
		if theirs, err := p.runsOwnAgent(controllers); err != nil || theirs {
			return parts, err
		}
		return parts, p.removeEntry(own, credentialEntry)
	}
	return parts, nil
}

// planPassword makes the password that keeps the cluster from the project's own ingest, and notes the cluster as one that sends
// there with a password.
func (p *Plan) planPassword(cluster string, parts *alloyParts) {
	if p.ingest.Cluster == "" || parts.writer == "write/local" || parts.writer == "" && p.Alloy.Lacks == "" {
		return
	}
	p.sends = []writer{clusterWriter(cluster)}
	if p.Alloy.Lacks != "" {
		p.makePassword(clusterWriter(cluster))
		parts.writer, p.Alloy.Lacks = "write/remote", ""
	}
}

// noteRemoval notes what goes with the cluster's derived Alloy, for a plan without one.
func (p *Plan) noteRemoval(controllers string) error {
	var err error
	if p.Alloy.Removed, err = runsDerived(p.root, controllers); err != nil || !p.Alloy.Removed {
		return err
	}
	p.Alloy.RemovedHostRules, err = p.listed(path.Join(controllers, Folder, "kustomization.yaml"), "components", platformAlloy+"/write/local")
	return err
}

// runsOwnAgent says whether the cluster has things of its own in the namespace alloy, and no derived Alloy.
func (p *Plan) runsOwnAgent(controllers string) (bool, error) {
	derived, err := runsDerived(p.root, controllers)
	if err != nil || derived {
		return false, err
	}
	theirs, err := additions(filepath.Join(p.root, controllers))
	return len(theirs) > 0, err
}

// handSignals are the platform's signals that the kustomization in folder lists itself.
func handSignals(folder string) (string, error) {
	components, err := kustomization.Values(kustomization.File(folder), "components")
	var out []string
	for _, c := range components {
		if _, signal, ok := strings.Cut(path.Clean(c), "autark8s/controllers/alloy/signals/"); ok {
			out = append(out, signal)
		}
	}
	return strings.Join(out, ", "), err
}

// runsDerived says whether the generated folder of the cluster's controllers lists Alloy.
func runsDerived(root, controllers string) (bool, error) {
	return lists(filepath.Join(root, controllers, Folder, "kustomization.yaml"), "resources", platformAlloy)
}

// refuseLeftParts refuses a cluster that lists parts of the platform's Alloy without Alloy itself, beside a derived one.
func refuseLeftParts(root, controllers, cluster string) error {
	derived, err := runsDerived(root, controllers)
	if err != nil || !derived {
		return err
	}
	folder := filepath.Join(root, controllers)
	whole, err := kustomization.Reaches(folder, "controllers/alloy", Folder)
	if err != nil || whole {
		return err
	}
	parts, err := platformParts(folder)
	if err != nil {
		return err
	}
	return fmt.Errorf("the cluster %s has its Alloy from %s/%s, and lists parts of the platform's Alloy itself: take %s out of %s first; a signal goes in telemetry.signals of topology/clusters/%s.yaml", cluster, controllers, Folder, printable.Text(strings.Join(parts, ", ")), path.Join(controllers, "kustomization.yaml"), cluster)
}

// platformParts are the entries of the kustomization in folder that are the platform's Alloy or a part of it, or a folder that
// lists one.
func platformParts(folder string) ([]string, error) {
	k, err := readOverlay(folder)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range slices.Concat(k.Resources, k.Components) {
		part := strings.Contains("/"+path.Clean(e)+"/", "/autark8s/controllers/alloy/")
		at := filepath.Join(folder, e)
		if info, err := os.Stat(at); !part && path.Clean(e) != Folder && !strings.Contains(e, "autark8s/") && err == nil && info.IsDir() {
			if part, err = kustomization.ReachesInto(at, "controllers/alloy"); err != nil {
				return nil, err
			}
		}
		if part {
			out = append(out, e)
		}
	}
	return out, nil
}

// CheckAdditions refuses a cluster whose own additions to Alloy need what its signals and the ingest no longer give it, or that lists
// parts of Alloy itself beside the derived one. alloy is what AlloyOf or a plan says of the cluster. It reads the project alone.
func CheckAdditions(root string, c topology.Cluster, ingest project.Ingest, alloy Alloy) error {
	controllers := path.Join("kubernetes", c.Name, "controllers")
	if alloy.ByHand {
		return refuseLeftParts(root, controllers, c.Name)
	}
	signals, err := c.Signals()
	if err != nil {
		return err
	}
	lacks := alloy.Lacks != "" && ingest.Cluster == "" // a sync makes the password of the project's own ingest
	if !ingest.Stated() || len(signals) == 0 || alloy.NoLGTM || lacks {
		return refuseAdditions(root, controllers, c.Name, alloy)
	}
	if slices.Contains(signals, "traces") {
		return nil
	}
	return refuseTracesFilter(root, controllers, c.Name)
}

// CheckIngest refuses an ingest, or none, that would take from one of the clusters what its own files need. It reads the project alone.
func CheckIngest(root string, clusters []topology.Cluster, ingest project.Ingest) error {
	if !ingest.Stated() {
		return refuseNoIngest(root)
	}
	if err := CheckTenants(root, ingest); err != nil {
		return err
	}
	var refused []error
	for _, c := range clusters {
		alloy, err := AlloyOf(root, c, ingest)
		if err == nil {
			err = CheckAdditions(root, c, ingest, alloy)
		}
		if err != nil {
			refused = append(refused, err)
		}
	}
	return errors.Join(refused...)
}

// refuseAdditions refuses a cluster that adds to its derived Alloy in a kustomization of its own, where it would run none.
func refuseAdditions(root, controllers, cluster string, alloy Alloy) error {
	if derived, err := runsDerived(root, controllers); err != nil || !derived {
		return err
	}
	added, err := additionsOf(root, cluster)
	if err != nil || added == "" {
		return err
	}
	added = printable.Text(added)
	why := "it would run none"
	if alloy.NoSignals {
		why = "it would run none without telemetry.signals in its topology file"
	}
	if alloy.Lacks != "" {
		why = "it would run none without its credential, " + alloy.Lacks
	}
	if alloy.NoLGTM {
		return fmt.Errorf("the cluster %s adds to Alloy, and it would run none until it runs LGTM, which waits: take %s first, and put it back once `autark8s cluster sync %s` lists LGTM", cluster, added, cluster)
	}
	return fmt.Errorf("the cluster %s adds to Alloy, and %s: take %s first", cluster, why, added)
}

// tracesFilter is the file of drop rules that signals/traces ships empty and a cluster fills.
const tracesFilter = "traces-drop.alloy"

// tracesParts are the components that only signals/traces defines: Alloy does not start with a filter that names one, alone.
var tracesParts = []string{
	"otelcol.receiver.otlp.default",
	"otelcol.processor.transform.cluster",
	"otelcol.processor.batch.default",
	"otelcol.processor.attributes.app_logs",
	"otelcol.exporter.loki.app_logs",
	"loki.process.app_logs",
}

var (
	alloyText = regexp.MustCompile("(?s)\"(?:\\\\.|[^\"\\\\])*\"|`[^`]*`|//[^\n]*|/\\*.*?\\*/")
	alloyName = regexp.MustCompile(`[\w.]+`)
)

// needsTraces says whether Alloy configuration names a part of signals/traces, outside its comments and strings.
func needsTraces(config string) bool {
	return slices.ContainsFunc(alloyName.FindAllString(alloyText.ReplaceAllString(config, " "), -1), func(name string) bool {
		return slices.ContainsFunc(tracesParts, func(part string) bool { return name == part || strings.HasPrefix(name, part+".") })
	})
}

// refuseTracesFilter refuses a cluster with a traces filter of its own that needs signals/traces, where its Alloy takes no traces.
func refuseTracesFilter(root, controllers, cluster string) error {
	folder := filepath.Join(root, controllers)
	k, err := readOverlay(folder)
	if err != nil {
		return err
	}
	var filters []string
	for _, e := range slices.Concat(k.Resources, k.Components) {
		if path.Clean(e) != Folder && filtersTraces(filepath.Join(folder, e), 0) {
			filters = append(filters, e)
		}
	}
	if slices.ContainsFunc(k.ConfigMaps, func(g generator) bool { return g.filtersTraces(folder) }) {
		filters = append(filters, tracesFilter+" of the generator of alloy-node")
	}
	if len(filters) == 0 {
		return nil
	}
	return fmt.Errorf("the cluster %s has a filter of its own for its traces, and would send none: Alloy does not start with the filter alone. Take %s out of %s first, or keep traces in telemetry.signals of topology/clusters/%s.yaml", cluster, printable.Text(strings.Join(filters, ", ")), path.Join(controllers, "kustomization.yaml"), cluster)
}

// filtersTraces says whether the kustomization in folder, or one it takes in, fills the traces filter with one that needs signals/traces. What can't be read does
// not: the kustomize check reports it.
func filtersTraces(folder string, depth int) bool {
	if info, err := os.Stat(folder); err != nil || !info.IsDir() || depth == maxDepth {
		return false
	}
	k, err := readOverlay(folder)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(k.ConfigMaps, func(g generator) bool { return g.filtersTraces(folder) }) ||
		slices.ContainsFunc(slices.Concat(k.Resources, k.Components), func(e string) bool { return filtersTraces(filepath.Join(folder, e), depth+1) })
}

// refuseNoIngest refuses to leave a project without an ingest while a cluster lists Alloy itself, adds to its derived one or runs
// LGTM.
func refuseNoIngest(root string) error {
	clusters, err := topology.EntryFiles(root)
	if err != nil {
		return err
	}
	var needs []string
	for _, c := range clusters {
		controllers := path.Join("kubernetes", c.Cluster, "controllers")
		folder := filepath.Join(root, controllers)
		byHand, err := project.ListsAlloy(root, c.Cluster)
		if err != nil {
			return err
		}
		derived, err := runsDerived(root, controllers)
		if err != nil {
			return err
		}
		if byHand {
			parts, err := platformParts(folder)
			if err != nil {
				return err
			}
			needs = append(needs, fmt.Sprintf("the cluster %s lists Alloy itself: take %s, and %s where it is listed, out of %s first", c.Cluster, strings.Join(parts, ", "), CredentialFile, project.OwnControllers(c.Cluster)))
		} else if derived {
			added, err := additionsOf(root, c.Cluster)
			if err != nil {
				return err
			}
			if added != "" {
				needs = append(needs, fmt.Sprintf("the cluster %s adds to Alloy, and it would run none: take %s first", c.Cluster, added))
			}
		}
		lgtm, err := project.RunsLGTM(root, c.Cluster)
		if err != nil {
			return err
		}
		if lgtm {
			needs = append(needs, fmt.Sprintf("the cluster %s runs LGTM, whose listener and certificate take the ingest's name: take lgtm out of kubernetes/%s/apps/kustomization.yaml first", c.Cluster, c.Cluster))
		}
	}
	if len(needs) == 0 {
		return nil
	}
	return fmt.Errorf("the project would have no observability.ingest:\n  %s", strings.Join(needs, "\n  "))
}

// compareIngest compares the settings that hold the ingest's address, which move to the generated folder from where
// v0.2 kept them.
func (p *Plan) compareIngest(url string) error {
	had, err := p.writtenAddress()
	if err != nil {
		return err
	}
	if url != "" && url != had {
		if p.Resent, err = model.Open(p.root).ResentTo(p.ingest, url); err != nil {
			return err
		}
	}
	vars, err := render(project.File, []any{observabilityVars(url)})
	if err != nil {
		return err
	}
	list, err := render(project.File, []any{struct {
		APIVersion string   `yaml:"apiVersion"`
		Kind       string   `yaml:"kind"`
		Resources  []string `yaml:"resources"`
	}{"kustomize.config.k8s.io/v1beta1", "Kustomization", []string{ingestVarsFile}}})
	if err != nil {
		return err
	}
	for _, f := range []struct {
		path    string
		content []byte
	}{{settingsGenerated + "/" + ingestVarsFile, vars}, {settingsGenerated + "/kustomization.yaml", list}, {settingsFolder + "/" + ingestVarsFile, nil}} {
		if err := p.compare(f.path, f.content); err != nil {
			return err
		}
	}
	file := settingsFolder + "/kustomization.yaml"
	if _, err := p.text(file); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return p.edit(file, func(path string, raw []byte) ([]byte, error) {
		return kustomization.ReplaceText(path, raw, "resources", ingestVarsFile, Folder)
	})
}

// writtenAddress is the ingest's address as the shared settings have it, or empty.
func (p *Plan) writtenAddress() (string, error) {
	for _, file := range []string{settingsGenerated + "/" + ingestVarsFile, settingsFolder + "/" + ingestVarsFile} {
		raw, err := p.text(file)
		if errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return "", err
		}
		var vars struct {
			Data map[string]string `yaml:"data"`
		}
		if err := decode(raw, &vars); err != nil {
			return "", fmt.Errorf("%s: %w", file, err)
		}
		return vars.Data["OBSERVABILITY_REMOTE_URL"], nil
	}
	return "", nil
}

// overlay is what additions reads of a kustomization.
type overlay struct {
	Namespace  string   `yaml:"namespace"`
	Resources  []string `yaml:"resources"`
	Components []string `yaml:"components"`
	Strategic  []string `yaml:"patchesStrategicMerge"`
	Patches    []struct {
		Path   string `yaml:"path"`
		Patch  string `yaml:"patch"`
		Target target `yaml:"target"`
	} `yaml:"patches"`
	ConfigMaps []generator `yaml:"configMapGenerator"`
	Secrets    []generator `yaml:"secretGenerator"`
}

// generator is a ConfigMap or a Secret that a kustomization makes or merges into.
type generator struct {
	target   `yaml:",inline"`
	Files    []string `yaml:"files"`
	Literals []string `yaml:"literals"`
}

// filtersTraces says whether the generator, of the kustomization in folder, puts a traces filter that needs signals/traces in
// Alloy's config. A file's key is its name unless given.
func (g generator) filtersTraces(folder string) bool {
	if g.Name != "alloy-node" {
		return false
	}
	return slices.ContainsFunc(g.Files, func(entry string) bool {
		key, file, named := strings.Cut(entry, "=")
		if !named {
			key, file = path.Base(entry), entry
		}
		if key != tracesFilter {
			return false
		}
		config, err := os.ReadFile(filepath.Join(folder, filepath.FromSlash(file)))
		return err == nil && needsTraces(string(config))
	}) || slices.ContainsFunc(g.Literals, func(entry string) bool {
		key, config, _ := strings.Cut(entry, "=")
		return key == tracesFilter && needsTraces(config)
	})
}

// target is what a patch is aimed at, or what a generator makes.
type target struct {
	Name      string `yaml:"name"`
	Namespace string `yaml:"namespace"`
}

// isAlloy says whether a patch aimed at t can be for Alloy: by the namespace, or by a name of its own without one.
func (t target) isAlloy() bool {
	return t.inAlloy() || t.Namespace == "" && slices.Contains(alloyNames, t.Name)
}

func (t target) inAlloy() bool { return t.Namespace == alloyNamespace }

// additionsOf are the additions of every layer of the cluster, as "<entries> out of <file>"; empty when there are none.
func additionsOf(root, cluster string) (string, error) {
	var out []string
	for _, layer := range []string{"controllers", "configs", "apps"} {
		folder := path.Join("kubernetes", cluster, layer)
		added, err := additions(filepath.Join(root, folder))
		if errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return "", err
		}
		if len(added) > 0 {
			out = append(out, strings.Join(added, ", ")+" out of "+path.Join(folder, "kustomization.yaml"))
		}
	}
	return strings.Join(out, ", and "), nil
}

// additions are the entries of the kustomization in folder that are in the platform's Alloy or aimed at it, but for the
// credential and the generated folder: they do not build, or do not apply, without it.
func additions(folder string) ([]string, error) {
	k, err := readOverlay(folder)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range slices.Concat(k.Resources, k.Components, k.Strategic) {
		if name := path.Clean(e); name != Folder && name != CredentialFile && aimsAtAlloy(folder, e, 0) {
			out = append(out, e)
		}
	}
	for _, p := range k.Patches {
		if p.Target.isAlloy() || p.Path != "" && aimsAtAlloy(folder, p.Path, 0) || inAlloy([]byte(p.Patch)) {
			name := p.Path
			if name == "" {
				name = "the patch of " + cmp.Or(p.Target.Name, patched(p.Patch), "Alloy")
			}
			out = append(out, name)
		}
	}
	for _, g := range slices.Concat(k.ConfigMaps, k.Secrets) {
		if g.inAlloy() {
			out = append(out, "the generator of "+g.Name)
		}
	}
	return out, nil
}

// named is what is read of an object to tell which one it is.
type named struct {
	Kind     string `yaml:"kind"`
	Metadata target `yaml:"metadata"`
}

// objects are the documents of raw that can be read as objects.
func objects(raw []byte) []named {
	file, err := yamledit.Parse(raw)
	if err != nil {
		return nil
	}
	var out []named
	for _, doc := range file.Docs() {
		var o named
		if doc.Decode(&o) == nil {
			out = append(out, o)
		}
	}
	return out
}

// patched is the kind and name of the object that a patch without a target names itself.
func patched(patch string) string {
	all := objects([]byte(patch))
	if len(all) == 0 {
		return ""
	}
	return strings.TrimSpace(all[0].Kind + " " + all[0].Metadata.Name)
}

// maxDepth is how many folders deep an entry is followed: a kustomization that takes itself in ends there.
const maxDepth = 8

// aimsAtAlloy says whether the entry, a file or a folder relative to folder, is part of the platform's Alloy, or holds an
// object of its namespace. What can't be read is not: the kustomize check reports it.
func aimsAtAlloy(folder, entry string, depth int) bool {
	if _, part, ok := strings.Cut(path.Clean(entry), "autark8s/controllers/"); ok {
		return part == "alloy" || strings.HasPrefix(part, "alloy/")
	}
	at := filepath.Join(folder, filepath.FromSlash(entry))
	info, err := os.Stat(at)
	if err != nil || depth == maxDepth {
		return false
	}
	if !info.IsDir() {
		raw, err := os.ReadFile(at)
		return err == nil && inAlloy(raw)
	}
	k, err := readOverlay(at)
	if err != nil {
		return false
	}
	if k.Namespace == alloyNamespace || slices.ContainsFunc(slices.Concat(k.ConfigMaps, k.Secrets), generator.inAlloy) {
		return true
	}
	files := slices.Concat(k.Resources, k.Components, k.Strategic)
	for _, p := range k.Patches {
		if p.Target.isAlloy() || inAlloy([]byte(p.Patch)) {
			return true
		}
		if p.Path != "" {
			files = append(files, p.Path)
		}
	}
	return slices.ContainsFunc(files, func(e string) bool { return aimsAtAlloy(at, e, depth+1) })
}

// inAlloy says whether a document of raw is an object in Alloy's namespace, or the namespace itself.
func inAlloy(raw []byte) bool {
	return slices.ContainsFunc(objects(raw), func(o named) bool {
		return o.Metadata.inAlloy() || o.Kind == "Namespace" && o.Metadata.Name == alloyNamespace
	})
}

func readOverlay(folder string) (overlay, error) {
	var k overlay
	file := kustomization.File(folder)
	raw, err := os.ReadFile(file)
	if err != nil {
		return k, err
	}
	if err := decode(raw, &k); err != nil {
		return k, fmt.Errorf("%s: %w", file, err)
	}
	return k, nil
}
