// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package entail

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/internal/project"
)

const (
	generatedFile  = "kubernetes/t/controllers/generated/kustomization.yaml"
	credentialPath = "kubernetes/t/controllers/" + CredentialFile
	filterFolder   = "kubernetes/t/controllers/drop/"
	metricsFilter  = "kind: Component\nconfigMapGenerator:\n  - name: alloy-node\n    namespace: alloy\n    behavior: merge\n    files: [metrics-drop.alloy]\n"
)

// withIngest is a project whose cluster t is on Flux and whose autark8s.yaml states the ingest, written as YAML; empty is none.
func withIngest(t *testing.T, ingest string) string {
	t.Helper()
	root := newProject(t, "w1: { host: h1, storage_pool: vms }")
	write(t, root, "kubernetes/t/t.autark8s.yaml", "")
	state(t, root, ingest)
	return root
}

// runsLGTM gives the cluster t the platform's LGTM.
func runsLGTM(t *testing.T, root string) {
	t.Helper()
	write(t, root, "kubernetes/t/apps/kustomization.yaml", "kind: Kustomization\nresources: [lgtm]\n")
	write(t, root, "kubernetes/t/apps/lgtm/kustomization.yaml", "kind: Kustomization\nresources: [../../../autark8s/apps/lgtm]\n")
}

// sendingOut is a project whose cluster t sends to an ingest outside it, with its credential.
func sendingOut(t *testing.T) string {
	t.Helper()
	root := withIngest(t, "{ url: https://x.example.com }")
	write(t, root, credentialPath, credential)
	return root
}

const credential = "kind: Secret\nmetadata: { name: alloy-ingest, namespace: alloy }\nstringData: { username: \"ENC[t]\", password: \"ENC[p]\" }\n"

func state(t *testing.T, root, ingest string) {
	t.Helper()
	section := ""
	if ingest != "" {
		section = "observability: { ingest: " + ingest + " }\n"
	}
	write(t, root, "autark8s.yaml", section+"repo: { url: \"ssh://git@git.example.com:2222/o/p\" }\ndns: { infra: { zone: infra.example.com } }\n"+leIssuer)
}

func sends(t *testing.T, root, signals string) {
	t.Helper()
	raw := read(t, root, "topology/clusters/t.yaml")
	raw, _, _ = strings.Cut(raw, "telemetry:")
	write(t, root, "topology/clusters/t.yaml", raw+"telemetry: { signals: "+signals+" }\n")
}

// alloyOf is what the cluster's generated kustomization lists of Alloy, and its own of the credential.
func alloyOf(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	for _, file := range []string{generatedFile, ownFile} {
		var k struct{ Resources, Components []string }
		if err := yaml.Unmarshal([]byte(read(t, root, file)), &k); err != nil {
			t.Fatal(err)
		}
		for _, e := range slices.Concat(k.Resources, k.Components) {
			if _, part, ok := strings.Cut(e, "autark8s/controllers/alloy"); ok {
				out = append(out, "alloy"+part)
			} else if e == CredentialFile {
				out = append(out, "credential")
			}
		}
	}
	return out
}

