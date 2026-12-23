// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// projectWithForgejo adds app:forgejo to cluster a and returns the project and what was added.
func projectWithForgejo(t *testing.T) (string, Added) {
	t.Helper()
	root := clusterWithLayers(t, editedKustomization)
	for _, layer := range []string{"configs", "apps"} {
		if err := writeNew(filepath.Join(root, "kubernetes", "a", layer, "kustomization.yaml"), []byte("apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources: []\n")); err != nil {
			t.Fatal(err)
		}
	}
	entry := "apiVersion: kustomize.toolkit.fluxcd.io/v1\nkind: Kustomization\nmetadata:\n  name: autark8s\nspec:\n  path: ./kubernetes/autark8s/cluster\n"
	if err := writeNew(filepath.Join(root, "kubernetes", "a", "a.autark8s.yaml"), []byte(entry)); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"infra:envoy-gateway", "infra:cloudnative-pg", "infra:image-automation"} {
		if _, err := AddComponent(root, "a", name); err != nil {
			t.Fatal(err)
		}
	}
	added, err := AddComponent(root, "a", "app:forgejo")
	if err != nil {
		t.Fatal(err)
	}
	return root, added
}

func TestAddingForgejoWritesItsDatabaseInTheProject(t *testing.T) {
	root, added := projectWithForgejo(t)
	folder := filepath.Join(root, "kubernetes", "a", "apps", "forgejo", "db-postgres")
	var got []string
	for _, path := range added.Created {
		if rel, err := filepath.Rel(folder, path); err == nil && !strings.HasPrefix(rel, "..") {
			got = append(got, filepath.ToSlash(rel))
		}
	}
	want := []string{"cluster.yaml", "kustomization.yaml", "networkpolicy.yaml", "objectstore.yaml", "scheduledbackup.yaml"}
	if !slices.Equal(got, want) {
		t.Errorf("the database's files: %v, want %v", got, want)
	}
	var secrets, changes []string
	for _, s := range added.Secrets {
		secrets = append(secrets, s.File)
	}
	for _, c := range added.Changes {
		changes = append(changes, c.File)
	}
	if want := "kubernetes/a/apps/forgejo/db-postgres/db-postgres-backup.sops.yaml"; !slices.Contains(secrets, want) {
		t.Errorf("no secret at %s in %v", want, secrets)
	}
	for _, name := range []string{"objectstore.yaml", "networkpolicy.yaml"} {
		if want := "kubernetes/a/apps/forgejo/db-postgres/" + name; !slices.Contains(changes, want) {
			t.Errorf("no change in %s among %v", want, changes)
		}
	}
}

func TestForgejosDatabaseRendersFromTheProjectsFilesOverThePlatformsApp(t *testing.T) {
	if _, err := exec.LookPath("kustomize"); err != nil {
		t.Skip("kustomize is not installed")
	}
	root, added := projectWithForgejo(t)
	if err := os.CopyFS(filepath.Join(root, "kubernetes", "autark8s"), os.DirFS("../../../kubernetes")); err != nil {
		t.Fatal(err)
	}
	// Stand-ins for the files a person adds, holding no values.
	for _, s := range added.Secrets {
		namespace, name, _ := strings.Cut(s.Name, "/")
		secret := "apiVersion: v1\nkind: Secret\nmetadata:\n  name: " + name + "\n  namespace: " + namespace + "\n"
		if err := writeNew(filepath.Join(root, filepath.FromSlash(s.File)), []byte(secret)); err != nil {
			t.Fatal(err)
		}
	}
	out, err := exec.Command("kustomize", "build", filepath.Join(root, "kubernetes", "a", "apps")).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, want := range []string{
		"kind: Cluster\n", "imageName: ghcr.io/cloudnative-pg/postgresql:",
		"kind: ScheduledBackup\n", "destinationPath: s3://forgejo-db/", "endpointURL: https://s3.region-1.example.com",
		"name: db-postgres-ingress\n", "name: db-postgres-egress-to-object-storage\n", "name: db-postgres-backup\n",
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("no %q in the build", want)
		}
	}
}
