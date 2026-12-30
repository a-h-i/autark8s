// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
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

// editingVerifier saves the project file as a person would while the command runs, after it has read it.
type editingVerifier struct{ path, text string }

func (v editingVerifier) Artifact(string, string) (string, error) {
	return "sha256:" + strings.Repeat("ab", 32), os.WriteFile(v.path, []byte(v.text), 0o644)
}

func TestAddClusterDoesNotReplaceSettingsItDidNotPlanFrom(t *testing.T) {
	root := clusterProject(t)
	settings := filepath.Join(root, File)
	want := tree(t, root)
	edited := want[settings] + "# saved meanwhile\n"
	c := newCluster("ci", bucketA)
	c.Kubernetes.Digest = ""
	_, err := AddCluster(context.Background(), tooltest.Env(t, root), c, editingVerifier{settings, edited}, entailsNothing)
	if refusal := "autark8s.yaml changed while this ran, and is kept as it is now: run this again"; err == nil || err.Error() != refusal {
		t.Errorf("got %v, want %s", err, refusal)
	}
	want[settings] = edited
	if got := tree(t, root); !maps.Equal(want, got) {
		t.Errorf("the project is not the one before plus the edit: %d entries, want %d", len(got), len(want))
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
