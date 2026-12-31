// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package capacity

import (
	"reflect"
	"strings"
	"testing"
)

func TestTheRoomOfAHostIsWhatItsRowsLeave(t *testing.T) {
	t.Parallel()
	rooms := map[string]Room{}
	for _, row := range []string{
		"memory\tatlas\t65536\t2048\t60000\t3488", "cpu\tatlas\t4\t0\t6\t-2", "pool\tatlas\tvms\t500\t510.5\t-10.5", "pool\tatlas\tdata\t-\t100\t-",
		"memory\tcastor\t1\t1\t1\t0",
	} {
		if err := addRow(rooms, strings.Split(row, "\t")); err != nil {
			t.Fatalf("%s: %v", row, err)
		}
	}
	want := map[string]Room{
		"atlas":  {MemoryMiB: 3488, ExclusiveCPUs: -2, PoolGiB: map[string]float64{"vms": -10.5, "data": 0}},
		"castor": {PoolGiB: map[string]float64{}},
	}
	if !reflect.DeepEqual(rooms, want) {
		t.Errorf("got %+v, want %+v", rooms, want)
	}
}

// A row that can't be read is no room, never a room of zero.
func TestARowThatCannotBeReadIsRefused(t *testing.T) {
	t.Parallel()
	for _, row := range []string{"", "memory\tatlas\t1\t1\t1", "memory\tatlas\t1\t1\t1\tnull", "cpu\tatlas\tnull\t0\t6\t1", "cpu\tatlas\t4\t0\t\t4", "pool\tatlas\tvms\t1\t1\t"} {
		if err := addRow(map[string]Room{}, strings.Split(row, "\t")); err == nil {
			t.Errorf("%q was read", row)
		}
	}
}
