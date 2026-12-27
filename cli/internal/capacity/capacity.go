// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package capacity reads what each host of a project has and what the clusters' VMs take of it, with capacity.sh, which
// the host-capacity check runs too.
package capacity

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// Script is capacity.sh: shell functions to source, run from the project's root.
//
//go:embed capacity.sh
var Script string

//go:embed report.sh
var report string

// Report prints one block per host: its memory, CPU threads and storage pools against what the VMs are allocated, each
// with a bar of the share allocated. With color, a line over 100% is orange.
func Report(ctx context.Context, env tool.Env, out, errOut io.Writer, color bool) error {
	cmd := env.Bash(ctx, Script+"\n"+report)
	if color {
		cmd.Env = append(cmd.Env, "CAPACITY_COLOR=1")
	}
	cmd.Stdout, cmd.Stderr = out, errOut
	return cmd.Run()
}

// Room is what a host has left once its VMs have theirs; a negative figure is by how much it is over.
type Room struct {
	MemoryMiB float64
	// ExclusiveCPUs are the exclusive threads left.
	ExclusiveCPUs float64
	// Pools are the storage pools the host offers.
	Pools map[string]Pool
}

// Pool is what a storage pool has left; Known is false when the host file doesn't give its capacity.
type Pool struct {
	GiB   float64
	Known bool
}

// Rooms reads the room of every host in the topology folder dir, by the host's name.
func Rooms(ctx context.Context, env tool.Env, dir string) (map[string]Room, error) {
	cmd := env.Bash(ctx, "set -eo pipefail\n"+Script+"\nhost_capacity \"$1\"", dir)
	var out, said bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &said
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("reading the hosts' capacity: %w\n%s", err, bytes.TrimSpace(said.Bytes()))
	}
	rooms := map[string]Room{}
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if err := addRow(rooms, strings.Split(line, "\t")); err != nil {
			return nil, fmt.Errorf("reading the hosts' capacity: %q: %w", line, err)
		}
	}
	return rooms, nil
}

// addRow adds one row of host_capacity to the host's room.
func addRow(rooms map[string]Room, row []string) error {
	if len(row) != 6 {
		return fmt.Errorf("not a row of host_capacity")
	}
	room := rooms[row[1]]
	if room.Pools == nil {
		room.Pools = map[string]Pool{}
	}
	var err error
	switch row[0] {
	case "memory":
		room.MemoryMiB, err = strconv.ParseFloat(row[5], 64)
	case "cpu":
		var has, taken float64
		if has, err = strconv.ParseFloat(row[2], 64); err == nil {
			taken, err = strconv.ParseFloat(row[4], 64)
		}
		room.ExclusiveCPUs = has - taken
	case "pool":
		pool := Pool{Known: row[5] != "-"}
		if pool.Known {
			pool.GiB, err = strconv.ParseFloat(row[5], 64)
		}
		room.Pools[row[2]] = pool
	}
	rooms[row[1]] = room
	return err
}