func TestAClustersAlloyFollowsTheIngest(t *testing.T) {
	local := []string{"alloy", "alloy/signals/metrics", "alloy/signals/logs", "alloy/signals/audit", "alloy/write/local"}
	remote := []string{"alloy", "alloy/signals/metrics", "alloy/signals/logs", "alloy/signals/audit", "alloy/write/remote", "credential"}
	for name, c := range map[string]struct {
		ingest, signals string
		credential      bool
		lgtm            bool
		want            []string
		says            Alloy
	}{
		"no ingest":                          {"", "", true, false, nil, Alloy{}},
		"the ingest's own cluster":           {"{ cluster: t }", "", false, true, local, Alloy{}},
		"the ingest's own, before LGTM":      {"{ cluster: t }", "", false, false, nil, Alloy{NoLGTM: true}},
		"the ingest's own, with an address":  {"{ cluster: t, url: https://x.example.com }", "", true, true, local, Alloy{}},
		"another, with its credential":       {"{ url: https://x.example.com }", "", true, false, remote, Alloy{}},
		"another, without":                   {"{ url: https://x.example.com }", "", false, false, nil, Alloy{Lacks: credentialPath}},
		"the ingest's cluster is not there":  {"{ cluster: later }", "", true, false, remote, Alloy{NoCluster: "later"}},
		"two signals":                        {"{ cluster: t }", "[logs, metrics]", false, true, []string{"alloy", "alloy/signals/metrics", "alloy/signals/logs", "alloy/write/local"}, Alloy{}},
		"traces too":                         {"{ url: https://x.example.com }", "[metrics, logs, audit, traces]", true, false, slices.Insert(slices.Clone(remote), 4, "alloy/signals/traces"), Alloy{}},
		"no signal":                          {"{ url: https://x.example.com }", "[]", true, false, nil, Alloy{}},
		"no signal, the ingest's own":        {"{ cluster: t }", "[]", false, false, nil, Alloy{}},
		"no signal and no credential either": {"{ url: https://x.example.com }", "[]", false, false, nil, Alloy{}},
	} {
		t.Run(name, func(t *testing.T) {
			root := withIngest(t, c.ingest)
			if c.signals != "" {
				sends(t, root, c.signals)
			}
			if c.lgtm {
				runsLGTM(t, root)
			}
			if c.credential {
				write(t, root, credentialPath, credential)
			}
			if p := sync(t, root); p.Alloy != c.says {
				t.Errorf("says %+v, want %+v", p.Alloy, c.says)
			}
			if got := alloyOf(t, root); !slices.Equal(got, c.want) {
				t.Errorf("runs %v, want %v", got, c.want)
			}
			if p := sync(t, root); len(p.Changes) > 0 {
				t.Errorf("a second sync changes %v", changes(p))
			}
			if c.credential {
				read(t, root, credentialPath)
			}
		})
	}
}

func TestAClusterThatStatesNoSignalsRunsNoAlloy(t *testing.T) {
	for ingest, says := range map[string]Alloy{
		"":                               {},
		"{ cluster: t }":                 {NoSignals: true},
		"{ url: https://x.example.com }": {NoSignals: true},
	} {
		root := withIngest(t, ingest)
		write(t, root, credentialPath, "kind: Secret\n")
		file := "topology/clusters/t.yaml"
		without, _, _ := strings.Cut(read(t, root, file), "telemetry:")
		write(t, root, file, without)
		if p := sync(t, root); p.Alloy != says {
			t.Errorf("%q: says %+v, want %+v", ingest, p.Alloy, says)
		}
		if got := alloyOf(t, root); len(got) > 0 {
			t.Errorf("%q: runs %v", ingest, got)
		}
	}
}

func TestTheIngestComesAndGoesAndTheClustersFilesComeBackAsTheyWere(t *testing.T) {
	root := withIngest(t, "{ url: https://x.example.com }")
	write(t, root, credentialPath, "kind: Secret\n")
	files := func() map[string]string {
		out := map[string]string{}
		for _, f := range []string{ownFile, generatedFile, "kubernetes/settings/generated/observability-vars.yaml"} {
			out[f] = read(t, root, f)
		}
		return out
	}
	sync(t, root)
	stated := files()
	state(t, root, "")
	sync(t, root)
	if got := alloyOf(t, root); len(got) > 0 {
		t.Errorf("runs %v with no ingest", got)
	}
	vars := documents[testObject](t, read(t, root, "kubernetes/settings/generated/observability-vars.yaml"))[0]
	if want := map[string]string{"OBSERVABILITY_REMOTE_URL": "", "OBSERVABILITY_REMOTE_HOST": ""}; !maps.Equal(vars.Data, want) {
		t.Errorf("the settings hold %v, want both keys, empty", vars.Data)
	}
	state(t, root, "{ url: https://x.example.com }")
	sync(t, root)
	if got := files(); !maps.Equal(got, stated) {
		t.Errorf("not as they were: %v", got)
	}
}

type testObject struct{ Data map[string]string }

