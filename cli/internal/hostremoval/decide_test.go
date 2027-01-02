// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hostremoval

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/tofu"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

func moveOf(cluster, name, to string) Choice { return Choice{VM{cluster, name}, to} }
func dropOf(cluster, name string) Choice     { return Choice{VM: VM{cluster, name}} }

// seenOfAtlas is atlas seen in a project of testdata's two clusters, whose hosts are atlas, borealis and castor. The project's folder is returned too.
func seenOfAtlas(t *testing.T, edits ...func(files map[string]string)) (Seen, string) {
	t.Helper()
	root := t.TempDir()
	text := func(name string) string {
		raw, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	files := map[string]string{"topology/clusters/ci.yaml": text("ci.yaml.txt"), "topology/clusters/obs.yaml": text("obs.yaml.txt")}
	hosts := []string{"atlas", "borealis", "castor"}
	for i, host := range hosts {
		address := fmt.Sprintf("203.0.113.%d", 11+i)
		files[topology.HostFile("", host)] = fmt.Sprintf(text("host.yaml.txt"), host, address, address, 65536, "vms: { on: a, encrypted: true }")
	}
	for _, edit := range edits {
		edit(files)
	}
	for rel, content := range files {
		path := filepath.Join(root, rel)
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(content), 0o644)); err != nil {
			t.Fatal(err)
		}
	}
	project := model.Open(root)
	host, err := project.Host("atlas")
	if err != nil {
		t.Fatal(err)
	}
	seen := Seen{Host: "atlas", Address: "203.0.113.11", Hosts: hosts, Project: project, host: host}
	for _, name := range []string{"ci", "obs"} {
		held, err := project.Cluster(name)
		if err != nil {
			t.Fatal(err)
		}
		placed, err := held.Placed()
		if err != nil {
			t.Fatal(err)
		}
		seen.Clusters = append(seen.Clusters, Cluster{Name: name, Topology: placed, held: held})
	}
	return seen, root
}

func TestAChoiceIsReadOnlyInItsWholeForm(t *testing.T) {
	t.Parallel()
	if got, err := ParseMove("ci/cp-1=borealis"); err != nil || got != moveOf("ci", "cp-1", "borealis") {
		t.Errorf("the move is %v, %v", got, err)
	}
	if got, err := ParseDestroy("ci/cp-1"); err != nil || got != dropOf("ci", "cp-1") {
		t.Errorf("the drop is %v, %v", got, err)
	}
	// A move whose host is lost would read as a drop.
	for _, text := range []string{"", "ci/cp-1", "ci/cp-1=", "cp-1=borealis", "/cp-1=borealis", "ci/=borealis", "ci/a/b=borealis"} {
		want := "--move " + text + ": write it as <cluster>/<vm>=<host>"
		if got, err := ParseMove(text); err == nil || err.Error() != want {
			t.Errorf("got %v, %v, want %s", got, err, want)
		}
	}
	for _, text := range []string{"", "cp-1", "/cp-1", "ci/", "ci/a/b", "ci/cp-1=borealis", "ci/cp-1="} {
		want := "--destroy " + text + ": write it as <cluster>/<vm>"
		if got, err := ParseDestroy(text); err == nil || err.Error() != want {
			t.Errorf("got %v, %v, want %s", got, err, want)
		}
	}
}

func TestTheVMsOfAHostAreThoseOfTheFilesAndOfTheStates(t *testing.T) {
	t.Parallel()
	seen, _ := seenOfAtlas(t)
	seen.Clusters[0].State.VMs = []string{"cp-1", "old"}
	want := []VM{{"ci", "cp-1"}, {"ci", "worker-1"}, {"ci", "old"}, {"obs", "worker-1"}}
	if got := seen.VMs(); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	seen.Answers = true
	if _, err := seen.Undecided(nil); err == nil || !strings.HasPrefix(err.Error(), "atlas answers at 203.0.113.11 and has VMs: ci/cp-1, ci/worker-1, ci/old, obs/worker-1\n") {
		t.Errorf("a host that answers and has VMs: %v", err)
	}
}

