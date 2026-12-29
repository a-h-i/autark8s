// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package vswitch

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// changeOf is a change to the vSwitch of the project at root.
func changeOf(root, vswitch string, bound bool, change project.SwitchChange) project.SwitchChange {
	change.VSwitch, change.Path, change.Bound = vswitch, topology.VSwitchFile(root, vswitch), bound
	return change
}

func wantReport(t *testing.T, root string, change project.SwitchChange, want string) {
	t.Helper()
	var out bytes.Buffer
	reportChange(&out, root, change)
	if out.String() != want {
		t.Errorf("%+v:\n%s\nwant:\n%s", change, out.String(), want)
	}
}

func TestEachChangeSaysWhatComesNext(t *testing.T) {
	root := filepath.FromSlash("/p")
	listedAndAdded := project.SwitchChange{Added: []string{"staging", "sandbox"}, Listed: []string{"observability"}}
	removed := project.SwitchChange{Removed: []string{"observability"}}
	wantReport(t, root, changeOf(root, "ingress", true, project.SwitchChange{Added: []string{"staging"}, Listed: []string{"production"}}),
		"ingress lists production already\n"+
			"changed topology/vswitches/ingress.yaml\n"+
			"next: `autark8s hetzner vswitch sync ingress`\n")
	wantReport(t, root, changeOf(root, "storage", false, listedAndAdded),
		"storage lists observability already\n"+
			"changed topology/vswitches/storage.yaml\n"+
			"next: connect the hosts of staging, sandbox at your provider, or at Hetzner run `autark8s hetzner vswitch sync storage`\n")
	wantReport(t, root, changeOf(root, "ingress", true, removed),
		"changed topology/vswitches/ingress.yaml\n"+
			"next: `autark8s hetzner vswitch sync ingress`\n")
	wantReport(t, root, changeOf(root, "storage", false, removed),
		"changed topology/vswitches/storage.yaml\n"+
			"next: disconnect at your provider the hosts no cluster on storage uses, or at Hetzner run `autark8s hetzner vswitch sync storage`\n")
}

func TestAChangeThatWritesNothingGivesNoNextStep(t *testing.T) {
	root := filepath.FromSlash("/p")
	wantReport(t, root, changeOf(root, "ingress", true, project.SwitchChange{Listed: []string{"production", "ci"}}),
		"ingress lists production, ci already\nnothing changed\n")
	wantReport(t, root, changeOf(root, "ingress", true, project.SwitchChange{Unlisted: []string{"observability"}}),
		"ingress does not list observability\nnothing changed\n")
}

func TestARemovalNamesThePublicAddressesThatWereAssigned(t *testing.T) {
	root := filepath.FromSlash("/p")
	wantReport(t, root, changeOf(root, "ingress", true, project.SwitchChange{
		Removed:  []string{"production", "ci", "gone"},
		Unlisted: []string{"observability"},
		Released: []project.Released{
			{Cluster: "production", Blocks: []string{"192.0.2.3/32", "198.51.100.2/31"}},
			{Cluster: "gone", Blocks: []string{"192.0.2.4/32"}, NoFile: true},
		},
	}),
		"ingress does not list observability\n"+
			"changed topology/vswitches/ingress.yaml\n"+
			"production had the public addresses 192.0.2.3/32, 198.51.100.2/31: run `autark8s cluster sync production --files-only` to take them out of its files\n"+
			"gone had the public addresses 192.0.2.4/32\n"+
			"next: `autark8s hetzner vswitch sync ingress`\n")
	wantReport(t, root, changeOf(root, "ingress", true, project.SwitchChange{
		Removed: []string{"production", "staging"},
		Released: []project.Released{
			{Cluster: "production", Blocks: []string{"192.0.2.3/32"}},
			{Cluster: "staging", Blocks: []string{"192.0.2.5/32"}},
		},
	}),
		"changed topology/vswitches/ingress.yaml\n"+
			"production had the public addresses 192.0.2.3/32: run `autark8s cluster sync production --files-only` to take them out of its files\n"+
			"staging had the public addresses 192.0.2.5/32: run `autark8s cluster sync staging --files-only` to take them out of its files\n"+
			"next: `autark8s hetzner vswitch sync ingress`\n")
}
