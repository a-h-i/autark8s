// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package declare

import (
	"path/filepath"
	"strconv"

	"github.com/a-h-i/autark8s/cli/internal/filechange"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/output"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// Host states a new host of the project at root with its starter file, which added holds. saved gets what was written.
func Host(root string, h project.Host, added *model.Files, saved func(model.Saved)) syncplan.Part {
	facts := []output.Field{
		{Name: "address", Is: output.Known(h.Address)},
		{Name: "region", Is: output.Known(h.Region)},
		{Name: "CPUs", Is: output.Known(strconv.Itoa(len(h.CPUs)))},
		{Name: "memory", Is: output.Known(strconv.Itoa(h.Hardware.MemoryMiB) + " MiB")},
	}
	if drives := len(h.Hardware.Drives); drives > 0 {
		facts = append(facts, output.Field{Name: "drives", Is: output.Known(strconv.Itoa(drives))})
	}
	s := stated{
		title:   "Host " + h.Name,
		changes: filechange.Of(root, added.Changes()).With(filepath.ToSlash(topology.HostFile("", h.Name)), facts...),
	}
	return s.part(h.Name, added.Dirty(), texts{added}, saved)
}

// NextForHost is what to do once the host is stated.
func NextForHost(name string) output.Next {
	return output.Next{{Command: "autark8s host install " + name, Condition: "once the file says how the drives are used"}}
}
