// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update_test

import (
	"github.com/a-h-i/autark8s/cli/internal/update"
	"github.com/a-h-i/autark8s/cli/internal/update/updatetest"
)

const (
	pinned   = "v0.0.2"
	testRepo = "ssh://git@github.com/example-org/example-project"

	valuesTheirs = updatetest.ValuesTheirs
	legacyPatch  = updatetest.LegacyPatch
	v023Vars     = updatetest.V023Vars
	v023Entry    = updatetest.V023Entry
	threeSignals = updatetest.ThreeSignals
	localWriter  = updatetest.LocalWriter
	remoteWriter = updatetest.RemoteWriter
	credential   = updatetest.Credential
	alloyBase    = updatetest.AlloyBase
)

var (
	read, write = updatetest.Read, updatetest.Write
	ownFile     = updatetest.OwnFile
)

// valuesMerge is the merge of path to valuesTheirs, from the values file as v0.0.2 shipped it.
func valuesMerge(path string) update.Merge {
	return update.Merge{Path: path, Theirs: valuesTheirs, Bases: map[string]string{pinned: updatetest.ValuesBase}}
}
