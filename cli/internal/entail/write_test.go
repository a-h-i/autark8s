// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package entail

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

const classesOfT = "kubernetes/t/controllers/generated/storage-classes.yaml"

// tree is every file of the project, with its text.
func tree(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		raw, err := os.ReadFile(path)
		files[path] = string(raw)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestAKustomizationThatCannotTakeItsEntryIsRefusedWithThePlan(t *testing.T) {
	for file, text := range map[string]string{
		ownFile:                                  "kind: Kustomization\nresources: bad\n",
		appsFile:                                 "kind: Kustomization\ncomponents: bad\n",
		"kubernetes/settings/kustomization.yaml": "kind: Kustomization\nresources: bad\n",
	} {
		root := rootsProject(t)
		withRoots(t, root, "trust/root.pem")
		write(t, root, file, text)
		if _, err := forCluster(root, "t", nil); err == nil || !strings.Contains(err.Error(), file) {
			t.Errorf("%s: got %v", file, err)
		}
	}
}

func TestAPlanWritesNothingOverAFileThatChangedSinceItWasRead(t *testing.T) {
	for name, meanwhile := range map[string]func(t *testing.T, root string){
		"a generated file to change":        func(t *testing.T, root string) { write(t, root, classesOfT, "mine\n") },
		"a generated file that is current":  func(t *testing.T, root string) { write(t, root, "kubernetes/t/lb-pools.yaml", "mine\n") },
		"a kustomization to add entries to": func(t *testing.T, root string) { write(t, root, appsFile, "kind: Kustomization\nresources: [mine]\n") },
		"a file to create": func(t *testing.T, root string) {
			write(t, root, "kubernetes/t/controllers/generated/trust-roots.yaml", "mine\n")
		},
		"a file that went": func(t *testing.T, root string) {
			if err := os.Remove(filepath.Join(root, classesOfT)); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := newProject(t, "w1: { host: h1, storage_pool: vms, data_disks: { data: {} } }")
			write(t, root, appsFile, "kind: Kustomization\nresources: []\n")
			sync(t, root)
			setNodes(t, root, "w1: { host: h1, storage_pool: fast, data_disks: { data: {} } }")
			withRoots(t, root, "trust/root.pem")
			p, err := forCluster(root, "t", nil)
			if err != nil {
				t.Fatal(err)
			}
			meanwhile(t, root)
			before := tree(t, root)
			if err := p.Write(context.Background(), tool.Env{}); err == nil {
				t.Error("wrote over what changed since")
			}
			if !maps.Equal(before, tree(t, root)) {
				t.Error("a refused plan wrote a file")
			}
		})
	}
}

func TestOverwriteWritesAPlanAsItWasMadeOverWhatChangedSince(t *testing.T) {
	const created = "kubernetes/t/controllers/generated/trust-roots.yaml"
	setUp := func(t *testing.T) (string, Plan) {
		root := newProject(t, "w1: { host: h1, storage_pool: vms, data_disks: { data: {} } }")
		write(t, root, appsFile, "kind: Kustomization\nresources: []\n")
		sync(t, root)
		setNodes(t, root, "w1: { host: h1, storage_pool: fast, data_disks: { data: {} } }")
		withRoots(t, root, "trust/root.pem")
		p, err := forCluster(root, "t", nil)
		if err != nil {
			t.Fatal(err)
		}
		return root, p
	}
	root, p := setUp(t)
	if _, err := p.Overwrite(t.Context(), tool.Env{}); err != nil {
		t.Fatal(err)
	}
	planned := tree(t, root)[filepath.Join(root, classesOfT)]
	for name, meanwhile := range map[string]func(t *testing.T, root string){
		"a file to change that was edited": func(t *testing.T, root string) { write(t, root, classesOfT, "mine\n") },
		"a file to change that went": func(t *testing.T, root string) {
			if err := os.Remove(filepath.Join(root, classesOfT)); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			root, p := setUp(t)
			meanwhile(t, root)
			if _, err := p.Overwrite(t.Context(), tool.Env{}); err != nil {
				t.Fatal(err)
			}
			if got := tree(t, root)[filepath.Join(root, classesOfT)]; got != planned || !strings.Contains(got, "name: nvme") {
				t.Errorf("got %s, want %s", got, planned)
			}
		})
	}
	t.Run("a file to remove that went", func(t *testing.T) {
		root, p := setUp(t)
		if _, err := p.Overwrite(t.Context(), tool.Env{}); err != nil {
			t.Fatal(err)
		}
		withRoots(t, root)
		p, err := forCluster(root, "t", nil)
		if err != nil {
			t.Fatal(err)
		}
		gone := Change{Path: created, Action: Remove}
		if !slices.Contains(p.Changes, gone) {
			t.Fatalf("the plan does not remove %s: %v", created, p.Changes)
		}
		if err := os.Remove(filepath.Join(root, created)); err != nil {
			t.Fatal(err)
		}
		if made, err := p.Overwrite(t.Context(), tool.Env{}); err != nil || !slices.Equal(made, p.Changes) {
			t.Errorf("made %v, %v, want %v", made, err, p.Changes)
		}
	})
	t.Run("a file to create that is there", func(t *testing.T) {
		root, p := setUp(t)
		write(t, root, created, "mine\n")
		before := tree(t, root)
		if _, err := p.Overwrite(t.Context(), tool.Env{}); !errors.Is(err, project.ErrExists) || !strings.Contains(err.Error(), created) {
			t.Errorf("got %v", err)
		}
		if !maps.Equal(before, tree(t, root)) {
			t.Error("a refused plan wrote a file")
		}
	})
}

func TestTwoFilesToChangeThatAreOneRefuseThePlan(t *testing.T) {
	root := rootsProject(t)
	if err := os.Remove(filepath.Join(root, appsFile)); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../controllers/kustomization.yaml", filepath.Join(root, appsFile)); err != nil {
		t.Fatal(err)
	}
	withRoots(t, root, "trust/root.pem")
	p, err := forCluster(root, "t", nil)
	if err != nil {
		t.Fatal(err)
	}
	before := tree(t, root)
	if err := p.Write(context.Background(), tool.Env{}); err == nil || !strings.Contains(err.Error(), appsFile) || !strings.Contains(err.Error(), ownFile) {
		t.Errorf("got %v, want a refusal that names both files", err)
	}
	if _, err := p.Overwrite(t.Context(), tool.Env{}); err == nil || !strings.Contains(err.Error(), appsFile) || !strings.Contains(err.Error(), ownFile) {
		t.Errorf("overwriting: got %v, want a refusal that names both files", err)
	}
	if !maps.Equal(before, tree(t, root)) {
		t.Error("a refused plan wrote a file")
	}
}

func TestTheReferenceProjectsFilesAreNotRewrittenForTheirForm(t *testing.T) {
	const root = "../../../examples/reference"
	clusters, err := topology.Clusters(root)
	if err != nil || len(clusters) == 0 {
		t.Fatalf("clusters %v, %v", clusters, err)
	}
	for _, cluster := range clusters {
		p, err := forCluster(root, cluster, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range p.Changes {
			if c.Action != Update {
				continue
			}
			text, err := p.text(c.Path)
			if err != nil {
				t.Fatal(err)
			}
			if is := documents[any](t, string(text)); reflect.DeepEqual(documents[any](t, read(t, root, c.Path)), is) {
				t.Errorf("%s: %s says the same in another form:\n%s", cluster, c.Path, text)
			}
		}
	}
}
