// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hostremoval

import (
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/capacity"
)

func TestAMoveNeedsRoomOnItsNewHost(t *testing.T) {
	t.Parallel()
	const refused = "there is no room for these moves:\n  "
	pools := func(vms float64) map[string]float64 { return map[string]float64{"vms": vms} }
	one := []Move{{moveOf("ci", "cp-1", "castor"), []string{"vms"}}}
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
		"all of it, said once for two": {append(one, Move{moveOf("ci", "cp-2", "castor"), []string{"vms"}}), capacity.Room{MemoryMiB: -1, ExclusiveCPUs: -1, PoolGiB: pools(-1)}, []string{"castor: memory would be over by 1 MiB", "castor: exclusive CPUs would be over by 1", "castor: the storage pool vms would be over by 1 GiB"}},
	} {
		err := Plan{Clusters: []Change{{Cluster: "ci", Moves: c.moves}}}.refuseFull(map[string]capacity.Room{"castor": c.room})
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
	plan := Plan{Clusters: []Change{{Cluster: "ci", Moves: []Move{{moveOf("ci", "cp-1", "castor"), nil}}}}}
	want := "can't tell whether castor has room for ci/cp-1: topology/hosts/castor.yaml gives no capacity"
	if err := plan.refuseFull(map[string]capacity.Room{"borealis": {}}); err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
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
