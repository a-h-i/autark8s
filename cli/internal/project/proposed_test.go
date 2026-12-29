// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/kustomization"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/trustroots"
)

func TestTheProposedSettingsAreJudgedByWhatTheyAdd(t *testing.T) {
	const misspelt = "observabilty: {}\n"
	recipient := "age1" + strings.Repeat("q", 58)
	uppercase := &S3State{Bucket: "bucket-a", Endpoint: "HTTPS://s3.example.com", Region: "region-1"}

	got, err := proposedSettings([]byte(misspelt), "ci", recipient, bucketA)
	want := misspelt + "clusters:\n  ci:\n    age_key: " + recipient + "\nstate:\n  default:\n    s3:\n      bucket: bucket-a\n      endpoint: https://s3.example.com\n      region: region-1\n"
	if err != nil || string(got) != want {
		t.Errorf("got %v:\n%s\nwant:\n%s", err, got, want)
	}

	_, err = proposedSettings([]byte(misspelt), "ci", recipient, uppercase)
	if refusal := "autark8s.yaml:\n  - at '/state/default/s3/endpoint': failed pattern validation\nnothing was written"; err == nil || err.Error() != refusal {
		t.Errorf("got %v, want %s", err, refusal)
	}

	stated := "state:\n  default:\n    s3:\n      bucket: bucket-a\n      endpoint: HTTPS://s3.example.com\n      region: region-1\n"
	got, err = proposedSettings([]byte(stated), "ci", recipient, nil)
	if want := stated + "clusters:\n  ci:\n    age_key: " + recipient + "\n"; err != nil || string(got) != want {
		t.Errorf("got %v:\n%s\nwant:\n%s", err, got, want)
	}
}

func TestAddClusterRefusesAFileThatWouldFailItsSchemaBeforeItMakesASecret(t *testing.T) {
	long := strings.Repeat("a", 64)
	for name, c := range map[string]struct {
		cluster NewCluster
		want    string
	}{
		"an API host name with a part too long": {newCluster(long, bucketA),
			"topology/clusters/" + long + ".yaml:\n  - at '/api_hostname': invalid hostname format\nnothing was written"},
		"a state endpoint the settings refuse": {newCluster("ci", &S3State{Bucket: "bucket-a", Endpoint: "HTTPS://s3.example.com", Region: "region-1"}),
			"autark8s.yaml:\n  - at '/state/default/s3/endpoint': failed pattern validation\nnothing was written"},
	} {
		t.Run(name, func(t *testing.T) {
			root := clusterProject(t)
			t.Setenv("PATH", "")
			before := tree(t, root)
			_, err := addCluster(t, root, c.cluster)
			if err == nil || err.Error() != c.want {
				t.Errorf("got %v, want %s", err, c.want)
			}
			if !maps.Equal(before, tree(t, root)) {
				t.Error("the project changed")
			}
		})
	}
}

func TestAddClusterDoesNotReplaceSettingsItDidNotPlanFrom(t *testing.T) {
	root := clusterProject(t)
	settings := filepath.Join(root, File)
	want := tree(t, root)
	edited := want[settings] + "# saved meanwhile\n"
	_, err := AddCluster(context.Background(), envOf(t, root), newCluster("ci", bucketA), noVerifier{}, func(env tool.Env) (Entailed, error) {
		if err := os.WriteFile(settings, []byte(edited), 0o644); err != nil {
			return nil, err
		}
		return entailsNothing(env)
	})
	if refusal := "autark8s.yaml changed while this ran, and is kept as it is now: run this again"; err == nil || err.Error() != refusal {
		t.Errorf("got %v, want %s", err, refusal)
	}
	want[settings] = edited
	if got := tree(t, root); !maps.Equal(want, got) {
		t.Errorf("the project is not the one before plus the edit: %d entries, want %d", len(got), len(want))
	}
}

