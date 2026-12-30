// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"context"
	"maps"
	"path/filepath"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

// A vSwitch file that has no part in the new cluster stops it before an artifact is verified, so before any secret.
func TestAddClusterRefusesAWrongVSwitchFileBeforeItVerifiesTheModules(t *testing.T) {
	root := clusterProject(t)
	if err := writeNew(filepath.Join(root, "topology/vswitches/old.yaml"), []byte("name: other\nclusters: {}\n")); err != nil {
		t.Fatal(err)
	}
	before := tree(t, root)
	c := newCluster("ci", bucketA)
	c.Tofu.Modules = release.ModuleArtifact + "?tag=v0.1.0"
	_, err := AddCluster(context.Background(), tooltest.Env(t, root), c, noVerifier{}, entailsNothing)
	if want := "topology/vswitches/old.yaml: name is other, but the file is old.yaml: correct the one that is wrong"; err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
	if !maps.Equal(before, tree(t, root)) {
		t.Error("the project changed")
	}
}

func TestAddLGTMRefusesAWrongNameInAnyClusterBeforeItsFirstWrite(t *testing.T) {
	root := clusterWithLayers(t, editedKustomization)
	if err := writeNew(filepath.Join(root, "kubernetes", "a", "apps", "kustomization.yaml"), []byte("apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources: []\n")); err != nil {
		t.Fatal(err)
	}
	statesIngest(t, root, Ingest{Cluster: "a"})
	if err := writeNew(filepath.Join(root, "topology/clusters/old.yaml"), []byte("name: other\n")); err != nil {
		t.Fatal(err)
	}
	before := tree(t, root)
	_, err := AddComponent(root, "a", "app:lgtm")
	if want := "topology/clusters/old.yaml: name is other, but the file is old.yaml: correct the one that is wrong"; err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
	if !maps.Equal(before, tree(t, root)) {
		t.Error("the project changed")
	}
}
