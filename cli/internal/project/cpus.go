// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// CheckCPUs compares cpus, a server's CPU numbers, with the pools of the host file at path, and fails naming
// the CPUs a pool holds that the server lacks and those no pool holds.
func CheckCPUs(path string, pools topology.CPUs, cpus []int) error {
	pooled := map[int]bool{}
	for _, cpu := range append(slices.Clone(pools.Exclusive), pools.Shared...) {
		pooled[cpu] = true
	}
	onServer := map[int]bool{}
	var unpooled []int
	for _, cpu := range cpus {
		onServer[cpu] = true
		if !pooled[cpu] {
			unpooled = append(unpooled, cpu)
		}
	}
	var lacking []int
	for cpu := range pooled {
		if !onServer[cpu] {
			lacking = append(lacking, cpu)
		}
	}
	sort.Ints(lacking)
	sort.Ints(unpooled)
	var problems []string
	if len(lacking) > 0 {
		problems = append(problems, fmt.Sprintf("the pools name %s, which the server lacks", cpuRanges(lacking)))
	}
	if len(unpooled) > 0 {
		problems = append(problems, fmt.Sprintf("the server's %s are in no pool", cpuRanges(unpooled)))
	}
	if len(problems) == 0 {
		return nil
	}
	return fmt.Errorf("%s: the CPU pools don't match the server: %s; edit cpus.exclusive and cpus.shared", path, strings.Join(problems, "; "))
}

// cpuRanges writes sorted CPU numbers as runs, such as `0-3, 8, 10-11`.
func cpuRanges(cpus []int) string {
	var runs []string
	for i := 0; i < len(cpus); {
		j := i
		for j+1 < len(cpus) && cpus[j+1] == cpus[j]+1 {
			j++
		}
		if i == j {
			runs = append(runs, strconv.Itoa(cpus[i]))
		} else {
			runs = append(runs, fmt.Sprintf("%d-%d", cpus[i], cpus[j]))
		}
		i = j + 1
	}
	return strings.Join(runs, ", ")
}
