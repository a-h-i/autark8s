// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package filechange

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/output"
)

func TestChangesNameEveryFileFromTheProjectsRoot(t *testing.T) {
	root := t.TempDir()
	in := func(path string) string { return filepath.Join(root, filepath.FromSlash(path)) }
	pin := output.Field{Name: "driver", Is: output.Known("0.3")}
	saved := model.Saved{
		Created: []string{in("dns/new.sops.yaml")},
		Changed: []string{"/elsewhere/ci.yaml", in("dns/old.sops.yaml"), in("mise.toml"), in("topology/clusters/ci.yaml")},
		Removed: []string{in("dns/gone.sops.yaml")},
	}
	got := Of(root, saved).With("mise.toml", pin).With("mise.lock", pin).Replacing("dns/old.sops.yaml").Replacing("dns/new.sops.yaml")
	want := Changes{
		{Action: output.Add, Kind: output.File, Name: "dns/new.sops.yaml"},
		{Action: output.Update, Kind: output.File, Name: "/elsewhere/ci.yaml"},
		{Action: output.Replace, Kind: output.File, Name: "dns/old.sops.yaml"},
		{Action: output.Update, Kind: output.File, Name: "mise.toml", Fields: []output.Field{pin}},
		{Action: output.Update, Kind: output.File, Name: "topology/clusters/ci.yaml"},
		{Action: output.Remove, Kind: output.File, Name: "dns/gone.sops.yaml"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestTheFilesCreatedInANamedFolderAreOneChange(t *testing.T) {
	root := t.TempDir()
	in := func(path string) string { return filepath.Join(root, filepath.FromSlash(path)) }
	saved := model.Saved{
		Created: []string{in("apps/zot/a.yaml"), in("apps/zot/b/c.yaml"), in("apps/zot-two/a.yaml")},
		Changed: []string{in("apps/zot/old.yaml")},
	}
	want := Changes{
		{Action: output.Add, Kind: output.Folder, Name: "apps/zot/"},
		{Action: output.Add, Kind: output.File, Name: "apps/zot-two/a.yaml"},
		{Action: output.Update, Kind: output.File, Name: "apps/zot/old.yaml"},
	}
	if got := Of(root, saved, "apps/zot", "apps/radar"); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
