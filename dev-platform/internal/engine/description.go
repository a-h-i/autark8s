// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"cmp"
	"encoding/json/v2"
	"errors"
	"math"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// cpuModel is a CPU a description may name.
type cpuModel struct {
	// Name is the CPU's name as it is sold, and Shown the name it gives itself.
	Name, Shown           string
	Cores, ThreadsPerCore int
}

// cpuModels are the CPUs a server can be ordered with; server.schema.json lists the same names.
var cpuModels = []cpuModel{
	{"Intel Core i5-9600K", "Intel(R) Core(TM) i5-9600K CPU @ 3.70GHz", 6, 1},
	{"Intel Core i7-6700", "Intel(R) Core(TM) i7-6700 CPU @ 3.40GHz", 4, 2},
	{"Intel Core i7-8700", "Intel(R) Core(TM) i7-8700 CPU @ 3.20GHz", 6, 2},
	{"AMD Ryzen 5 3600", "AMD Ryzen 5 3600 6-Core Processor", 6, 2},
	{"AMD Ryzen 7 7700", "AMD Ryzen 7 7700 8-Core Processor", 8, 2},
	{"AMD Ryzen 9 7950X3D", "AMD Ryzen 9 7950X3D 16-Core Processor", 16, 2},
}

// What a description may order beside its CPU; server.schema.json holds the same limits.
var (
	memoriesGiB = []float64{4, 8, 16, 32}
	driveTypes  = []protocol.DriveType{protocol.DriveNVMe, protocol.DriveSSD, protocol.DriveHDD}
)

const (
	maxDrives   = 16
	maxDriveGiB = 64 << 10
)

// readDescription reads a server's description as the hardware it orders, without what the engine makes, and refuses
// one that does not follow server.schema.json. Its numbers are float64, as JSON and the schema do not tell 4.0 from 4.
func readDescription(raw []byte) (protocol.Hardware, error) {
	invalid := func(format string, args ...any) (protocol.Hardware, error) {
		return protocol.Hardware{}, fail(protocol.CodeInvalid, "the description: "+format, args...)
	}
	if len(raw) == 0 {
		return invalid("there is none: a server is ordered with its cpu, memory_gib and drives")
	}
	var asked struct {
		CPU       string  `json:"cpu"`
		MemoryGiB float64 `json:"memory_gib"`
		Drives    []struct {
			Type        protocol.DriveType `json:"type"`
			CapacityGiB float64            `json:"capacity_gib"`
		} `json:"drives"`
	}
	if err := json.Unmarshal(raw, &asked, json.RejectUnknownMembers(true)); err != nil {
		var semantic *json.SemanticError
		switch {
		case errors.Is(err, json.ErrUnknownName) && errors.As(err, &semantic):
			return invalid("%s is not a field: a server is ordered with its cpu, memory_gib and drives, and a drive with its type and capacity_gib", semantic.JSONPointer)
		case errors.As(err, &semantic):
			return invalid("%s is of the wrong kind: cpu and a drive's type are text, memory_gib and a drive's capacity_gib numbers, and drives a list",
				cmp.Or(string(semantic.JSONPointer), "it"))
		default:
			return invalid("%v", err)
		}
	}
	i := slices.IndexFunc(cpuModels, func(m cpuModel) bool { return m.Name == asked.CPU })
	if i < 0 {
		names := make([]string, len(cpuModels))
		for i, m := range cpuModels {
			names[i] = m.Name
		}
		return invalid("the cpu %q is not one the dev platform knows: %s", asked.CPU, strings.Join(names, ", "))
	}
	if !slices.Contains(memoriesGiB, asked.MemoryGiB) {
		return invalid("memory_gib is 4, 8, 16 or 32, not %v", asked.MemoryGiB)
	}
	if len(asked.Drives) == 0 || len(asked.Drives) > maxDrives {
		return invalid("a server has 1 to %d drives, not %d", maxDrives, len(asked.Drives))
	}
	cpu := cpuModels[i]
	hardware := protocol.Hardware{CPU: cpu.Name, CPUShown: cpu.Shown, Cores: cpu.Cores, ThreadsPerCore: cpu.ThreadsPerCore,
		MemoryMiB: int(asked.MemoryGiB) << 10}
	for i, d := range asked.Drives {
		if !slices.Contains(driveTypes, d.Type) {
			return invalid("drive %d: the type %q is not nvme, ssd or hdd", i, d.Type)
		}
		if d.CapacityGiB != math.Trunc(d.CapacityGiB) || d.CapacityGiB < 1 || d.CapacityGiB > maxDriveGiB {
			return invalid("drive %d: capacity_gib is a whole number from 1 to %d, not %v", i, maxDriveGiB, d.CapacityGiB)
		}
		hardware.Drives = append(hardware.Drives, protocol.Drive{Type: d.Type, CapacityGiB: int(d.CapacityGiB)})
	}
	return hardware, nil
}