// A tool run in the copy would take its mise configuration for another, untrusted one.
func TestAPlanRunsItsToolsInTheProjectAndNamesItWhenItFails(t *testing.T) {
	root := clusterProject(t)
	_, err := AddCluster(context.Background(), envOf(t, root), newCluster("ci", bucketA), noVerifier{}, func(env tool.Env) (Entailed, error) {
		folder, err := env.Command(context.Background(), "pwd", "-P").Output()
		if want, _ := filepath.EvalSymlinks(root); err != nil || strings.TrimSpace(string(folder)) != want {
			t.Errorf("tools run in %q, %v, want %s", folder, err, want)
		}
		return nil, fmt.Errorf("%s: broken", filepath.Join(env.Root(), "kubernetes", "ci"))
	})
	if want := filepath.Join(root, "kubernetes", "ci") + ": broken"; err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
}

// place writes each file of files, by its path from root; a value starting with "-> " is a link to the rest.
func place(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		var err error
		if target, isLink := strings.CutPrefix(content, "-> "); isLink {
			err = os.Symlink(target, path)
		} else {
			err = os.WriteFile(path, []byte(content), 0o644)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestAPlanIsGivenNothingItDoesNotRead(t *testing.T) {
	root := t.TempDir()
	place(t, root, map[string]string{
		File:                               "old\n",
		".env":                             "synthetic\n",
		"age.key":                          "synthetic\n",
		"kubeconfig":                       "synthetic\n",
		".git/HEAD":                        "synthetic\n",
		"tofu/clusters/old/plan.tfplan":    "synthetic\n",
		"talos/old/talosconfig":            "synthetic\n",
		"ansible/inventory/group_vars/env": "synthetic\n",
		HostsSecrets:                       "hosts: synthetic\n",
		"topology/clusters/old.yaml":       "old\n",
		"kubernetes/settings/vars.yaml":    "vars\n",
	})
	var given []string
	_, err := planEntailed(envOf(t, root), []file{
		{filepath.Join(root, File), []byte("new\n")},
		{filepath.Join(root, "topology", "clusters", "ci.yaml"), []byte("ci\n")},
		{filepath.Join(root, "kubernetes", "ci", "controllers", "kustomization.yaml"), []byte("resources: []\n")},
		{filepath.Join(root, "tofu", "clusters", "ci", "main.tf"), []byte("tf\n")},
	}, func(env tool.Env) (Entailed, error) {
		return stubEntailed{}, filepath.WalkDir(env.Root(), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel, err := filepath.Rel(env.Root(), path)
			if d.Type()&fs.ModeSymlink != 0 {
				rel += " (link)"
			}
			given = append(given, rel)
			return err
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		HostsSecrets + " (link)",
		File,
		"kubernetes/ci/controllers/kustomization.yaml",
		"kubernetes/settings (link)",
		"tofu/clusters/ci/main.tf",
		"topology/clusters/ci.yaml",
		"topology/clusters/old.yaml (link)",
	}
	slices.Sort(want)
	slices.Sort(given)
	if !slices.Equal(given, want) {
		t.Errorf("the plan is given\n%s\nwant\n%s", strings.Join(given, "\n"), strings.Join(want, "\n"))
	}
}

func TestAPlanReadsTheProjectsInputsAndTheNewFilesAndWritesNothingThroughALink(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	const certificate = "-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n"
	const settings = "trust:\n  roots: [certs/root.pem, topology/ca.pem, certs/linked.pem, certs/out.pem]\ncertificates:\n  issuers:\n    own:\n      acme:\n        ca_roots: [certs/acme.pem]\n"
	place(t, outside, map[string]string{"settings/base": "base\n", "old/controllers/kustomization.yaml": "resources: [../../../shared/part]\n"})
	place(t, outside, map[string]string{"out.pem": certificate})
	place(t, root, map[string]string{
		"certs/out.pem":                  "-> " + filepath.Join(outside, "out.pem"),
		File:                             "old\n",
		"certs/root.pem":                 certificate,
		"certs/acme.pem":                 certificate,
		"certs/linked.pem":               "-> root.pem",
		"kubernetes":                     "-> " + outside,
		"topology/ca.pem":                certificate,
		"shared/part/kustomization.yaml": "resources: [../../autark8s/controllers/alloy]\n",
	})
	_, err := planEntailed(envOf(t, root), []file{
		{filepath.Join(root, File), []byte(settings)},
		{filepath.Join(root, "kubernetes", "ci", "entry"), []byte("entry\n")},
	}, func(env tool.Env) (Entailed, error) {
		for rel, want := range map[string]string{File: settings, "kubernetes/ci/entry": "entry\n", "kubernetes/settings/base": "base\n"} {
			if got, err := os.ReadFile(filepath.Join(env.Root(), rel)); err != nil || string(got) != want {
				t.Errorf("%s: %q, %v, want %q", rel, got, err, want)
			}
		}
		for _, p := range []string{"certs/root.pem", "topology/ca.pem", "certs/linked.pem", "certs/acme.pem"} {
			if _, err := trustroots.Inventory(env.Root(), []any{p}); err != nil {
				t.Errorf("%s is refused: %v", p, err)
			}
		}
		if _, err := trustroots.Inventory(env.Root(), []any{"certs/out.pem"}); err == nil || !strings.HasSuffix(err.Error(), "outside the project") {
			t.Errorf("a certificate outside the project: %v", err)
		}
		controllers := filepath.Join(env.Root(), "kubernetes", "old", "controllers")
		if there, err := kustomization.Reaches(controllers, "controllers/alloy"); err != nil || !there {
			t.Errorf("a kustomization outside kubernetes/ is not followed: %v, %v", there, err)
		}
		return entailsNothing(env)
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(outside, "ci")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a proposed file was written through the project's link: %v", err)
	}
	if raw, err := os.ReadFile(filepath.Join(root, File)); err != nil || string(raw) != "old\n" {
		t.Errorf("the project changed: %q, %v", raw, err)
	}
}

func TestAddClusterIsNotStoppedByWhatItsPlanDoesNotRead(t *testing.T) {
	root := clusterProject(t)
	locked := filepath.Join(root, "scratch", "locked")
	place(t, root, map[string]string{"scratch/locked": "synthetic\n"})
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", root)
	if _, err := addCluster(t, root, newCluster("ci", bucketA)); err != nil {
		t.Errorf("got %v", err)
	}
}

func TestCheckNewHostRefusesTheNamesAnsibleTakesForSomethingElse(t *testing.T) {
	for name, want := range map[string]string{
		"all":       "no host is named all: it is an Ansible group, and a play for it would run on every host",
		"hosts":     "no host is named hosts: it is an Ansible group, and a play for it would run on every host",
		"localhost": "no host is named localhost: it is Ansible's name for the workstation, whose own tasks would run on this host",
	} {
		err := Host{Name: name, Address: "192.0.2.1"}.CheckNewHost(t.TempDir())
		if err == nil || err.Error() != want {
			t.Errorf("%s: got %v, want %s", name, err, want)
		}
	}
}

func TestANewClustersNameIsOneThePlatformsFilesCanHold(t *testing.T) {
	refused := map[string]string{"autark8s": "no cluster is named autark8s: kubernetes/autark8s/ is where Flux lays the platform's files"}
	for _, name := range []string{"true", "false", "null", "yes", "no", "on", "off", "y", "n"} {
		refused[name] = "no cluster is named " + name + ": YAML can read it as true, false or null, and the platform's files need it to be text"
	}
	for name, want := range refused {
		if err := checkNewClusterName(name); err == nil || err.Error() != want {
			t.Errorf("%s: got %v, want %s", name, err, want)
		}
	}
	for _, name := range []string{"one", "nu"} {
		if err := checkNewClusterName(name); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	root := clusterProject(t)
	before := tree(t, root)
	_, err := addCluster(t, root, newCluster("on", bucketA))
	if err == nil || err.Error() != refused["on"] {
		t.Errorf("got %v, want %s", err, refused["on"])
	}
	if !maps.Equal(before, tree(t, root)) {
		t.Error("the project changed")
	}
}
