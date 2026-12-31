// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tofu

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestUnusedProvidersAreFoundBesideOtherClustersUnlessTheyShareTheFile(t *testing.T) {
	root := t.TempDir()
	at := func(cluster string) string { return filepath.Join(root, "tofu", "clusters", cluster, "versions.tf") }
	for _, cluster := range []string{"ci", "prod"} {
		if err := os.MkdirAll(filepath.Dir(at(cluster)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	versions := "terraform {\n  required_providers {\n" + dnsProviders["aws"] + "  }\n}\n"
	for _, cluster := range []string{"ci", "prod"} {
		if err := os.WriteFile(at(cluster), []byte(versions), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	found := func() []string {
		t.Helper()
		unused, err := FindUnusedProviders(root, "ci")
		if err != nil {
			t.Fatal(err)
		}
		var files []string
		for _, f := range unused.Files {
			files = append(files, f.Rel)
		}
		return files
	}
	if got := found(); !slices.Equal(got, []string{"tofu/clusters/ci/versions.tf"}) {
		t.Errorf("with a file of its own, %v state unused providers, want its own", got)
	}
	if err := os.Remove(at("prod")); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(at("ci"), at("prod")); err != nil {
		t.Fatal(err)
	}
	if got := found(); len(got) != 0 {
		t.Errorf("with the file of another cluster, %v state unused providers, want none", got)
	}
}
