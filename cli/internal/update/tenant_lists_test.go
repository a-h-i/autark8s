// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/update"
)

const (
	listsFolder  = "kubernetes/observability/apps/lgtm/"
	listsOwn     = listsFolder + "kustomization.yaml"
	listsGrafana = listsFolder + "grafana-patch.yaml"
)

// listsProject is a project of three clusters that send to the first, whose LGTM is as v0.2 wrote it.
func listsProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.CopyFS(filepath.Join(root, listsFolder), os.DirFS("../../../tests/scripts/fixtures/lgtm-v0.2/observability")); err != nil {
		t.Fatal(err)
	}
	put := func(file, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, file)), 0o755); err != nil {
			t.Fatal(err)
		}
		write(t, root, file, text)
	}
	put("autark8s.yaml", "observability: { ingest: { cluster: observability } }\n")
	for _, c := range []string{"observability", "obs", "ci"} {
		put("topology/clusters/"+c+".yaml", "name: "+c+"\ntelemetry: { signals: [metrics] }\n")
		put("kubernetes/"+c+"/"+c+".autark8s.yaml", "")
	}
	return root
}

// movesLists runs the step, and returns what it says and what it stops on.
func movesLists(t *testing.T, root string) (string, []update.Unsettled) {
	t.Helper()
	var out bytes.Buffer
	_, err := (update.TenantLists{}).Apply(update.Env{Root: root, Out: &out})
	var stop *update.Stop
	if err != nil && !errors.As(err, &stop) {
		t.Fatal(err)
	}
	if stop == nil {
		return out.String(), nil
	}
	return out.String(), stop.Files
}

func edited(t *testing.T, root, file, old, text string) {
	t.Helper()
	was := read(t, root, file)
	if strings.Count(was, old) != 1 {
		t.Fatalf("%s has %q %d times", file, old, strings.Count(was, old))
	}
	write(t, root, file, strings.Replace(was, old, text, 1))
}

