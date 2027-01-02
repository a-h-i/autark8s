// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package ingest

import (
	"bytes"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"filippo.io/age"
	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
)

// The acceptance tests of a cluster's Alloy following the project's ingest, as the maintainer approved its scenarios.

const (
	ingestZone     = "infra.example.com"
	ingestOutside  = "https://telemetry.example.net"
	platformAlloy  = "../../autark8s/controllers/alloy"
	credentialFile = "alloy/alloy-ingest.sops.yaml"
	ownFilter      = "alloy-metrics-drop"
)

// The Alloy a cluster runs: what its kustomizations list of the platform's, and the credential.
var (
	noAlloy     []string
	localAlloy  = []string{"alloy", "alloy/signals/audit", "alloy/signals/logs", "alloy/signals/metrics", "alloy/write/local"}
	remoteAlloy = []string{credentialFile, "alloy", "alloy/signals/audit", "alloy/signals/logs", "alloy/signals/metrics", "alloy/write/remote"}
)

// ingestProject is a project's folder, and the CLI built from this source, which `autark8s check` runs in turn.
type ingestProject struct{ root, cli string }

// newIngestProject makes a project with no ingest and the clusters, ready for `autark8s check`. Each cluster lists the signals
// metrics, logs and audit. A cluster of withCredential has its writer's credential file. Each test gets a copy of its own.
func newIngestProject(t *testing.T, clusters []string, withCredential ...string) ingestProject {
	t.Helper()
	needTools(t)
	if _, err := exec.LookPath("kustomize"); err != nil {
		t.Skip("kustomize is not installed")
	}
	repo, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	p := ingestProject{t.TempDir(), builtCLI(t)}
	name := strings.Join(clusters, " ") + "|" + strings.Join(withCredential, " ")
	entry, _ := startingProjects.LoadOrStore(name, &startingProject{})
	start := entry.(*startingProject)
	start.making.Lock()
	defer start.making.Unlock()
	if start.files != nil {
		if err := os.CopyFS(p.root, start.files); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if _, err := run(t, "init", p.root); err != nil {
		t.Fatal(err)
	}
	setRepo(t, p.root)
	// Without mise.toml the CLI runs its tools from PATH, not the project's pins.
	if err := os.Remove(filepath.Join(p.root, "mise.toml")); err != nil {
		t.Fatal(err)
	}
	host, err := os.ReadFile(filepath.Join(repo, "fixture-projects/forgejo/topology/hosts/ryzen-8700.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, p.path("topology/hosts/host-1.yaml"), strings.ReplaceAll(string(host), "ryzen-8700", "host-1"))
	key, err := age.ParseX25519Identity(os.Getenv("SOPS_AGE_KEY"))
	if err != nil {
		t.Fatal(err)
	}
	p.must(t, "admin", "add", "ada", "--age", key.Recipient().String())
	for _, cluster := range clusters {
		p.must(t, ingestClusterArgs(cluster)...)
		p.fill(t, "tofu/clusters/"+cluster+"/backend.sops.yaml", `["access_key_id"]`, `["secret_access_key"]`)
		p.edit(t, topology(cluster), func(c map[string]any) {
			c["telemetry"] = map[string]any{"signals": []any{"metrics", "logs", "audit"}}
		})
	}
	for _, cluster := range withCredential {
		p.must(t, "secret", "new", "--k8s-secret", "alloy/alloy-ingest", p.credential(cluster), "username", "password")
		p.fill(t, p.credential(cluster), `["stringData"]["username"]`, `["stringData"]["password"]`)
	}
	start.files = inMemory(t, p.root)
	return p
}

// startingProjects are the projects newIngestProject has made, by their clusters: each is made once, and every later test gets a copy.
var startingProjects sync.Map

type startingProject struct {
	making sync.Mutex
	files  fstest.MapFS
}

// inMemory is the folder's files, which outlive the test that made them.
func inMemory(t *testing.T, root string) fstest.MapFS {
	t.Helper()
	files := fstest.MapFS{}
	err := fs.WalkDir(os.DirFS(root), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		file := &fstest.MapFile{Mode: info.Mode(), ModTime: info.ModTime()}
		if info.Mode().IsRegular() {
			if file.Data, err = os.ReadFile(filepath.Join(root, path)); err != nil {
				return err
			}
		}
		files[path] = file
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func ingestClusterArgs(name string) []string {
	return clusterArgs(name, "--modules", "../m", "--tag", "v0.0.1")
}

func (p ingestProject) path(rel string) string { return filepath.Join(p.root, rel) }

// credential is where the cluster's writer has its credential.
func (ingestProject) credential(cluster string) string {
	return "kubernetes/" + cluster + "/controllers/" + credentialFile
}

// topology is the cluster's topology file, which lists its signals.
func topology(cluster string) string { return "topology/clusters/" + cluster + ".yaml" }

// statesNoSignals takes the signals out of the cluster's topology file, by hand.
func (p ingestProject) statesNoSignals(t *testing.T, cluster string) {
	t.Helper()
	p.edit(t, topology(cluster), func(c map[string]any) { delete(c, "telemetry") })
}

// own is the kustomization of the cluster's controllers, which its people edit.
func (ingestProject) own(cluster string) string {
	return "kubernetes/" + cluster + "/controllers/kustomization.yaml"
}

// fill gives each key of an encrypted file a throwaway value.
func (p ingestProject) fill(t *testing.T, file string, keys ...string) {
	t.Helper()
	for _, key := range keys {
		if out, err := exec.Command("sops", "set", p.path(file), key, `"throwaway"`).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
}

// copied is a copy of the project, for one case to change.
func (p ingestProject) copied(t *testing.T) ingestProject {
	t.Helper()
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS(p.root)); err != nil {
		t.Fatal(err)
	}
	return ingestProject{root, p.cli}
}

// says runs the command in the project on input, and returns all a person sees, without the test's own folder.
func (p ingestProject) says(t *testing.T, in io.Reader, args ...string) (string, error) {
	t.Helper()
	out, err := runIn(t, in, append([]string{"--project", p.root}, args...)...)
	if err != nil {
		out += err.Error()
	}
	return strings.ReplaceAll(out, p.root, "."), err
}

func (p ingestProject) must(t *testing.T, args ...string) string {
	t.Helper()
	out, err := p.says(t, noTerminal(), args...)
	if err != nil {
		t.Fatalf("autark8s %s: %s", strings.Join(args, " "), out)
	}
	return out
}

// check runs `autark8s check`, but for the check that fetches OpenTofu's modules and providers.
func (p ingestProject) check() (string, error) {
	out, err := exec.Command(p.cli, "--project", p.root, "check", "--skip", "tofu-validate").CombinedOutput()
	return strings.ReplaceAll(string(out), p.root, "."), err
}

func (p ingestProject) passesCheck(t *testing.T) {
	t.Helper()
	if out, err := p.check(); err != nil {
		t.Errorf("autark8s check: %s", out)
	}
}

// edit changes a YAML file of the project by hand.
func (p ingestProject) edit(t *testing.T, file string, change func(map[string]any)) {
	t.Helper()
	content := readYAML(t, p.path(file))
	change(content)
	var out bytes.Buffer
	encoder := yaml.NewEncoder(&out)
	encoder.SetIndent(2)
	if err := encoder.Encode(content); err != nil {
		t.Fatal(err)
	}
	writeFile(t, p.path(file), out.String())
}

func readYAML(t *testing.T, path string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	content := map[string]any{}
	if err := yaml.Unmarshal(raw, &content); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return content
}

// listed returns the files and folders a kustomization takes in, and those its own folders take in, as paths from the first.
func listed(t *testing.T, folder string) []string {
	t.Helper()
	var out []string
	content := readYAML(t, filepath.Join(folder, "kustomization.yaml"))
	for _, key := range []string{"resources", "components"} {
		entries, _ := content[key].([]any)
		for _, entry := range entries {
			path, _ := entry.(string)
			out = append(out, path)
			if _, err := os.Stat(filepath.Join(folder, path, "kustomization.yaml")); err == nil {
				for _, inner := range listed(t, filepath.Join(folder, path)) {
					out = append(out, filepath.Join(path, inner))
				}
			}
		}
	}
	return out
}

// alloy returns what the cluster runs of Alloy, sorted: the platform's parts, and the credential.
func (p ingestProject) alloy(t *testing.T, cluster string) []string {
	t.Helper()
	var out []string
	for _, entry := range listed(t, filepath.Dir(p.path(p.own(cluster)))) {
		if _, part, ok := strings.Cut(entry, "autark8s/controllers/"); ok && (part == "alloy" || strings.HasPrefix(part, "alloy/")) {
			out = append(out, part)
		} else if strings.HasSuffix(entry, credentialFile) {
			out = append(out, credentialFile)
		}
	}
	slices.Sort(out)
	return out
}

func (p ingestProject) runs(t *testing.T, cluster string, want []string) {
	t.Helper()
	want = slices.Sorted(slices.Values(want))
	if got := p.alloy(t, cluster); !slices.Equal(got, want) {
		t.Errorf("%s runs %v, want %v", cluster, got, want)
	}
}

// sendsTo holds the address every cluster's writer, and the ingest itself, read from the shared settings.
func (p ingestProject) sendsTo(t *testing.T, url string) {
	t.Helper()
	var got []map[string]any
	for _, entry := range listed(t, p.path("kubernetes/settings")) {
		if filepath.Base(entry) == "observability-vars.yaml" {
			data, _ := readYAML(t, p.path("kubernetes/settings/"+entry))["data"].(map[string]any)
			got = append(got, data)
		}
	}
	host, _, _ := strings.Cut(strings.TrimPrefix(url, "https://"), "/")
	want := []map[string]any{{"OBSERVABILITY_REMOTE_URL": url, "OBSERVABILITY_REMOTE_HOST": host}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the settings the clusters read have %v, want %v", got, want)
	}
}

// states holds what autark8s.yaml says of observability; nil is nothing.
func (p ingestProject) states(t *testing.T, ingest map[string]any) {
	t.Helper()
	section, _ := readYAML(t, p.path("autark8s.yaml"))["observability"].(map[string]any)
	if got, _ := section["ingest"].(map[string]any); !maps.Equal(got, ingest) {
		t.Errorf("the project states the ingest %v, want %v", got, ingest)
	}
}

// unchanged runs do, and fails when any file of the project is not as before.
func (p ingestProject) unchanged(t *testing.T, do func()) {
	t.Helper()
	before := projectTree(t, p.root)
	do()
	after := projectTree(t, p.root)
	for path := range maps.Keys(before) {
		if before[path] != after[path] {
			t.Errorf("changed or removed %s", path)
		}
	}
	for path := range maps.Keys(after) {
		if _, ok := before[path]; !ok {
			t.Errorf("created %s", path)
		}
	}
}

// names holds that the output matches each pattern, whatever its words are.
func names(t *testing.T, out string, patterns ...string) {
	t.Helper()
	for _, pattern := range patterns {
		if !regexp.MustCompile(pattern).MatchString(out) {
			t.Errorf("nothing matches %q in:\n%s", pattern, out)
		}
	}
}

// hasOwnFilter gives the cluster an addition of its own to Alloy: a metrics filter.
func (p ingestProject) hasOwnFilter(t *testing.T, cluster string) {
	t.Helper()
	folder := filepath.Dir(p.path(p.own(cluster))) + "/" + ownFilter + "/"
	writeFile(t, folder+"kustomization.yaml", "apiVersion: kustomize.config.k8s.io/v1alpha1\n"+
		"kind: Component\n"+
		"generatorOptions:\n"+
		"  disableNameSuffixHash: true\n"+
		"configMapGenerator:\n"+
		"  - name: alloy-node\n"+
		"    namespace: alloy\n"+
		"    behavior: merge\n"+
		"    files: [metrics-drop.alloy]\n")
	writeFile(t, folder+"metrics-drop.alloy", "prometheus.relabel \"drop\" {\n"+
		"  forward_to = [prometheus.remote_write.default.receiver]\n"+
		"}\n")
	p.edit(t, p.own(cluster), func(k map[string]any) { appendTo(k, "components", ownFilter) })
}

func appendTo(k map[string]any, key string, entries ...string) {
	list, _ := k[key].([]any)
	for _, entry := range entries {
		list = append(list, entry)
	}
	k[key] = list
}

// takesOut removes from the list of the kustomization every entry that has the text, and a list that ends empty.
func takesOut(k map[string]any, key, text string) {
	list, _ := k[key].([]any)
	list = slices.DeleteFunc(list, func(entry any) bool {
		path, _ := entry.(string)
		return strings.Contains(path, text)
	})
	if k[key] = list; len(list) == 0 {
		delete(k, key)
	}
}

// listsNoAlloy takes Alloy and its credential out of the cluster's own kustomization, by hand.
func (p ingestProject) listsNoAlloy(t *testing.T, cluster string) {
	t.Helper()
	p.edit(t, p.own(cluster), func(k map[string]any) {
		takesOut(k, "resources", platformAlloy)
		takesOut(k, "resources", credentialFile)
		takesOut(k, "components", platformAlloy)
	})
}

// listsAlloy puts Alloy, its signals, the remote writer and its credential in the cluster's own kustomization, by hand.
func (p ingestProject) listsAlloy(t *testing.T, cluster string) {
	t.Helper()
	p.listsNoAlloy(t, cluster)
	p.edit(t, p.own(cluster), func(k map[string]any) {
		appendTo(k, "resources", platformAlloy, credentialFile)
		for _, part := range []string{"signals/metrics", "signals/logs", "signals/audit", "write/remote"} {
			appendTo(k, "components", platformAlloy+"/"+part)
		}
	})
}

// Scenario 1, the file: a new cluster lists the signals it sends once the project has an ingest.
func TestObservabilityAcceptanceANewClusterListsItsSignals(t *testing.T) {
	t.Parallel()
	p := newIngestProject(t, nil)
	p.must(t, ingestClusterArgs("demo")...)
	got := readYAML(t, p.path(topology("demo")))["telemetry"]
	if want := map[string]any{"signals": []any{"metrics", "logs", "audit"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("the topology file of a new cluster states the telemetry %v, want %v", got, want)
	}
}

// Scenario 2: I state the project's ingest.
func TestObservabilityAcceptanceStateTheIngest(t *testing.T) {
	t.Parallel()
	project := newIngestProject(t, []string{"mon", "ci", "quiet"}, "ci", "quiet")
	project.statesNoSignals(t, "quiet")
	const quietStatesNone = `(?i)\bquiet\b.*\bsignals?\b|\bsignals?\b.*\bquiet\b`
	hostsToConfigure := `(?i)configure.*\bhosts?\b|\bhosts?\b.*configure`
	missingCredential := regexp.QuoteMeta(project.credential("mon"))
	for name, c := range map[string]struct {
		args   []string
		ingest map[string]any
		url    string
		mon    []string
		left   []string
	}{
		"a cluster of the project": {
			[]string{"--cluster", "mon"}, map[string]any{"cluster": "mon"}, "https://mon." + ingestZone, noAlloy,
			[]string{hostsToConfigure, `(?i)\blgtm\b.*\bmon\b|\bmon\b.*\blgtm\b`},
		},
		"a cluster that does not exist yet": {
			[]string{"--cluster", "later"}, map[string]any{"cluster": "later"}, "https://later." + ingestZone, remoteAlloy,
			[]string{hostsToConfigure, missingCredential, `(?i)\badd\b.*\blater\b|\blater\b.*\badd\b`},
		},
		"an address outside the project": {
			[]string{"--url", ingestOutside}, map[string]any{"url": ingestOutside}, ingestOutside, noAlloy,
			[]string{hostsToConfigure, missingCredential},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := project.copied(t)
			args := append([]string{"observability", "set"}, c.args...)
			for answer, in := range map[string]io.Reader{"no": interact.AsTerminal(strings.NewReader("n\n")), "no terminal and no --apply": noTerminal()} {
				p.unchanged(t, func() {
					out, err := p.says(t, in, args...)
					if err != nil || !strings.Contains(out, c.url) {
						t.Fatalf("%s: does not show the change to %s: %s", answer, c.url, out)
					}
				})
			}
			out, err := p.says(t, interact.AsTerminal(strings.NewReader("y\n")), args...)
			if err != nil {
				t.Fatalf("yes: %s", out)
			}
			names(t, out, quietStatesNone, hostsToConfigure)
			switch c.ingest["cluster"] {
			case "later":
				inOrder(t, out, "cluster add later", "cluster sync ci", "cluster sync mon")
			case "mon":
				syncList(t, out, "mon", "ci")
			default:
				syncList(t, out, "ci", "mon")
			}
			synced := p.syncs(t, "mon") + p.syncs(t, "ci")
			names(t, out+synced, c.left...)
			p.states(t, c.ingest)
			p.sendsTo(t, c.url)
			p.runs(t, "mon", c.mon)
			p.runs(t, "ci", remoteAlloy)
			p.runs(t, "quiet", noAlloy)
			p.passesCheck(t)
			names(t, p.must(t, "cluster", "sync", "quiet", "--files-only"), quietStatesNone)
		})
	}
}

// Scenario 4: I drop the ingest.
func TestObservabilityAcceptanceDropTheIngest(t *testing.T) {
	t.Parallel()
	p := newIngestProject(t, []string{"mon", "ci"}, "ci")
	set := []string{"observability", "set", "--cluster", "mon", "--apply"}
	p.must(t, set...)
	p.syncs(t, "mon")
	p.syncs(t, "ci")
	p.runs(t, "mon", noAlloy)
	p.runs(t, "ci", remoteAlloy)
	stated := projectTree(t, p.path("kubernetes"))

	out, err := p.says(t, interact.AsTerminal(strings.NewReader("y\n")), "observability", "unset")
	if err != nil {
		t.Fatalf("observability unset: %s", out)
	}
	p.states(t, nil)
	p.runs(t, "ci", remoteAlloy)
	syncList(t, out, "ci", "mon")
	p.syncs(t, "ci")
	p.syncs(t, "mon")
	p.runs(t, "mon", noAlloy)
	p.runs(t, "ci", noAlloy)
	p.passesCheck(t)
	if raw, err := os.ReadFile(p.path(p.credential("ci"))); err != nil || string(raw) != stated[p.path(p.credential("ci"))] {
		t.Errorf("the credential file of ci is not as it was: %v", err)
	}
	names(t, out, `(?i)host.*(go on|keep|continue).*send`, "autark8s host configure host-1")

	p.must(t, set...)
	p.syncs(t, "mon")
	p.syncs(t, "ci")
	if !maps.Equal(stated, projectTree(t, p.path("kubernetes"))) {
		t.Error("stating the ingest again does not bring the clusters' files back as they were")
	}
}

// Scenario 5: what needs Alloy, or the ingest, is not broken by dropping it.
func TestObservabilityAcceptanceDroppingBreaksNothing(t *testing.T) {
	t.Parallel()
	project := newIngestProject(t, []string{"mon", "ci"}, "ci")
	project.must(t, "observability", "set", "--cluster", "mon", "--apply")
	project.syncs(t, "mon")
	project.syncs(t, "ci")
	unset := []string{"observability", "unset", "--apply"}
	for name, c := range map[string]struct {
		given func(*testing.T, ingestProject)
		args  []string
		names []string
	}{
		"an addition of the cluster's own": {
			func(t *testing.T, p ingestProject) { p.hasOwnFilter(t, "ci") },
			unset, []string{`\bci\b`, ownFilter},
		},
		"Alloy listed by hand": {
			func(t *testing.T, p ingestProject) {
				p.listsAlloy(t, "ci")
				p.must(t, "cluster", "sync", "ci", "--files-only")
			},
			unset, []string{`\bci\b`, `(?i)alloy`},
		},
		"the LGTM stack": {
			func(t *testing.T, p ingestProject) { p.bringsUpLGTM(t, "mon") },
			unset, []string{`\bmon\b`, `(?i)\blgtm\b`},
		},
		"an addition, and a sync after the cluster sends no signal": {
			func(t *testing.T, p ingestProject) {
				p.hasOwnFilter(t, "ci")
				p.edit(t, topology("ci"), func(c map[string]any) { c["telemetry"] = map[string]any{"signals": []any{}} })
			},
			[]string{"cluster", "sync", "ci", "--files-only"}, []string{`\bci\b`, ownFilter},
		},
		"an addition, and a sync after the cluster's signals are taken out": {
			func(t *testing.T, p ingestProject) {
				p.hasOwnFilter(t, "ci")
				p.statesNoSignals(t, "ci")
			},
			[]string{"cluster", "sync", "ci", "--files-only"}, []string{`\bci\b`, ownFilter},
		},
		"an addition, and an ingest that leaves the cluster without a credential": {
			func(t *testing.T, p ingestProject) {
				p.bringsUpLGTM(t, "mon")
				p.hasOwnFilter(t, "mon")
			},
			[]string{"observability", "set", "--url", ingestOutside, "--apply"}, []string{`\bmon\b`, ownFilter},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := project.copied(t)
			c.given(t, p)
			if c.args[0] == "observability" {
				p.refusesBeforeAsking(t, c.args[:len(c.args)-1], c.names...)
			}
			p.unchanged(t, func() {
				out, err := p.says(t, noTerminal(), c.args...)
				if err == nil {
					t.Errorf("autark8s %s did not stop:\n%s", strings.Join(c.args, " "), out)
				}
				names(t, out, c.names...)
			})
		})
	}
}

// Scenario 13: a project that has not moved is stopped, and nothing of it changes.
func TestObservabilityAcceptanceAProjectThatHasNotMoved(t *testing.T) {
	t.Parallel()
	project := newIngestProject(t, []string{"ci"}, "ci")
	project.listsNoAlloy(t, "ci")
	project.statesNoSignals(t, "ci")
	const today = "https://observability." + ingestZone
	baseURL := func(t *testing.T, p ingestProject) {
		t.Helper()
		p.edit(t, "autark8s.yaml", func(s map[string]any) {
			s["observability"] = map[string]any{"base_remote_url": ingestOutside}
		})
		p.hasV02Settings(t, ingestOutside)
	}
	stateOnly := func(t *testing.T, p ingestProject) {
		t.Helper()
		p.edit(t, "autark8s.yaml", func(s map[string]any) {
			s["observability"] = map[string]any{"ingest": map[string]any{"url": ingestOutside}}
		})
	}
	listed := func(t *testing.T, p ingestProject) {
		t.Helper()
		p.listsAlloy(t, "ci")
		p.hasV02Settings(t, today)
	}
	for name, c := range map[string]struct {
		given, byHand func(*testing.T, ingestProject)
		names         []string
	}{
		"a base_remote_url and no ingest": {
			baseURL, stateOnly, []string{`base_remote_url`, `autark8s\.yaml`, `\bingest\b`},
		},
		"a cluster that lists Alloy, and an ingest is stated by hand": {
			listed, stateOnly, []string{`(?i)alloy`, `\bci\b`, `\bingest\b`},
		},
		"a cluster that lists Alloy, and it is taken out by hand": {
			listed, func(t *testing.T, p ingestProject) { p.listsNoAlloy(t, "ci") }, []string{`(?i)alloy`, `\bci\b`, `\bingest\b`},
		},
		"both a base_remote_url and an ingest": {
			func(t *testing.T, p ingestProject) {
				baseURL(t, p)
				p.edit(t, "autark8s.yaml", func(s map[string]any) {
					s["observability"].(map[string]any)["ingest"] = map[string]any{"url": "https://other.example.net"}
				})
			},
			stateOnly, []string{`base_remote_url`, `autark8s\.yaml`, `\bingest\b`},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			given := project.copied(t)
			c.given(t, given)
			for _, args := range [][]string{
				{"check"},
				{"cluster", "sync", "ci"},
				{"cluster", "sync", "ci", "--files-only"},
				{"cluster", "sync", "ci", "--check"},
				ingestClusterArgs("later"),
				{"observability", "set", "--url", "https://new.example.net", "--apply"},
				{"observability", "unset", "--apply"},
			} {
				t.Run(strings.Join(args[:min(len(args), 4)], " "), func(t *testing.T) {
					p := given.copied(t)
					p.unchanged(t, func() {
						out, err := "", error(nil)
						if args[0] == "check" {
							out, err = p.check()
						} else {
							out, err = p.says(t, noTerminal(), args...)
						}
						if err == nil {
							t.Fatalf("a project that has not moved is not refused:\n%s", out)
						}
						names(t, out, append(c.names, "autark8s update")...)
					})
				})
			}
			t.Run("the steps by hand are enough", func(t *testing.T) {
				c.byHand(t, given)
				given.must(t, "cluster", "sync", "ci", "--files-only")
				given.passesCheck(t)
			})
		})
	}
}

// hasV02Settings gives the project its shared settings as v0.2 kept them: the address in a file of its own, beside the others.
func (p ingestProject) hasV02Settings(t *testing.T, url string) {
	t.Helper()
	const folder = "kubernetes/settings/"
	if err := os.RemoveAll(p.path(folder + "generated")); err != nil {
		t.Fatal(err)
	}
	p.edit(t, folder+"kustomization.yaml", func(k map[string]any) {
		takesOut(k, "resources", "generated")
		takesOut(k, "resources", "observability-vars.yaml")
		appendTo(k, "resources", "observability-vars.yaml")
	})
	writeFile(t, p.path(folder+"observability-vars.yaml"), "# Generated by autark8s cluster sync from autark8s.yaml. Don't edit.\n"+
		"apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: observability-vars\n  namespace: flux-system\n"+
		"data:\n  OBSERVABILITY_REMOTE_URL: "+url+"\n  OBSERVABILITY_REMOTE_HOST: "+strings.TrimPrefix(url, "https://")+"\n")
}