func TestAHostThatAnswersIsRemovedOnlyWithoutAVM(t *testing.T) {
	t.Parallel()
	const refusal = "atlas answers at 203.0.113.11 and has VMs: ci/cp-1\n"
	inFile := []topology.Node{{Name: "cp-1", Host: "atlas"}}
	for name, c := range map[string]struct {
		nodes   []topology.Node
		held    []string
		refused bool
	}{
		"one VM in the cluster's file": {nodes: inFile, refused: true},
		"one VM in the state":          {held: []string{"cp-1"}, refused: true},
		"no VM":                        {},
	} {
		seen := Seen{Host: "atlas", Address: "203.0.113.11", Answers: true, Hosts: []string{"atlas", "borealis"}, Clusters: []Cluster{{Name: "ci",
			Topology: topology.Cluster{Hosts: []string{"atlas", "borealis"}, Nodes: c.nodes}, State: tofu.HostState{VMs: c.held}}}}
		for _, choices := range [][]Choice{nil, {dropOf("ci", "cp-1")}} {
			left, err := seen.Undecided(choices)
			if c.refused && (err == nil || !strings.HasPrefix(err.Error(), refusal)) {
				t.Errorf("%s, with the choices %v: got %v, %v, want %s", name, choices, left, err, refusal)
			}
			if !c.refused && (err != nil || len(left) > 0) {
				t.Errorf("%s, with the choices %v: got %v, %v", name, choices, left, err)
			}
		}
	}
}

func TestEveryVMOfTheFilesNeedsAChoice(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		choices []Choice
		left    []VM
		want    string
	}{
		"two without": {[]Choice{moveOf("ci", "cp-1", "borealis")}, []VM{{"ci", "worker-1"}, {"obs", "worker-1"}}, "no decision for ci/worker-1, obs/worker-1"},
		"one without": {[]Choice{moveOf("ci", "cp-1", "borealis"), dropOf("ci", "worker-1")}, []VM{{"obs", "worker-1"}}, "no decision for obs/worker-1"},
	} {
		seen, _ := seenOfAtlas(t)
		seen.Clusters[0].State.VMs = []string{"old"}
		if left, err := seen.Undecided(c.choices); err != nil || !slices.Equal(left, c.left) {
			t.Errorf("%s: got %v, %v, want %v", name, left, err, c.left)
		}
		if _, err := seen.Decide(c.choices); err == nil || err.Error() != c.want {
			t.Errorf("%s: the plan was refused with %v, want %s", name, err, c.want)
		}
	}
}

func TestAChoiceThatCannotBeMadeIsRefused(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		choices []Choice
		want    string
	}{
		"moved and dropped":              {[]Choice{moveOf("ci", "cp-1", "borealis"), dropOf("ci", "cp-1")}, "ci/cp-1 is named twice in --move and --destroy"},
		"no such cluster":                {[]Choice{dropOf("prod", "cp-1")}, "prod/cp-1: the project has no cluster prod"},
		"to the host itself":             {[]Choice{moveOf("ci", "cp-1", "atlas")}, "ci/cp-1 can't move to atlas: that is the host being removed"},
		"to an unknown host":             {[]Choice{moveOf("ci", "cp-1", "delos")}, "ci/cp-1 can't move to delos: the project has no such host"},
		"to what is no host's name":      {[]Choice{moveOf("ci", "cp-1", "../castor")}, `"../castor" is not a host's name: lower-case letters, digits and dashes, starting with a letter`},
		"a move of no VM":                {[]Choice{moveOf("ci", "old", "borealis")}, "ci/old: the cluster ci has no VM old"},
		"a drop of a VM elsewhere":       {[]Choice{dropOf("ci", "worker-2")}, "ci/worker-2 is on borealis, not on atlas"},
		"a move of a VM elsewhere":       {[]Choice{moveOf("ci", "worker-2", "castor")}, "ci/worker-2 is on borealis, not on atlas"},
		"two of one name moved together": {[]Choice{moveOf("ci", "worker-1", "borealis"), moveOf("obs", "worker-1", "borealis")}, "obs/worker-1 can't move to borealis: it would be there beside ci/worker-1, and a host can't have two VMs of one name"},
	} {
		seen, _ := seenOfAtlas(t)
		if left, err := seen.Undecided(c.choices); err == nil || err.Error() != c.want {
			t.Errorf("%s: got %v, %v, want %s", name, left, err, c.want)
		}
	}
}