func filesOf(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(root, func(file string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := os.ReadFile(file)
		files[strings.TrimPrefix(file, root)] = string(raw)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestTheListsStarterFilesLeaveNothingBehind(t *testing.T) {
	t.Parallel()
	root := listsProject(t)
	if out, stops := movesLists(t, root); out != "" || stops != nil {
		t.Fatalf("says %q, stops on %v", out, stops)
	}
	for _, gone := range []string{listsGrafana, listsFolder + "alertmanager"} {
		if _, err := os.Stat(filepath.Join(root, gone)); !os.IsNotExist(err) {
			t.Errorf("%s is still there: %v", gone, err)
		}
	}
	own := read(t, root, listsOwn)
	for _, gone := range []string{"grafana-patch", "generatorOptions", "configMapGenerator", "each tenant's Alertmanager config"} {
		if strings.Contains(own, gone) {
			t.Errorf("the kustomization still has %q:\n%s", gone, own)
		}
	}
	moved := filesOf(t, root)
	if out, stops := movesLists(t, root); out != "" || stops != nil {
		t.Errorf("again: says %q, stops on %v", out, stops)
	}
	for file, text := range filesOf(t, root) {
		if moved[file] != text {
			t.Errorf("again: changes %s", file)
		}
	}
}

func TestTheUpdateStopsBeforeItLosesWhatAPersonWrote(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		change func(t *testing.T, root string)
		file   string
		says   string
	}{
		"a comment in the generator": {
			func(t *testing.T, root string) {
				edited(t, root, listsOwn, "- alertmanager/ci.yaml", "- alertmanager/ci.yaml # the build farm")
			}, listsOwn, "the build farm",
		},
		"a comment on Grafana's list": {
			func(t *testing.T, root string) {
				edited(t, root, listsGrafana, "ci|obs|observability", "ci|obs|observability # in this order")
			}, listsGrafana, "in this order",
		},
		"an option of the generator": {
			func(t *testing.T, root string) {
				edited(t, root, listsOwn, "    options:\n", "    options:\n      immutable: true\n")
			}, listsOwn, "immutable",
		},
		"another key of the generator": {
			func(t *testing.T, root string) {
				edited(t, root, listsOwn, "    files:\n", "    literals: [a=b]\n    files:\n")
			}, listsOwn, "literals",
		},
		"a config that is not there": {
			func(t *testing.T, root string) {
				if err := os.Remove(filepath.Join(root, listsFolder, "alertmanager/ci.yaml")); err != nil {
					t.Fatal(err)
				}
			}, listsOwn, "alertmanager/ci.yaml",
		},
		"a config no list names": {
			func(t *testing.T, root string) {
				write(t, root, listsFolder+"alertmanager/draft.yaml", "route: { receiver: a }\n")
			}, listsFolder + "alertmanager/draft.yaml", "no list names",
		},
		"a Slack file no list names": {
			func(t *testing.T, root string) {
				edited(t, root, listsOwn, "  - alertmanager-slack.sops.yaml\n", "")
			}, listsOwn, "alertmanager-slack.sops.yaml",
		},
		"a patch written in place": {
			func(t *testing.T, root string) {
				edited(t, root, listsOwn, "  - path: tempo-patch.yaml\n", "  - path: tempo-patch.yaml\n  - target: { kind: HelmRelease, name: grafana }\n    patch: |\n      - { op: replace, path: /spec/values/env/OBSERVABILITY_CLUSTER_TENANTS, value: ci }\n")
			}, listsOwn, "OBSERVABILITY_CLUSTER_TENANTS",
		},
		"a patch of operations": {
			func(t *testing.T, root string) {
				write(t, root, listsGrafana, "- { op: replace, path: /spec/values/env/OBSERVABILITY_CLUSTER_TENANTS, value: ci }\n")
			}, listsGrafana, "OBSERVABILITY_CLUSTER_TENANTS",
		},
		"another key of a list of data sources": {
			func(t *testing.T, root string) {
				edited(t, root, listsGrafana, "      mimir-rules.yaml:\n", "      mimir-rules.yaml:\n        deleteDatasources: [{ name: Old, orgId: 1 }]\n")
			}, listsGrafana, "deleteDatasources",
		},
		"an anchor in a list": {
			func(t *testing.T, root string) {
				edited(t, root, listsGrafana, "ci|obs|observability", "&all ci|obs|observability")
			}, listsGrafana, "&all",
		},
		"an anchor on a mapping the lists leave empty": {
			func(t *testing.T, root string) {
				edited(t, root, listsGrafana, "    env:\n", "    env: &shared\n")
				edited(t, root, listsGrafana, "    datasources:\n      # One", "    extra: *shared\n    datasources:\n      # One")
			}, listsGrafana, "&shared",
		},
		"a comment on the entry of a patch that goes": {
			func(t *testing.T, root string) {
				edited(t, root, listsOwn, "  - path: grafana-patch.yaml\n", "  # Managed by operations.\n  - path: grafana-patch.yaml\n")
			}, listsOwn, "Managed by operations",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := listsProject(t)
			c.change(t, root)
			before := filesOf(t, root)
			_, stops := movesLists(t, root)
			if len(stops) != 1 || stops[0].File != c.file || !strings.Contains(stops[0].Why, c.says) {
				t.Errorf("stops on %+v; want %s for %q", stops, c.file, c.says)
			}
			after := filesOf(t, root)
			for file, text := range before {
				if after[file] != text {
					t.Errorf("changed %s", file)
				}
			}
			if len(after) != len(before) {
				t.Errorf("%d files became %d", len(before), len(after))
			}
		})
	}
}

func TestAPatchThatAlsoAnnotatesStays(t *testing.T) {
	t.Parallel()
	root := listsProject(t)
	edited(t, root, listsGrafana, "  namespace: lgtm\n", "  namespace: lgtm\n  annotations: { example.org/owner: ops }\n")
	if _, stops := movesLists(t, root); stops != nil {
		t.Fatalf("stops on %v", stops)
	}
	if left := read(t, root, listsGrafana); !strings.Contains(left, "example.org/owner: ops") {
		t.Errorf("the annotation is gone:\n%s", left)
	}
	if own := read(t, root, listsOwn); !strings.Contains(own, "path: grafana-patch.yaml") {
		t.Errorf("the patch is no longer listed:\n%s", own)
	}
}

func TestListsInAPatchOfAnotherNameMoveToo(t *testing.T) {
	t.Parallel()
	root := listsProject(t)
	if err := os.Rename(filepath.Join(root, listsGrafana), filepath.Join(root, listsFolder, "ours.yaml")); err != nil {
		t.Fatal(err)
	}
	edited(t, root, listsOwn, "path: grafana-patch.yaml", "path: ours.yaml")
	edited(t, root, listsFolder+"ours.yaml", "    env:\n", "    replicas: 1 # mine\n    env:\n      OURS: x\n")
	if _, stops := movesLists(t, root); stops != nil {
		t.Fatalf("stops on %v", stops)
	}
	got := read(t, root, listsFolder+"ours.yaml")
	if want := "apiVersion: helm.toolkit.fluxcd.io/v2\nkind: HelmRelease\nmetadata:\n  name: grafana\n  namespace: lgtm\nspec:\n  values:\n    replicas: 1 # mine\n    env:\n      OURS: x\n"; got != want {
		t.Errorf("the patch is\n%s\nwant\n%s", got, want)
	}
}

func TestAnIngestThatIsNoClusterOfTheProjectKeepsItsFiles(t *testing.T) {
	t.Parallel()
	root := listsProject(t)
	write(t, root, "autark8s.yaml", "observability: { ingest: { url: https://x.example.com } }\n")
	before := filesOf(t, root)
	if out, stops := movesLists(t, root); out != "" || stops != nil {
		t.Errorf("says %q, stops on %v", out, stops)
	}
	for file, text := range filesOf(t, root) {
		if before[file] != text {
			t.Errorf("changed %s", file)
		}
	}
}
