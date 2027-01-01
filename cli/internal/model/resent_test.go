// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/project"
)

// The values are placeholders: only whether a password is there is read.
func TestANewIngestAddressIsSentEveryPasswordButTheIngestsOwnCluster(t *testing.T) {
	root := settingsProject(t, "dns: {}\n")
	credential := func(cluster string) string {
		return filepath.ToSlash(filepath.Join("kubernetes", cluster, "controllers", CredentialFile))
	}
	for _, cluster := range []string{"app", "empty", "none", "ops"} {
		writeFile(t, root, filepath.Join("kubernetes", cluster, cluster+".autark8s.yaml"), "")
	}
	for _, cluster := range []string{"app", "ops"} {
		writeFile(t, root, credential(cluster), "stringData: { password: \"ENC[stub]\" }\n")
	}
	writeFile(t, root, credential("empty"), "stringData: { password: \"\" }\ndata: { password: RU5D }\n")
	writeFile(t, root, project.HostsSecrets, project.HostsPasswordKey+": ENC[stub]\n")

	got, err := Open(root).ResentTo(project.Ingest{Cluster: "ops"}, "https://new.example.com")
	want := []string{credential("app"), project.HostsSecrets}
	if err != nil || got.Address != "https://new.example.com" || !slices.Equal(got.Files, want) {
		t.Fatalf("%+v, %v, want %q", got, err, want)
	}
}

func TestANewIngestAddressIsSentNothingByAProjectWithNoCredentials(t *testing.T) {
	root := settingsProject(t, "dns: {}\n")
	for _, cluster := range []string{"app", "ops"} {
		writeFile(t, root, filepath.Join("kubernetes", cluster, cluster+".autark8s.yaml"), "")
	}
	got, err := Open(root).ResentTo(project.Ingest{Cluster: "ops"}, "https://new.example.com")
	if err != nil || got.Address != "" || got.Files != nil {
		t.Fatalf("%+v, %v", got, err)
	}
}

func TestSettingTheZoneSaysWhatTheMovedIngestAddressIsSent(t *testing.T) {
	for _, c := range []struct {
		ingest, zone, provider, address string
	}{
		{"{ cluster: mon }", "infra.example.org", "", "https://mon.infra.example.org"},
		{"{ cluster: mon, url: https://telemetry.example.com }", "infra.example.org", "", ""},
		{"{ cluster: mon }", "", "other", ""},
	} {
		root := settingsProject(t, twoProviders+"observability: { ingest: "+c.ingest+" }\n")
		writeFile(t, root, project.HostsSecrets, project.HostsPasswordKey+": ENC[stub]\n")
		_, s := openSettings(t, root)
		change, err := s.SetInfra(c.zone, c.provider, "")
		if err != nil || change.Resent.Address != c.address || (c.address != "") != (len(change.Resent.Files) == 1) {
			t.Errorf("%s, %q, %q: %+v, %v", c.ingest, c.zone, c.provider, change.Resent, err)
		}
	}
}