func TestAClusterThatListsAlloyItselfIsLeftAlone(t *testing.T) {
	for name, own := range map[string]string{
		"in its kustomization": "kind: Kustomization\nresources:\n  - ../../autark8s/controllers/alloy\n  - alloy/alloy-ingest.sops.yaml\n  - generated\ncomponents:\n  - our-writer\n",
		"in a folder of its":   "kind: Kustomization\nresources:\n  - ours\n  - generated\n",
	} {
		t.Run(name, func(t *testing.T) {
			root := withIngest(t, "{ cluster: t }")
			write(t, root, ownFile, own)
			write(t, root, "kubernetes/t/controllers/ours/kustomization.yaml", "kind: Kustomization\nresources:\n  - ../../../autark8s/controllers/alloy\n")
			if name != "in a folder of its" {
				write(t, root, "kubernetes/t/controllers/ours/kustomization.yaml", "kind: Kustomization\n")
			}
			if p := sync(t, root); p.Alloy != (Alloy{ByHand: true}) {
				t.Errorf("says %+v", p.Alloy)
			}
			if strings.Contains(read(t, root, generatedFile), "alloy") || read(t, root, ownFile) != own {
				t.Errorf("generated:\n%s\nown:\n%s", read(t, root, generatedFile), read(t, root, ownFile))
			}
			state(t, root, "")
			if _, err := forCluster(root, "t", nil); err == nil || !strings.Contains(err.Error(), "has not moved") {
				t.Errorf("without an ingest: %v", err)
			}
		})
	}
}

func TestAClustersOwnAdditionsKeepItsAlloy(t *testing.T) {
	for name, c := range map[string]struct {
		own   string
		files map[string]string
		names string // empty is no addition
	}{
		"a component that merges into its config": {"components:\n  - drop\n", map[string]string{"kustomization.yaml": metricsFilter}, "drop"},
		"a component under another name":          {"components:\n  - drop\n", map[string]string{"kustomization.yml": metricsFilter}, "drop"},
		"a component of components":               {"components:\n  - drop\n", map[string]string{"kustomization.yaml": "kind: Component\ncomponents: [more]\n", "more/kustomization.yaml": metricsFilter}, "drop"},
		"a policy in its namespace":               {"resources:\n  - drop/policy.yaml\n", map[string]string{"policy.yaml": "kind: NetworkPolicy\nmetadata: { name: p, namespace: alloy }\n"}, "drop/policy.yaml"},
		"a patch of its release":                  {"patches:\n  - path: drop/patch.yaml\n", map[string]string{"patch.yaml": "kind: HelmRelease\nmetadata: { name: alloy, namespace: alloy }\n"}, "drop/patch.yaml"},
		"a patch aimed at its release":            {"patches:\n  - path: drop/patch.yaml\n    target: { kind: HelmRelease, name: alloy-rules }\n", map[string]string{"patch.yaml": "- op: remove\n"}, "drop/patch.yaml"},
		"a patch of its namespace":                {"patches:\n  - path: drop/patch.yaml\n", map[string]string{"patch.yaml": "kind: Namespace\nmetadata: { name: alloy }\n"}, "drop/patch.yaml"},
		"a patch written in place":                {"patches:\n  - target: { name: alloy }\n    patch: '[]'\n", nil, "the patch of alloy"},
		"a patch in place that names its object":  {"patches:\n  - patch: |\n      kind: Namespace\n      metadata: { name: alloy }\n", nil, "the patch of Namespace alloy"},
		"a generator":                             {"configMapGenerator:\n  - { name: alloy-node, namespace: alloy, behavior: merge }\n", nil, "alloy-node"},
		"a patch aimed at its namespace":          {"patches:\n  - target: { kind: DaemonSet, name: ours, namespace: alloy }\n    patch: '[]'\n", nil, "the patch of ours"},
		"a folder that sets its namespace":        {"resources:\n  - drop\n", map[string]string{"kustomization.yaml": "namespace: alloy\nresources: [rules.yaml]\n", "rules.yaml": "kind: ConfigMap\nmetadata: { name: rules }\n"}, "drop"},
		"a folder with a patch aimed at it":       {"components:\n  - drop\n", map[string]string{"kustomization.yaml": "kind: Component\npatches:\n  - target: { name: alloy }\n    patch: '[]'\n"}, "drop"},
		"a folder with a patch in place":          {"components:\n  - drop\n", map[string]string{"kustomization.yaml": "kind: Component\npatches:\n  - patch: |\n      kind: DaemonSet\n      metadata: { name: ours, namespace: alloy }\n"}, "drop"},
		"a folder with a patch in a file":         {"components:\n  - drop\n", map[string]string{"kustomization.yaml": "kind: Component\npatches:\n  - path: patch.yaml\n", "patch.yaml": "kind: DaemonSet\nmetadata: { name: ours, namespace: alloy }\n"}, "drop"},
		"a patch of another namespace's object":   {"patches:\n  - path: drop/patch.yaml\n", map[string]string{"patch.yaml": "kind: Deployment\nmetadata: { name: ours, namespace: ours }\n"}, ""},
		"another namespace":                       {"resources:\n  - drop/namespace.yaml\n", map[string]string{"namespace.yaml": "kind: Namespace\nmetadata: { name: ours }\n"}, ""},
		"another namespace's":                     {"resources:\n  - drop/policy.yaml\npatches:\n  - target: { name: alloy, namespace: monitoring }\n    patch: '[]'\n", map[string]string{"policy.yaml": "kind: NetworkPolicy\nmetadata: { name: alloy, namespace: ours }\n"}, ""},
		"a file that is not there":                {"resources:\n  - drop\n", nil, ""},
		"a folder that takes itself in":           {"resources:\n  - drop\n", map[string]string{"kustomization.yaml": "resources: [../drop]\n"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			root := sendingOut(t)
			write(t, root, ownFile, "kind: Kustomization\n"+c.own)
			for f, text := range c.files {
				write(t, root, filterFolder+f, text)
			}
			sync(t, root)
			for why, lose := range map[string]func(){
				"no ingest": func() { state(t, root, "") },
				"no credential": func() {
					if err := os.Remove(filepath.Join(root, credentialPath)); err != nil {
						t.Fatal(err)
					}
				},
				"no LGTM":   func() { state(t, root, "{ cluster: t }") },
				"no signal": func() { sends(t, root, "[]") },
			} {
				state(t, root, "{ url: https://x.example.com }")
				write(t, root, credentialPath, credential)
				lose()
				_, err := forCluster(root, "t", nil)
				if c.names == "" {
					if err != nil {
						t.Errorf("%s: %v", why, err)
					}
				} else if err == nil || !strings.Contains(err.Error(), c.names) || !strings.Contains(err.Error(), "cluster t") {
					t.Errorf("%s: %v; want a refusal that names %s", why, err, c.names)
				}
				sends(t, root, "[metrics, logs, audit]")
			}
		})
	}
}

