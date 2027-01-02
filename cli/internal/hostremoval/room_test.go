// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hostremoval

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/capacity"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

func TestAMoveNeedsRoomOnItsNewHost(t *testing.T) {
	t.Parallel()
	const refused = "there is no room for these moves:\n  "
	pools := func(vms float64) map[string]float64 { return map[string]float64{"vms": vms} }
	one := []Move{{Choice: moveOf("ci", "cp-1", "castor"), Pools: []string{"vms"}}}
	for name, c := range map[string]struct {
		moves []Move
		room  capacity.Room
		want  []string // the lines of the refusal; none when the move fits
	}{
		"nothing to spare":             {one, capacity.Room{PoolGiB: pools(0)}, nil},
		"memory":                       {one, capacity.Room{MemoryMiB: -512, PoolGiB: pools(1)}, []string{"castor: memory would be over by 512 MiB"}},
		"exclusive CPUs":               {one, capacity.Room{ExclusiveCPUs: -2, PoolGiB: pools(1)}, []string{"castor: exclusive CPUs would be over by 2"}},
		"a storage pool":               {one, capacity.Room{PoolGiB: pools(-10)}, []string{"castor: the storage pool vms would be over by 10 GiB"}},
		"a storage pool it has not":    {one, capacity.Room{}, []string{"castor: it has no storage pool vms, which ci/cp-1 uses"}},
		"all of it, said once for two": {append(one, Move{Choice: moveOf("ci", "cp-2", "castor"), Pools: []string{"vms"}}), capacity.Room{MemoryMiB: -1, ExclusiveCPUs: -1, PoolGiB: pools(-1)}, []string{"castor: memory would be over by 1 MiB", "castor: exclusive CPUs would be over by 1", "castor: the storage pool vms would be over by 1 GiB"}},
	} {
		err := Plan{Clusters: []Change{{Cluster: "ci", Moves: c.moves}}}.refuseFull(map[string]capacity.Room{"castor": c.room}, nil)
		if len(c.want) == 0 {
			if err != nil {
				t.Errorf("%s: refused with %v", name, err)
			}
			continue
		}
		if want := refused + strings.Join(c.want, "\n  ") + "\nmove a VM elsewhere, "; err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("%s: got %v, want %s", name, err, want)
		}
	}
}

func TestAMoveToAHostOfUnknownRoomIsRefused(t *testing.T) {
	t.Parallel()
	plan := Plan{Clusters: []Change{{Cluster: "ci", Moves: []Move{{Choice: moveOf("ci", "cp-1", "castor")}}}}}
	want := "can't tell whether castor has room for ci/cp-1: topology/hosts/castor.yaml gives no capacity"
	if err := plan.refuseFull(map[string]capacity.Room{"borealis": {}}, nil); err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
}

func TestMovesThatSplitAClusterOnNoVSwitchAreRefused(t *testing.T) {
	t.Parallel()
	const refused = "ci would have VMs on two hosts and is on no vSwitch, which `autark8s cluster sync` refuses: move all its VMs to one host, or first join a vSwitch (`autark8s vswitch cluster add <vswitch> ci`)"
	const other = "name: v\nvlan: invalid\nclusters: {}\n"
	const joined = "name: v\nvlan: 4000\nsubnets: [{ ip: 198.51.100.0, mask: 29, gateway: 198.51.100.1 }]\nclusters:\n  ci: { addresses: [{ ip: 198.51.100.2, prefix: 32 }] }\n"
	const broken = "clusters: [\n"
	apart := []Choice{moveOf("ci", "cp-1", "castor"), moveOf("ci", "worker-2", "borealis")}
	together := []Choice{moveOf("ci", "cp-1", "castor"), moveOf("ci", "worker-2", "castor")}
	for name, c := range map[string]struct {
		vSwitch string
		was     string // worker-2's host before
		moves   []Choice
		want    string // in the refusal
	}{
		"to two hosts":               {"", "atlas", apart, refused},
		"to one host":                {"", "atlas", together, ""},
		"to two hosts, on a vSwitch": {joined, "atlas", apart, ""},
		"of one that was split":      {"", "borealis", []Choice{moveOf("ci", "cp-1", "castor")}, ""},
		"to two hosts, beside a fault of another vSwitch": {other, "atlas", apart, refused},
		"to two hosts, with a vSwitch that can't be read": {broken, "atlas", apart, "topology/vswitches/v.yaml: yaml: cannot read"},
		"to one host, with a vSwitch that can't be read":  {broken, "atlas", together, ""},
	} {
		seen, root := seenOfAtlas(t, func(files map[string]string) {
			ci := topology.ClusterFile("", "ci")
			files[ci] = strings.Replace(files[ci], "worker-2: { host: borealis", "worker-2: { host: "+c.was, 1)
			if c.vSwitch != "" {
				files[topology.VSwitchFile("", "v")] = c.vSwitch
			}
		})
		plan, err := seen.Decide(append(c.moves, dropOf("ci", "worker-1"), dropOf("obs", "worker-1")))
		if err != nil {
			t.Fatal(err)
		}
		if err := plan.CheckRoom(t.Context(), tool.Plain(root)); (err == nil) != (c.want == "") || (err != nil && !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: got %v, want %q", name, err, c.want)
		}
	}
}

