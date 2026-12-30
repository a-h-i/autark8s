// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/topology"
)

func TestCheckCPUsComparesTheServersCPUsWithThePools(t *testing.T) {
	for name, c := range map[string]struct {
		cpus []int
		want []string
	}{
		"the same CPUs":       {CPUsUpTo(8), nil},
		"fewer on the server": {CPUsUpTo(6), []string{"the pools name 6-7, which the server lacks"}},
		"more on the server":  {CPUsUpTo(11), []string{"the server's 8-10 are in no pool"}},
		"both":                {[]int{0, 1, 2, 3, 4, 5, 6, 9}, []string{"the pools name 7, which", "the server's 9 are in no pool"}},
	} {
		err := CheckCPUs("topology/hosts/host-1.yaml", topology.CPUs{Exclusive: []int{6, 7}, Shared: []int{0, 1, 2, 3, 4, 5}}, c.cpus)
		if c.want == nil {
			if err != nil {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		if err == nil {
			t.Errorf("%s: no error", name)
			continue
		}
		for _, w := range c.want {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: %q does not say %q", name, err, w)
			}
		}
	}
}