func TestAClustersOwnTracesFilterKeepsItsTraces(t *testing.T) {
	const drop = "otelcol.processor.filter \"drop\" {\n  output {\n    traces = [otelcol.processor.batch.default.input]\n  }\n}\n"
	filter := strings.ReplaceAll(metricsFilter, "metrics-drop.alloy", "traces-drop.alloy")
	inDrop := "components:\n  - drop\n"
	for name, c := range map[string]struct {
		own   string
		files map[string]string
		names string // empty is no filter that needs traces
	}{
		"a component":                      {inDrop, map[string]string{"kustomization.yaml": filter, "traces-drop.alloy": drop}, "drop"},
		"a component of components":        {inDrop, map[string]string{"kustomization.yaml": "kind: Component\ncomponents: [more]\n", "more/kustomization.yaml": filter, "more/traces-drop.alloy": drop}, "drop"},
		"a file under another name":        {inDrop, map[string]string{"kustomization.yaml": strings.ReplaceAll(filter, "[traces-drop.alloy]", "[traces-drop.alloy=ours.alloy]"), "ours.alloy": drop}, "drop"},
		"a generator of its own file":      {"configMapGenerator:\n  - { name: alloy-node, namespace: alloy, behavior: merge, files: [drop/traces-drop.alloy] }\n", map[string]string{"traces-drop.alloy": drop}, "generator of alloy-node"},
		"a literal":                        {"configMapGenerator:\n  - name: alloy-node\n    literals: ['traces-drop.alloy=x = [otelcol.processor.batch.default.input]']\n", nil, "generator of alloy-node"},
		"an empty file":                    {inDrop, map[string]string{"kustomization.yaml": filter, "traces-drop.alloy": ""}, ""},
		"comments and strings":             {inDrop, map[string]string{"kustomization.yaml": filter, "traces-drop.alloy": "// " + strings.ReplaceAll(drop, "\n", "\n// ") + "\n/* " + drop + "*/\nx = \"otelcol.processor.batch.default\"\n"}, ""},
		"a comment before a filter":        {inDrop, map[string]string{"kustomization.yaml": filter, "traces-drop.alloy": "// https://example.com/*\n" + drop}, "drop"},
		"a filter that goes to the ingest": {inDrop, map[string]string{"kustomization.yaml": filter, "traces-drop.alloy": strings.ReplaceAll(drop, "processor.batch", "exporter.otlphttp")}, ""},
		"a file that is not there":         {inDrop, map[string]string{"kustomization.yaml": filter}, ""},
		"a metrics filter":                 {inDrop, map[string]string{"kustomization.yaml": metricsFilter, "metrics-drop.alloy": drop}, ""},
		"another ConfigMap":                {inDrop, map[string]string{"kustomization.yaml": strings.ReplaceAll(filter, "alloy-node", "ours"), "traces-drop.alloy": drop}, ""},
		"a folder that takes itself in":    {inDrop, map[string]string{"kustomization.yaml": "components: [../drop]\n"}, ""},
		"a component that is not there":    {inDrop, nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			root := sendingOut(t)
			write(t, root, ownFile, "kind: Kustomization\n"+c.own)
			for f, text := range c.files {
				write(t, root, filterFolder+f, text)
			}
			sends(t, root, "[metrics, traces]")
			sync(t, root)
			sends(t, root, "[metrics]")
			_, err := forCluster(root, "t", nil)
			if c.names == "" {
				if err != nil {
					t.Error(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), "filter of its own for its traces") || !strings.Contains(err.Error(), c.names+" out of "+ownFile) {
				t.Errorf("%v; want a refusal that names %s", err, c.names)
			}
		})
	}
}

