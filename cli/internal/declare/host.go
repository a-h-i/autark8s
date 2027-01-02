// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package declare

import (
	"fmt"
	"path/filepath"

	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// Host states a new host with its starter file, which added holds. saved gets what was written.
func Host(h project.Host, added *model.Files, saved func(model.Saved)) syncplan.Part {
	line := fmt.Sprintf("%s in %s, %s, %d MiB of memory", h.Address, h.Region, counted(len(h.CPUs), "CPU"), h.Hardware.MemoryMiB)
	if drives := len(h.Hardware.Drives); drives > 0 {
		line += ", " + counted(drives, "drive")
	}
	s := stated{title: "New host: " + filepath.ToSlash(topology.HostFile("", h.Name)), lines: []string{line}}
	return s.part(h.Name, added.Dirty(), added, saved)
}

// NextForHost says what to do once the host is stated.
func NextForHost(name string) syncplan.Message {
	return syncplan.Message{Text: "next, once the file says how the drives are used: `autark8s host install " + name + "`, which shows what it would erase, then asks"}
}

func counted(n int, thing string) string {
	if n == 1 {
		return "1 " + thing
	}
	return fmt.Sprintf("%d %ss", n, thing)
}