func TestAVMDoesNotMoveBesideOneOfItsNameThatIsThereAlready(t *testing.T) {
	t.Parallel()
	const want = "ci/worker-1 can't move to castor: it would be there beside obs/worker-1, and a host can't have two VMs of one name"
	for _, order := range [][]int{{0, 1}, {1, 0}} {
		seen, _ := seenOfAtlas(t)
		nodes := seen.Clusters[1].Topology.Nodes
		nodes[slices.IndexFunc(nodes, func(n topology.Node) bool { return n.Name == "worker-1" })].Host = "castor"
		seen.Clusters = []Cluster{seen.Clusters[order[0]], seen.Clusters[order[1]]}
		if _, err := seen.Undecided([]Choice{moveOf("ci", "worker-1", "castor")}); err == nil || err.Error() != want {
			t.Errorf("clusters in the order %v: got %v, want %s", order, err, want)
		}
	}
}

func TestTwoDroppedVMsOfOneNameDoNotClash(t *testing.T) {
	t.Parallel()
	seen, _ := seenOfAtlas(t)
	choices := []Choice{dropOf("ci", "worker-1"), dropOf("obs", "worker-1"), dropOf("ci", "cp-1")}
	if left, err := seen.Undecided(choices); err != nil || len(left) > 0 {
		t.Errorf("got %v, %v", left, err)
	}
}

func TestThePlanNamesWhatMovesWhatIsDroppedAndEveryDiskThatIsLost(t *testing.T) {
	t.Parallel()
	seen, _ := seenOfAtlas(t)
	seen.Clusters[0].State = tofu.HostState{Objects: 7, VMs: []string{"cp-1", "old"},
		Disks: []string{tofu.SystemDiskName("cp-1", "atlas"), tofu.DataDiskName("old", "hdd", "atlas")}}
	moved := moveOf("ci", "worker-1", "borealis")
	plan, err := seen.Decide([]Choice{moved, dropOf("ci", "cp-1"), dropOf("obs", "worker-1")})
	if err != nil {
		t.Fatal(err)
	}
	for i := range plan.Clusters {
		plan.Clusters[i].held = nil
	}
	want := []Change{
		{Cluster: "ci", Moves: []Move{{moved, []string{"vms", "data"}, false}}, Drops: []VM{{"ci", "cp-1"}}, Forgotten: 7, NoControlPlane: true, EditsFile: true,
			Disks: []string{"cp-1's system disk on atlas", "worker-1's system disk on atlas", "worker-1's data disk `ssd` on atlas", "old's data disk `hdd` on atlas"}},
		{Cluster: "obs", Drops: []VM{{"obs", "worker-1"}}, EditsFile: true, Disks: []string{"worker-1's system disk on atlas"},
			Unheld: "the OpenTofu state holds nothing on atlas: an earlier run took it out, or it was never built"},
	}
	if !reflect.DeepEqual(plan.Clusters, want) {
		t.Errorf("got  %+v\nwant %+v", plan.Clusters, want)
	}
	if len(plan.Done) > 0 {
		t.Errorf("done already: %v", plan.Done)
	}
	if ci := string(plan.clusters["ci"].Topology()); strings.Contains(ci, "atlas") || strings.Contains(ci, "cp-1:") || !strings.Contains(ci, "host: borealis") {
		t.Errorf("the plan leaves ci as\n%s", ci)
	}
}