// The components a filter is judged by are those the platform's traces signal defines beside the filter itself.
func TestTheTracesPartsAreThoseThePlatformDefines(t *testing.T) {
	config, err := os.ReadFile("../../../kubernetes/controllers/alloy/signals/traces/traces.alloy")
	if err != nil {
		t.Fatal(err)
	}
	var defined []string
	for _, m := range regexp.MustCompile(`(?m)^([a-z_.0-9]+) "(\w+)" \{`).FindAllStringSubmatch(string(config), -1) {
		defined = append(defined, m[1]+"."+m[2])
	}
	if !slices.Equal(defined, tracesParts) {
		t.Errorf("signals/traces defines %v; a filter is judged by %v", defined, tracesParts)
	}
}

func TestTheIngestStaysWhileAnyClusterRunsLGTM(t *testing.T) {
	root := withIngest(t, "")
	write(t, root, "kubernetes/mon/mon.autark8s.yaml", "")
	write(t, root, "kubernetes/mon/apps/kustomization.yaml", "resources: [lgtm]\n")
	write(t, root, "kubernetes/mon/apps/lgtm/kustomization.yaml", "resources: [../../../autark8s/apps/lgtm]\n")
	if _, err := forCluster(root, "t", nil); err == nil || !strings.Contains(err.Error(), "cluster mon runs LGTM") {
		t.Errorf("a sync of another cluster: %v", err)
	}
	if p, err := forChanged(root, "t", nil, setIngest(project.Ingest{Cluster: "mon"})); err != nil || len(p.Changes) == 0 {
		t.Errorf("with an ingest: %v, %v", changes(p), err)
	}
}

func TestTheIngestStaysWhileAnyClusterAddsToAlloy(t *testing.T) {
	root := withIngest(t, "{ url: https://x.example.com }")
	sync(t, root)
	write(t, root, "kubernetes/ci/ci.autark8s.yaml", "")
	write(t, root, "kubernetes/ci/controllers/kustomization.yaml", "kind: Kustomization\ncomponents:\n  - drop\n")
	write(t, root, "kubernetes/ci/controllers/drop/kustomization.yaml", metricsFilter)
	write(t, root, "kubernetes/ci/controllers/generated/kustomization.yaml", "resources: [../../../autark8s/controllers/alloy]\n")
	state(t, root, "")
	if p, err := forCluster(root, "t", nil); err == nil || !strings.Contains(err.Error(), "cluster ci adds to Alloy") || !strings.Contains(err.Error(), "drop") {
		t.Errorf("a sync of another cluster: %v, %v", changes(p), err)
	}
}

func TestAnObjectForAlloyInAnotherLayerIsAnAddition(t *testing.T) {
	for _, layer := range []string{"configs", "apps"} {
		root := sendingOut(t)
		sync(t, root)
		folder := "kubernetes/t/" + layer + "/"
		write(t, root, folder+"kustomization.yaml", "kind: Kustomization\nresources: [policy.yaml]\n")
		write(t, root, folder+"policy.yaml", "kind: CiliumNetworkPolicy\nmetadata: { name: ours, namespace: alloy }\n")
		for name, plan := range map[string]func() error{
			"no ingest":  func() error { _, err := forChanged(root, "t", nil, setIngest(project.Ingest{})); return err },
			"no signals": func() error { sends(t, root, "[]"); _, err := forCluster(root, "t", nil); return err },
		} {
			if err := plan(); err == nil || !strings.Contains(err.Error(), "take policy.yaml out of "+folder+"kustomization.yaml first") {
				t.Errorf("%s, %s: %v", layer, name, err)
			}
		}
	}
}

