// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package declare

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
)

func TestANewHostIsShownWithWhatWasReadOfIt(t *testing.T) {
	drive := func(id string) project.Drive { return project.Drive{ID: id, CapacityGiB: 512, Type: "nvme"} }
	for name, c := range map[string]struct {
		cpus   []int
		drives []project.Drive
		line   string
	}{
		"no drives were read": {cpus: []int{0, 1}, line: "198.51.100.10 in west, 2 CPUs, 65536 MiB of memory"},
		"one of each":         {cpus: []int{0}, drives: []project.Drive{drive("nvme-a")}, line: "198.51.100.10 in west, 1 CPU, 65536 MiB of memory, 1 drive"},
		"more drives":         {cpus: []int{0, 1}, drives: []project.Drive{drive("nvme-a"), drive("nvme-b")}, line: "198.51.100.10 in west, 2 CPUs, 65536 MiB of memory, 2 drives"},
	} {
		t.Run(name, func(t *testing.T) {
			h := project.Host{Name: "host-1", Region: "west", Address: "198.51.100.10", CPUs: c.cpus, Hardware: project.Hardware{MemoryMiB: 65536, Drives: c.drives}}
			added, err := model.Open(t.TempDir()).AddHost(h)
			if err != nil {
				t.Fatal(err)
			}
			p, err := syncplan.New(Host(h, added, nil))
			if err != nil {
				t.Fatal(err)
			}
			if want := []string{" 1. New host: topology/hosts/host-1.yaml", "      " + c.line}; !slices.Equal(p.List(), want) {
				t.Errorf("lists %q, want %q", p.List(), want)
			}
		})
	}
}

func TestAHostFileThatAppearedIsRefusedBeforeTheQuestion(t *testing.T) {
	root := t.TempDir()
	h := project.Host{Name: "host-1", Region: "west", Address: "198.51.100.10", CPUs: []int{0}, Hardware: project.Hardware{MemoryMiB: 65536}}
	added, err := model.Open(root).AddHost(h)
	if err != nil {
		t.Fatal(err)
	}
	p, err := syncplan.New(Host(h, added, nil))
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "topology", "hosts", "host-1.yaml")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("name: host-1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := p.Preview(t.Context()); !errors.Is(err, project.ErrExists) {
		t.Errorf("got %v, want %v", err, project.ErrExists)
	}
}
