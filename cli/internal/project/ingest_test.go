// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIngestURLIsTheSettingElseObservabilityUnderTheInfraZone(t *testing.T) {
	root := t.TempDir()
	set := func(rel, text string) {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	set(File, "")
	if _, err := IngestURL(root); err == nil || !strings.Contains(err.Error(), "observability.base_remote_url") || !strings.Contains(err.Error(), "dns.infra.zone") {
		t.Errorf("neither set: %v", err)
	}
	set("kubernetes/settings/dns-vars.yaml", "data:\n  DNS_DOMAIN: old.example.com\n")
	if _, err := IngestURL(root); err == nil {
		t.Error("a hand-set DNS_DOMAIN gives an address")
	}
	set(File, "dns: { infra: { zone: infra.example.com } }\n")
	if got, err := IngestURL(root); err != nil || got != "https://observability.infra.example.com" {
		t.Errorf("domain: %q, %v", got, err)
	}
	set(File, "observability:\n  base_remote_url: https://ingest.example.com/acme\n")
	if got, err := IngestURL(root); err != nil || got != "https://ingest.example.com/acme" {
		t.Errorf("setting: %q, %v", got, err)
	}
	for _, bad := range []string{"https://x.example.com/", "https://x.example.com:8443", "http://x.example.com", "https://x.example.com/a$b", "https://x.example.com/a b"} {
		set(File, "observability:\n  base_remote_url: \""+bad+"\"\n")
		if _, err := IngestURL(root); err == nil || !strings.Contains(err.Error(), "observability.base_remote_url") {
			t.Errorf("%s: %v", bad, err)
		}
	}
	set(File, "observability: [\n")
	if _, err := IngestURL(root); err == nil || !strings.Contains(err.Error(), File) {
		t.Errorf("unreadable: %v", err)
	}
}
