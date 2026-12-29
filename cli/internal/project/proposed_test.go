// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/tool"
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
	sops := filepath.Join(root, SOPSFile)
	want := tree(t, root)
	edited, rules := want[settings]+"# saved meanwhile\n", want[sops]+"# rendered meanwhile\n"
	_, err := AddCluster(context.Background(), envOf(t, root), newCluster("ci", bucketA), noVerifier{}, func(env tool.Env) (Entailed, error) {
		if err := errors.Join(os.WriteFile(settings, []byte(edited), 0o644), os.WriteFile(sops, []byte(rules), 0o644)); err != nil {
			return nil, err
		}
		return entailsNothing(env)
	})
	if refusal := "autark8s.yaml changed while this ran, and is kept as it is now: run this again"; err == nil || err.Error() != refusal {
		t.Errorf("got %v, want %s", err, refusal)
	}
	want[settings], want[sops] = edited, rules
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

func TestTheProposedTreeHoldsTheProjectAndTheNewFilesAndWritesNothingThroughALink(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	link := func(target, path string) {
		t.Helper()
		if err := os.Symlink(target, path); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, File), "old\n")
	write(filepath.Join(root, ".git", "HEAD"), "ref\n")
	write(filepath.Join(root, "tofu", ".terraform", "provider"), "big\n")
	write(filepath.Join(root, "shared", "one"), "shared\n")
	write(filepath.Join(outside, "base"), "base\n")
	link(filepath.Join(root, "shared"), filepath.Join(root, "linked"))
	link(outside, filepath.Join(root, "kubernetes"))

	dir, err := proposedTree(root, []file{
		{filepath.Join(root, File), []byte("new\n")},
		{filepath.Join(root, "kubernetes", "ci", "entry"), []byte("entry\n")},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	read := func(rel string) string {
		raw, err := os.ReadFile(filepath.Join(dir, rel))
		if err != nil {
			return "absent"
		}
		return string(raw)
	}
	for rel, want := range map[string]string{
		File: "new\n", "kubernetes/ci/entry": "entry\n", "kubernetes/base": "base\n", "linked/one": "shared\n",
		".git/HEAD": "absent", "tofu/.terraform/provider": "absent",
	} {
		if got := read(rel); got != want {
			t.Errorf("%s: %q, want %q", rel, got, want)
		}
	}
	if target, err := os.Readlink(filepath.Join(dir, "linked")); err != nil || target != filepath.Join(dir, "shared") {
		t.Errorf("a link into the project leads to %q: %v", target, err)
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 1 {
		t.Errorf("the folder outside the project changed: %v, %v", entries, err)
	}
	if raw, err := os.ReadFile(filepath.Join(root, File)); err != nil || string(raw) != "old\n" {
		t.Errorf("the project changed: %q, %v", raw, err)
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