func TestAnAgentOfTheClustersOwnInItsNamespaceIsNoAddition(t *testing.T) {
	for _, ingest := range []string{"", "{ cluster: t }", "{ url: https://x.example.com }"} {
		root := withIngest(t, ingest)
		sends(t, root, "[]")
		write(t, root, ownFile, "kind: Kustomization\nresources:\n  - drop\n  - alloy/alloy-ingest.sops.yaml\n")
		write(t, root, "kubernetes/t/controllers/alloy/alloy-ingest.sops.yaml", "kind: Secret\n")
		write(t, root, filterFolder+"kustomization.yaml", "resources: [agent.yaml]\n")
		write(t, root, filterFolder+"agent.yaml", "kind: Namespace\nmetadata: { name: alloy }\n---\nkind: ConfigMap\nmetadata: { name: ours, namespace: alloy }\n")
		sync(t, root)
		if p := sync(t, root); len(p.Changes) > 0 || !slices.Equal(alloyOf(t, root), []string{"credential"}) {
			t.Errorf("%q: changes %v, runs %v", ingest, changes(p), alloyOf(t, root))
		}
	}
}

func TestAPlatformPartInTheClustersOwnFileGetsNoSecondOne(t *testing.T) {
	for _, part := range []string{"write/local", "signals/traces"} {
		own := "kind: Kustomization\nresources:\n  - generated\n  - alloy/alloy-ingest.sops.yaml\ncomponents:\n  - ../../autark8s/controllers/alloy/" + part + "\n"
		root := withIngest(t, "{ cluster: t }")
		write(t, root, ownFile, own)
		if p := sync(t, root); !p.Alloy.ByHand || strings.Contains(read(t, root, generatedFile), "alloy") {
			t.Errorf("%s: says %+v, generated:\n%s", part, p.Alloy, read(t, root, generatedFile))
		}

		derived := sendingOut(t)
		sync(t, derived)
		write(t, derived, ownFile, own)
		if _, err := forCluster(derived, "t", nil); err == nil || !strings.Contains(err.Error(), part) || !strings.Contains(err.Error(), "cluster t") {
			t.Errorf("%s beside a derived Alloy: %v", part, err)
		}
	}
}

func TestASyncMovesTheSettingsOfV02(t *testing.T) {
	root := withIngest(t, "{ cluster: t }")
	const list = "kubernetes/settings/kustomization.yaml"
	write(t, root, "kubernetes/settings/observability-vars.yaml", "kind: ConfigMap\n")
	write(t, root, list, "# ours\nkind: Kustomization\nresources:\n  - ./observability-vars.yaml # mine\n  - repo-vars.yaml\n")
	sync(t, root)
	if _, err := os.Stat(filepath.Join(root, "kubernetes/settings/observability-vars.yaml")); !os.IsNotExist(err) {
		t.Errorf("the old file is still there: %v", err)
	}
	if got, want := read(t, root, list), "# ours\nkind: Kustomization\nresources:\n  - generated # mine\n  - repo-vars.yaml\n"; got != want {
		t.Errorf("the settings list:\n%s\nwant:\n%s", got, want)
	}
	if p := sync(t, root); len(p.Changes) > 0 {
		t.Errorf("a second sync changes %v", changes(p))
	}
	write(t, root, list, "kind: Kustomization\nresources:\n  - generated\n  - observability-vars.yaml\n")
	sync(t, root)
	if got, want := read(t, root, list), "kind: Kustomization\nresources:\n  - generated\n"; got != want {
		t.Errorf("both listed gives:\n%s", got)
	}
	write(t, root, list, "kind: Kustomization\nresources:\n  - repo-vars.yaml\n")
	sync(t, root)
	if got, want := read(t, root, list), "kind: Kustomization\nresources:\n  - repo-vars.yaml\n  - generated\n"; got != want {
		t.Errorf("neither listed gives:\n%s", got)
	}
}