func TestAnEmptyStateIsSaidApartFromOneWithoutTheHost(t *testing.T) {
	t.Parallel()
	seen, _ := seenOfAtlas(t)
	seen.Clusters[0].State.Empty = true
	plan, err := seen.Decide([]Choice{moveOf("ci", "cp-1", "castor"), dropOf("ci", "worker-1"), dropOf("obs", "worker-1")})
	if err != nil {
		t.Fatal(err)
	}
	if got := plan.Clusters[0]; got.Unheld != "the OpenTofu state is empty: the cluster was never built, or this is not its state" || got.NoControlPlane {
		t.Errorf("got %+v", got)
	}
}

// A run that failed half way is run again with the same choices.
func TestAChoiceAnEarlierRunMadeIsDone(t *testing.T) {
	t.Parallel()
	placed := topology.Cluster{Hosts: []string{"borealis"}, Nodes: []topology.Node{{Name: "worker-1", Host: "borealis"}}}
	seen := Seen{Host: "atlas", Hosts: []string{"atlas"}, Clusters: []Cluster{
		{Name: "ci", Topology: placed, State: tofu.HostState{Objects: 3, Disks: []string{"worker-1's system disk on atlas"}}},
		{Name: "obs", Topology: placed},
	}}
	drop := dropOf("ci", "cp-1")
	plan, err := seen.Decide([]Choice{drop})
	if err != nil {
		t.Fatal(err)
	}
	if want := []Change{{Cluster: "ci", Forgotten: 3, Disks: []string{"worker-1's system disk on atlas"}}}; !reflect.DeepEqual(plan.Clusters, want) {
		t.Errorf("got %+v, want only ci's state", plan.Clusters)
	}
	if !slices.Equal(plan.Done, []Choice{drop}) {
		t.Errorf("done already: %v, want %v", plan.Done, drop)
	}
}

func TestAClusterThatKeepsAControlPlaneIsNotSaidToLoseThem(t *testing.T) {
	t.Parallel()
	placed := topology.Cluster{Nodes: []topology.Node{{Name: "cp-1", Host: "atlas", ControlPlane: true}, {Name: "cp-2", Host: "borealis", ControlPlane: true}, {Name: "cp-3", Host: "atlas", ControlPlane: true}}}
	drops := []Choice{dropOf("ci", "cp-1"), dropOf("ci", "cp-3")}
	seen, _ := seenOfAtlas(t)
	change, err := Cluster{Name: "ci", Topology: placed, held: seen.Clusters[0].held}.change("atlas", drops)
	if err != nil || len(change.Drops) != 2 || change.NoControlPlane {
		t.Errorf("got %+v, %v", change, err)
	}
}

func TestTheLastVMOfAClusterIsNotDropped(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		hosts []string
		want  string
	}{
		"its only host": {[]string{"atlas"}, "ci would be left with no host and no VM, "},
		"another host":  {[]string{"atlas", "borealis"}, "ci would be left with no VM, "},
	} {
		files, _ := seenOfAtlas(t)
		seen := Seen{Host: "atlas", Hosts: c.hosts, Clusters: []Cluster{{Name: "ci", held: files.Clusters[0].held,
			Topology: topology.Cluster{Hosts: c.hosts, Nodes: []topology.Node{{Name: "cp-1", Host: "atlas", ControlPlane: true}}}}}}
		_, err := seen.Decide([]Choice{dropOf("ci", "cp-1")})
		if err == nil || !strings.HasPrefix(err.Error(), c.want) || !strings.HasSuffix(err.Error(), "as with --move ci/cp-1=<host>; to add a server first: https://autark8s.org/docs/latest/runbooks/remove-a-host-that-is-gone-for-good/#if-the-other-hosts-have-no-room") {
			t.Errorf("%s: got %v, want %s", name, err, c.want)
		}
	}
}