// The room is worked out from the plan's outcome, with the project's own files as they were.
func TestTheRoomIsReadFromTheTopologyAsThePlanLeavesIt(t *testing.T) {
	t.Parallel()
	seen, root := seenOfAtlas(t)
	plan, err := seen.Decide([]Choice{moveOf("ci", "cp-1", "castor"), dropOf("ci", "worker-1"), dropOf("obs", "worker-1")})
	if err != nil {
		t.Fatal(err)
	}
	copied := t.TempDir()
	if err := plan.copyTopology(copied); err != nil {
		t.Fatal(err)
	}
	files := filesUnder(t, copied)
	if len(files) != 3 || files["topology/hosts/castor.yaml"] != filesUnder(t, root)["topology/hosts/castor.yaml"] {
		t.Errorf("the copy holds %v", files)
	}
	for _, cluster := range []string{"ci", "obs"} {
		file := "topology/clusters/" + cluster + ".yaml"
		if text := files[file]; text == "" || strings.Contains(text, "atlas") || !strings.Contains(text, "host: castor") {
			t.Errorf("the copy of %s is\n%s", file, text)
		}
		if !strings.Contains(filesUnder(t, root)[file], "atlas") {
			t.Errorf("the project's own %s was changed", file)
		}
	}
}

func TestAHostWhereAnotherClusterIsPinnedHasNoRoomForAnExclusiveVM(t *testing.T) {
	t.Parallel()
	rooms := map[string]capacity.Room{"castor": {ExclusiveCPUs: 8}}
	want := "castor: no room for the exclusive VM ci/cp-1, as the cluster obs has exclusive VMs there; cpu_pool: shared is the other way"
	for name, c := range map[string]struct {
		exclusive bool
		pinned    []string
		refused   bool
	}{
		"another cluster pins cores":  {true, []string{"ci", "obs"}, true},
		"only its own cluster":        {true, []string{"ci"}, false},
		"a shared VM beside a pinned": {false, []string{"obs"}, false},
	} {
		plan := Plan{Clusters: []Change{{Cluster: "ci", Moves: []Move{{Choice: moveOf("ci", "cp-1", "castor"), Exclusive: c.exclusive}}}}}
		err := plan.refuseFull(rooms, map[string][]string{"castor": c.pinned})
		if c.refused != (err != nil) || (err != nil && !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAMoveThatWouldPinTwoClustersOnOneHostIsRefused(t *testing.T) {
	t.Parallel()
	seen, root := seenOfAtlas(t)
	// castor has cores to spare for both, and obs pins some of them already.
	for rel, change := range map[string][2]string{
		topology.HostFile("", "castor"): {"exclusive: [0, 1]", "exclusive: [0, 1, 6, 7]"},
		topology.ClusterFile("", "obs"): {"obs-cp-1: { host: castor, vcpu: 2, cpu_pool: shared", "obs-cp-1: { host: castor, vcpu: 2, cpu_pool: exclusive"},
	} {
		path := filepath.Join(root, rel)
		raw, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(raw), change[0]) {
			t.Fatalf("%s does not hold %q: %v", rel, change[0], err)
		}
		if err := os.WriteFile(path, []byte(strings.Replace(string(raw), change[0], change[1], 1)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	seen.Project = model.Open(root)
	held, err := seen.Project.Cluster("obs")
	if err != nil {
		t.Fatal(err)
	}
	placed, err := held.Placed()
	if err != nil {
		t.Fatal(err)
	}
	seen.Clusters[1] = Cluster{Name: "obs", Topology: placed, held: held}
	plan, err := seen.Decide([]Choice{moveOf("ci", "cp-1", "castor"), dropOf("ci", "worker-1"), dropOf("obs", "worker-1")})
	if err != nil {
		t.Fatal(err)
	}

	err = plan.CheckRoom(context.Background(), tool.Plain(root))

	want := "there is no room for these moves:\n  castor: no room for the exclusive VM ci/cp-1, as the cluster obs has exclusive VMs there; cpu_pool: shared is the other way\nmove a VM elsewhere, "
	if err == nil || !strings.HasPrefix(err.Error(), want) {
		t.Errorf("got %v, want %s", err, want)
	}
}
