// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package declare

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/output"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
)

func TestANewHostIsShownWithWhatWasReadOfIt(t *testing.T) {
	drive := func(id string) project.Drive { return project.Drive{ID: id, CapacityGiB: 512, Type: "nvme"} }
	field := func(name, is string) output.Field { return output.Field{Name: name, Is: output.Known(is)} }
	read := []output.Field{field("address", "198.51.100.10"), field("region", "west"), field("CPUs", "2"), field("memory", "65536 MiB")}
	for name, c := range map[string]struct {
		drives []project.Drive
		fields []output.Field
	}{
		"no drives were read": {fields: read},
		"drives were read":    {drives: []project.Drive{drive("nvme-a"), drive("nvme-b")}, fields: append(slices.Clone(read), field("drives", "2"))},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			h := project.Host{Name: "host-1", Region: "west", Address: "198.51.100.10", CPUs: []int{0, 1}, Hardware: project.Hardware{MemoryMiB: 65536, Drives: c.drives}}
			added, err := model.Open(root).AddHost(h)
			if err != nil {
				t.Fatal(err)
			}
			p, err := syncplan.New(Host(root, h, added, nil))
			if err != nil {
				t.Fatal(err)
			}
			want := []output.Step{{Name: "Host host-1", Number: 1, Changes: []output.Change{
				{Action: output.Add, Kind: output.File, Name: "topology/hosts/host-1.yaml", Fields: c.fields},
			}}}
			if got := p.Steps(); !reflect.DeepEqual(got, want) {
				t.Errorf("steps %+v, want %+v", got, want)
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
	p, err := syncplan.New(Host(root, h, added, nil))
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
