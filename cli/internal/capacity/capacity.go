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

	"github.com/a-h-i/autark8s/cli/internal/printable"
	"github.com/a-h-i/autark8s/cli/internal/terminal"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// Script is capacity.sh: shell functions to source, run from the project's root.
//
//go:embed capacity.sh
var Script string

//go:embed report.sh
var report string

// Report prints one block per host: its memory, CPU threads and storage pools against what the VMs are allocated, each
// with a bar of the share allocated. With color, out leads to a terminal and a line over 100% is orange.
func Report(ctx context.Context, env tool.Env, out, errOut io.Writer, color bool) error {
	cmd := env.Bash(ctx, Script+"\n"+report)
	var lines bytes.Buffer
	cmd.Stdout, cmd.Stderr = &lines, errOut
	err := cmd.Run()
	for line := range strings.Lines(lines.String()) {
		over, text := line[0] == '!', strings.TrimSuffix(line[1:], "\n")
		to := out
		if over && color {
			to, text = terminal.Raw(out), "\x1b[38;5;208m"+printable.Text(text)+"\x1b[0m"
		}
		if _, err := fmt.Fprintln(to, text); err != nil {
			return err
		}
	}
	return err
}

// Room is what a host has left once its VMs have theirs; a negative figure is by how much it is over.
type Room struct {
	MemoryMiB float64
	// ExclusiveCPUs are the exclusive threads left.
	ExclusiveCPUs float64
	// PoolGiB is what each storage pool the host offers has left, and 0 for one whose capacity the host file doesn't give.
	PoolGiB map[string]float64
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
	if room.PoolGiB == nil {
		room.PoolGiB = map[string]float64{}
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
		gib := 0.0
		if row[5] != "-" {
			gib, err = strconv.ParseFloat(row[5], 64)
		}
		room.PoolGiB[row[2]] = gib
	}
	rooms[row[1]] = room
	return err
}
