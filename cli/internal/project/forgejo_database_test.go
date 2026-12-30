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

	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// projectWithForgejo adds app:forgejo to cluster a and returns the project and what was added.
func projectWithForgejo(t *testing.T) (string, addition) {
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
		if _, err := addComponent(root, "a", name); err != nil {
			t.Fatal(err)
		}
	}
	added, err := addComponent(root, "a", "app:forgejo")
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

// builtForgejo is what kustomize builds of cluster a's apps once app:forgejo is added.
func builtForgejo(t *testing.T) []byte {
	t.Helper()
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
	return out
}

func TestForgejosDatabaseRendersFromTheProjectsFilesOverThePlatformsApp(t *testing.T) {
	out := string(builtForgejo(t))
	for _, want := range []string{
		"kind: Cluster\n", "imageName: ghcr.io/cloudnative-pg/postgresql:",
		"kind: ScheduledBackup\n", "destinationPath: s3://forgejo-db/", "endpointURL: https://s3.region-1.example.com",
		"name: db-postgres-ingress\n", "name: db-postgres-egress-to-object-storage\n", "name: db-postgres-backup\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in the build", want)
		}
	}
}

func TestForgejosDatabaseHasTheNamesThePlatformsForgejoAsksFor(t *testing.T) {
	built, err := yamledit.Decode(builtForgejo(t))
	if err != nil {
		t.Fatal(err)
	}
	type names struct{ kind, name string }
	docs := map[names]*yaml.Node{}
	for _, doc := range built {
		root := doc.Content[0]
		docs[names{yamledit.Scalar(root, "kind"), at(root, "metadata", "name")}] = root
	}
	release := docs[names{"HelmRelease", "forgejo"}]
	database := []string{"spec", "values", "gitea", "config", "database"}
	host, _, _ := strings.Cut(at(release, append(database, "HOST")...), ":")
	name, primary := strings.CutSuffix(host, "-rw")
	cluster := docs[names{"Cluster", name}]
	if !primary || cluster == nil {
		t.Fatalf("Forgejo connects to %q, which is no Cluster's read-write Service", host)
	}
	store := at(first(cluster, "spec", "plugins"), "parameters", "barmanObjectName")
	if docs[names{"ObjectStore", store}] == nil {
		t.Errorf("the database archives to the ObjectStore %q, which the project lacks", store)
	}
	for what, c := range map[string]struct{ got, want string }{
		"the database":                    {at(cluster, "spec", "bootstrap", "initdb", "database"), at(release, append(database, "NAME")...)},
		"its owner":                       {at(cluster, "spec", "bootstrap", "initdb", "owner"), at(release, append(database, "USER")...)},
		"the operator's Secret":           {name + "-app", at(first(release, "spec", "values", "gitea", "additionalConfigFromEnvs"), "valueFrom", "secretKeyRef", "name")},
		"what the backup backs up":        {at(docs[names{"ScheduledBackup", name}], "spec", "cluster", "name"), name},
		"the pods Forgejo may reach":      {at(first(first(docs[names{"NetworkPolicy", "forgejo-to-db-postgres"}], "spec", "egress"), "to"), "podSelector", "matchLabels", "cnpg.io/cluster"), name},
		"the pods that let Forgejo in":    {at(docs[names{"NetworkPolicy", "db-postgres-ingress"}], "spec", "podSelector", "matchLabels", "cnpg.io/cluster"), name},
		"the instances that get in":       {at(first(first(docs[names{"NetworkPolicy", "db-postgres-between-instances"}], "spec", "ingress"), "from"), "podSelector", "matchLabels", "cnpg.io/cluster"), name},
		"the instances they may reach":    {at(first(first(docs[names{"NetworkPolicy", "db-postgres-between-instances"}], "spec", "egress"), "to"), "podSelector", "matchLabels", "cnpg.io/cluster"), name},
		"the instances that connect":      {at(docs[names{"NetworkPolicy", "db-postgres-between-instances"}], "spec", "podSelector", "matchLabels", "cnpg.io/cluster"), name},
		"the pods that reach the storage": {at(docs[names{"CiliumNetworkPolicy", "db-postgres-egress-to-object-storage"}], "spec", "endpointSelector", "matchLabels", "cnpg.io/cluster"), name},
	} {
		if c.got == "" || c.got != c.want {
			t.Errorf("%s: %q, want %q", what, c.got, c.want)
		}
	}
}

func TestForgejoOpensAccountsOnlyThroughAnExternalSignIn(t *testing.T) {
	built, err := yamledit.Decode(builtForgejo(t))
	if err != nil {
		t.Fatal(err)
	}
	var service *yaml.Node
	for _, doc := range built {
		root := doc.Content[0]
		if yamledit.Scalar(root, "kind") == "HelmRelease" && at(root, "metadata", "name") == "forgejo" {
			service = root
			for _, key := range []string{"spec", "values", "gitea", "config", "service"} {
				service = yamledit.Get(service, key)
			}
		}
	}
	set := func(key string) bool { return yamledit.Scalar(service, key) == "true" }
	disabled, internal, external := set("DISABLE_REGISTRATION"), set("ALLOW_ONLY_INTERNAL_REGISTRATION"), set("ALLOW_ONLY_EXTERNAL_REGISTRATION")
	if !disabled && !external {
		t.Error("anyone who reaches Forgejo can register at its own form")
	}
	if disabled || internal {
		t.Error("the first sign-in through an OpenID Connect provider cannot create the person's account")
	}
}

// at is the text at the path of keys, or "" when there is none.
func at(node *yaml.Node, path ...string) string {
	last := len(path) - 1
	for _, key := range path[:last] {
		node = yamledit.Get(node, key)
	}
	return yamledit.Scalar(node, path[last])
}

// first is the first item of the list at the path of keys, or nil when there is none.
func first(node *yaml.Node, path ...string) *yaml.Node {
	for _, key := range path {
		node = yamledit.Get(node, key)
	}
	if node == nil || len(node.Content) == 0 {
		return nil
	}
	return node.Content[0]
}
